use anyhow::{anyhow, bail, Result};
use once_cell::sync::Lazy;
use regex::Regex;
use std::collections::{HashMap, HashSet};

use crate::ai::resolve_tracks_with_ai;
use crate::chinese::{convert_candidate_to_simplified, convert_metadata_to_simplified};
use crate::db::{AppDatabase, TrackListFilters};
use crate::events::EventHub;
use crate::models::{
    get_source_display_name, AppSettings, BatchResult, ScrapeCandidate, ScrapeFieldsConfig,
    TaskLogAiDebug, TaskLogAiParsedQuery, TaskLogEntry, TaskLogFieldDetail, TaskLogSourceAttempt,
    TaskProgressEvent, TrackMetadata, TrackRecord,
};
use crate::path_meta::{
    is_disc_subdir, is_placeholder_album, is_placeholder_artist, is_placeholder_title,
    posix_dirname, resolve_effective_query_meta,
};
use crate::scraper::album_search::{find_best_album_tracklist_match, AlignedAlbumMatch};
use crate::scraper::artist_alias::resolve_dynamic_artist_aliases;
use crate::scraper::base::{
    bilingual_similarity, normalize_text, token_similarity, ScrapeQuery, ScraperContext,
};
use crate::scraper::lyrics::resolve_lyrics_with_source;
use crate::scraper::providers::{is_valid_provider, search_provider};

static CJK_HAN_RE: Lazy<Regex> =
    Lazy::new(|| Regex::new(r"[\u{4e00}-\u{9fff}\u{3400}-\u{4dbf}]").unwrap());
static SYNCED_LRC_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"\[\d{2}:\d{2}").unwrap());
static MIXED_FOLDER_RE: Lazy<Regex> = Lazy::new(|| {
    Regex::new(r"(?i)合集|拼盘|杂锦|串烧|车载|抖音|热歌|金曲榜|排行榜|歌单|\b(?:various\s*artists|va|compilation|top\s*\d+)\b").unwrap()
});
static PAREN_ANY_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"[()（）\[\]【】]").unwrap());

fn is_cjk_source(id: &str) -> bool {
    matches!(id, "netease" | "qq" | "kugou" | "kuwo" | "migu")
}

fn is_intl_source(id: &str) -> bool {
    matches!(id, "musicbrainz" | "itunes" | "deezer" | "discogs")
}

fn has_cjk_text(parts: &[Option<&str>]) -> bool {
    parts
        .iter()
        .flatten()
        .any(|p| CJK_HAN_RE.is_match(p))
}

fn resolve_ordered_sources(
    settings: &AppSettings,
    album_preferred: Option<&str>,
    explicit_preferred: Option<&str>,
    is_chinese_track: Option<bool>,
) -> Vec<String> {
    let enabled: HashSet<&str> = settings.enabled_sources.iter().map(String::as_str).collect();
    let mut ordered: Vec<String> = settings
        .source_priority
        .iter()
        .filter(|id| enabled.contains(id.as_str()))
        .cloned()
        .collect();

    match is_chinese_track {
        Some(true) => {
            let mut cjk: Vec<String> = ordered.iter().filter(|id| is_cjk_source(id)).cloned().collect();
            let rest: Vec<String> = ordered.into_iter().filter(|id| !is_cjk_source(id)).collect();
            cjk.extend(rest);
            ordered = cjk;
        }
        Some(false) => {
            let mut intl: Vec<String> = ordered.iter().filter(|id| is_intl_source(id)).cloned().collect();
            let rest: Vec<String> = ordered.into_iter().filter(|id| !is_intl_source(id)).collect();
            intl.extend(rest);
            ordered = intl;
        }
        None => {}
    }

    if let Some(exp) = explicit_preferred {
        if is_valid_provider(exp) {
            let mut out = vec![exp.to_string()];
            out.extend(ordered.into_iter().filter(|id| id != exp));
            return out;
        }
    }

    if let Some(pref) = album_preferred {
        if enabled.contains(pref) {
            let mut out = vec![pref.to_string()];
            out.extend(ordered.into_iter().filter(|id| id != pref));
            return out;
        }
    }

    ordered
}

fn candidate_to_metadata(
    candidate: &ScrapeCandidate,
    original: &TrackMetadata,
    fields: &ScrapeFieldsConfig,
) -> TrackMetadata {
    let mut base = original.clone();
    if fields.title && !candidate.title.is_empty() {
        base.title = Some(candidate.title.clone());
    }
    if fields.artist && !candidate.artist.is_empty() {
        base.artist = Some(candidate.artist.clone());
    }
    if fields.album_artist {
        let aa = candidate
            .album_artist
            .clone()
            .filter(|s| !s.is_empty())
            .or_else(|| {
                if !candidate.artist.is_empty() {
                    Some(candidate.artist.clone())
                } else {
                    None
                }
            });
        if aa.is_some() {
            base.album_artist = aa;
        }
    }
    if fields.album && candidate.album.is_some() {
        base.album = candidate.album.clone();
    }
    if fields.year && candidate.year.is_some() {
        base.year = candidate.year;
    }
    if fields.track_number {
        if candidate.track_number.is_some() {
            base.track_number = candidate.track_number;
        }
        if candidate.total_tracks.is_some() {
            base.total_tracks = candidate.total_tracks;
        }
    }
    if fields.disc_number && candidate.disc_number.is_some() {
        base.disc_number = candidate.disc_number;
    }
    if fields.genre && candidate.genre.is_some() {
        base.genre = candidate.genre.clone();
    }
    if fields.cover && candidate.cover_url.is_some() {
        base.cover_url = candidate.cover_url.clone();
    }
    if fields.lyrics && candidate.lyrics.is_some() {
        base.lyrics = candidate.lyrics.clone();
    }
    if base.duration.is_none() {
        base.duration = candidate.duration;
    }
    base
}

fn build_scraped_field_details(
    candidate: &ScrapeCandidate,
    scraped_meta: &TrackMetadata,
    fields: &ScrapeFieldsConfig,
    primary_source_name: &str,
    lyrics_source_name: Option<&str>,
) -> Vec<TaskLogFieldDetail> {
    let mut details = Vec::new();
    let keep = "保留原标签";

    if fields.title {
        if let Some(ref v) = scraped_meta.title {
            details.push(TaskLogFieldDetail {
                field: "title".into(),
                label: "歌曲标题".into(),
                value: v.clone(),
                source: Some(if !candidate.title.is_empty() { primary_source_name } else { keep }.into()),
            });
        }
    }
    if fields.artist {
        if let Some(ref v) = scraped_meta.artist {
            details.push(TaskLogFieldDetail {
                field: "artist".into(),
                label: "艺术家".into(),
                value: v.clone(),
                source: Some(if !candidate.artist.is_empty() { primary_source_name } else { keep }.into()),
            });
        }
    }
    if fields.album_artist {
        if let Some(ref v) = scraped_meta.album_artist {
            let from_cand = candidate.album_artist.is_some() || !candidate.artist.is_empty();
            details.push(TaskLogFieldDetail {
                field: "albumArtist".into(),
                label: "专辑艺术家".into(),
                value: v.clone(),
                source: Some(if from_cand { primary_source_name } else { keep }.into()),
            });
        }
    }
    if fields.album {
        if let Some(ref v) = scraped_meta.album {
            details.push(TaskLogFieldDetail {
                field: "album".into(),
                label: "专辑名".into(),
                value: v.clone(),
                source: Some(if candidate.album.is_some() { primary_source_name } else { keep }.into()),
            });
        }
    }
    if fields.year {
        if let Some(v) = scraped_meta.year {
            details.push(TaskLogFieldDetail {
                field: "year".into(),
                label: "发行年份".into(),
                value: v.to_string(),
                source: Some(if candidate.year.is_some() { primary_source_name } else { keep }.into()),
            });
        }
    }
    if fields.track_number {
        if let Some(v) = scraped_meta.track_number {
            let val = match scraped_meta.total_tracks {
                Some(tot) => format!("{}/{}", v, tot),
                None => v.to_string(),
            };
            details.push(TaskLogFieldDetail {
                field: "trackNumber".into(),
                label: "音轨号".into(),
                value: val,
                source: Some(if candidate.track_number.is_some() { primary_source_name } else { keep }.into()),
            });
        }
    }
    if fields.disc_number {
        if let Some(v) = scraped_meta.disc_number {
            details.push(TaskLogFieldDetail {
                field: "discNumber".into(),
                label: "碟片号".into(),
                value: v.to_string(),
                source: Some(if candidate.disc_number.is_some() { primary_source_name } else { keep }.into()),
            });
        }
    }
    if fields.genre {
        if let Some(ref v) = scraped_meta.genre {
            details.push(TaskLogFieldDetail {
                field: "genre".into(),
                label: "流派".into(),
                value: v.clone(),
                source: Some(if candidate.genre.is_some() { primary_source_name } else { keep }.into()),
            });
        }
    }
    if fields.cover {
        details.push(TaskLogFieldDetail {
            field: "cover".into(),
            label: "专辑封面".into(),
            value: if scraped_meta.cover_url.is_some() {
                "已获取封面".into()
            } else {
                "未获取到封面".into()
            },
            source: candidate.cover_url.as_ref().map(|_| primary_source_name.to_string()),
        });
    }
    if fields.lyrics {
        let lrc_len = scraped_meta
            .lyrics
            .as_deref()
            .map(|s| s.trim().chars().count())
            .unwrap_or(0);
        let is_synced = scraped_meta
            .lyrics
            .as_deref()
            .map(|s| SYNCED_LRC_RE.is_match(s))
            .unwrap_or(false);
        details.push(TaskLogFieldDetail {
            field: "lyrics".into(),
            label: "歌词".into(),
            value: if lrc_len > 0 {
                format!(
                    "{} ({} 字)",
                    if is_synced { "同步歌词" } else { "纯文本歌词" },
                    lrc_len
                )
            } else {
                "未获取到歌词".into()
            },
            source: if lrc_len > 0 {
                Some(lyrics_source_name.unwrap_or(primary_source_name).to_string())
            } else {
                None
            },
        });
    }

    details
}

fn is_album_match(expected_album: Option<&str>, candidate_album: Option<&str>) -> bool {
    let (Some(exp), Some(cand)) = (expected_album, candidate_album) else {
        return false;
    };
    if exp.trim().is_empty() || cand.trim().is_empty() {
        return false;
    }
    token_similarity(Some(exp), Some(cand)) >= 0.65
}

pub fn is_mixed_or_compilation_folder(group_tracks: &[TrackRecord]) -> bool {
    if group_tracks.len() < 2 {
        return false;
    }
    let dir = posix_dirname(&group_tracks[0].relative_path);
    if !dir.is_empty() && dir != "." && MIXED_FOLDER_RE.is_match(&dir) {
        return true;
    }

    let mut distinct_albums: Vec<String> = Vec::new();
    for t in group_tracks {
        let Some(raw_alb) = t.original_meta.album.as_deref().map(str::trim) else {
            continue;
        };
        if raw_alb.is_empty() || is_placeholder_album(Some(raw_alb)) {
            continue;
        }
        if !distinct_albums
            .iter()
            .any(|ex| is_album_match(Some(ex), Some(raw_alb)))
        {
            distinct_albums.push(raw_alb.to_string());
            if distinct_albums.len() >= 2 {
                return true;
            }
        }
    }

    let mut seen_disc_track: HashMap<(u32, u32), usize> = HashMap::new();
    for t in group_tracks {
        if let Some(trk) = t.original_meta.track_number {
            if trk > 0 {
                let disc = t.original_meta.disc_number.unwrap_or(1);
                *seen_disc_track.entry((disc, trk)).or_insert(0) += 1;
            }
        }
    }
    let duplicate_slots = seen_disc_track.values().filter(|&&c| c >= 2).count();
    duplicate_slots >= 2
}

fn get_batch_album_group_key(track: &TrackRecord) -> String {
    let dir = posix_dirname(&track.relative_path);
    if !dir.is_empty() && dir != "." {
        let segments: Vec<&str> = dir.split('/').filter(|s| !s.is_empty()).collect();
        if segments.len() >= 2 && is_disc_subdir(segments[segments.len() - 1]) {
            return format!("dir::{}", segments[..segments.len() - 1].join("/").to_lowercase());
        }
        return format!("dir::{}", dir.to_lowercase());
    }
    track.album_group_key.clone()
}

fn append_scored_results(
    all_candidates: &mut Vec<ScrapeCandidate>,
    seen_ids: &mut HashSet<String>,
    album_preferred: Option<&str>,
    source_id: &str,
    results: Vec<ScrapeCandidate>,
) -> (Option<i32>, Option<ScrapeCandidate>) {
    let mut top_score: Option<i32> = None;
    let mut best_cand: Option<ScrapeCandidate> = None;
    for mut cand in results {
        let is_affinity = album_preferred == Some(source_id) && cand.score >= 65;
        if is_affinity {
            cand.score = (cand.score + 6).min(100);
            cand.match_reason = format!("{} · 同专辑源优先", cand.match_reason);
        }
        if top_score.map_or(true, |ts| cand.score > ts) {
            top_score = Some(cand.score);
            best_cand = Some(cand.clone());
        }
        if seen_ids.insert(cand.id.clone()) {
            all_candidates.push(cand);
        }
    }
    (top_score, best_cand)
}

#[derive(Default, Clone)]
pub struct QueryOverride {
    pub title: Option<String>,
    pub artist: Option<String>,
    pub album: Option<String>,
}

#[derive(Default)]
pub struct ScrapeTrackOptions {
    pub preferred_source: Option<String>,
    pub query_override: Option<QueryOverride>,
    pub search_with_album: bool,
    pub only_update_if_album_matches: Option<String>,
    pub collect_all_candidates: bool,
    pub part_of_batch: bool,
    pub parent_task_id: Option<String>,
    pub ai_debug: Option<TaskLogAiDebug>,
    pub skip_album_affinity: bool,
}

pub async fn scrape_single_track(
    db: &AppDatabase,
    events: &EventHub,
    track_id: &str,
    options: ScrapeTrackOptions,
) -> Result<TrackRecord> {
    let track = db
        .get_track_by_id(track_id)
        .ok_or_else(|| anyhow!("未找到音轨: {}", track_id))?;

    if !options.part_of_batch && events.is_track_busy(track_id) {
        bail!("该曲目正在刮削或整理中，请勿重复提交");
    }

    let settings = db.get_settings();
    let album_preferred = if options.skip_album_affinity {
        None
    } else {
        db.get_album_preferred_source(&track.album_group_key)
    };
    let base_sources = resolve_ordered_sources(
        &settings,
        album_preferred.as_deref(),
        options.preferred_source.as_deref(),
        None,
    );
    if base_sources.is_empty() {
        bail!("请至少在设置中启用一个刮削源");
    }

    let single_task = if !options.part_of_batch {
        let t = db.create_task_history("scrape", &format!("单曲刮削: {}", track.file_name));
        let start_msg = format!("正在刮削: {}", track.file_name);
        events.start_task(
            t.id.clone(),
            "scrape",
            "single",
            vec![track.id.clone()],
            0,
            1,
            start_msg.clone(),
        );
        events.emit_progress(TaskProgressEvent {
            task_id: t.id.clone(),
            task_type: "scrape".into(),
            scope: Some("single".into()),
            phase: "started".into(),
            current: 0,
            total: 1,
            message: start_msg,
            track_id: Some(track.id.clone()),
            track_ids: Some(vec![track.id.clone()]),
            timestamp: String::new(),
        });
        Some(t)
    } else {
        None
    };

    let log_task_id = single_task
        .as_ref()
        .map(|t| t.id.as_str())
        .or(options.parent_task_id.as_deref());

    let res: Result<TrackRecord> = async {
        let has_override = options.query_override.as_ref().map(|o| {
            o.title.as_deref().map(|s| !s.trim().is_empty()).unwrap_or(false)
                || o.artist.as_deref().map(|s| !s.trim().is_empty()).unwrap_or(false)
                || o.album.as_deref().map(|s| !s.trim().is_empty()).unwrap_or(false)
        }).unwrap_or(false);

        let effective_meta =
            resolve_effective_query_meta(&track.relative_path, &track.file_name, &track.original_meta);
        let base_artist = if has_override {
            options
                .query_override
                .as_ref()
                .and_then(|o| o.artist.as_deref())
                .map(str::trim)
                .filter(|s| !s.is_empty())
                .map(ToString::to_string)
        } else {
            effective_meta.artist.clone()
        };
        let artist_aliases = resolve_dynamic_artist_aliases(base_artist.as_deref()).await;

        let mut query = if has_override {
            let ov = options.query_override.as_ref().unwrap();
            ScrapeQuery {
                title: ov
                    .title
                    .as_deref()
                    .map(str::trim)
                    .filter(|s| !s.is_empty())
                    .map(ToString::to_string)
                    .unwrap_or_else(|| effective_meta.title.clone()),
                artist: base_artist.clone(),
                artist_aliases: artist_aliases.clone(),
                album: ov
                    .album
                    .as_deref()
                    .map(str::trim)
                    .filter(|s| !s.is_empty())
                    .map(ToString::to_string),
                duration: track.original_meta.duration,
                search_with_album: options.search_with_album,
            }
        } else {
            ScrapeQuery {
                title: effective_meta.title.clone(),
                artist: base_artist.clone(),
                artist_aliases: artist_aliases.clone(),
                album: effective_meta.album.clone(),
                duration: track.original_meta.duration,
                search_with_album: options.search_with_album,
            }
        };

        let mut all_candidates: Vec<ScrapeCandidate> = Vec::new();
        let mut seen_ids: HashSet<String> = HashSet::new();
        let mut tried_sources: Vec<TaskLogSourceAttempt> = Vec::new();
        let mut errors: Vec<String> = Vec::new();
        let mut ai_debug = options.ai_debug;

        if !options.part_of_batch
            && settings.ai.enabled
            && settings.ai.mode == "always"
            && !settings.ai.api_key.is_empty()
        {
            let folder_hint = posix_dirname(&track.relative_path);
            let mut track_for_ai = track.clone();
            if has_override {
                track_for_ai.original_meta.title = Some(query.title.clone());
                if query.artist.is_some() {
                    track_for_ai.original_meta.artist = query.artist.clone();
                }
                if query.album.is_some() {
                    track_for_ai.original_meta.album = query.album.clone();
                }
            }
            let outcome = resolve_tracks_with_ai(
                &settings.ai,
                &[track_for_ai],
                if folder_hint == "." { None } else { Some(folder_hint.as_str()) },
            )
            .await;
            let hint = outcome.result.as_ref().and_then(|r| r.tracks.first());
            ai_debug = Some(TaskLogAiDebug {
                used: true,
                mode: Some(settings.ai.mode.clone()),
                model: Some(outcome.debug.model),
                endpoint: Some(outcome.debug.endpoint),
                duration_ms: Some(outcome.debug.duration_ms),
                raw_reply: outcome.debug.raw_reply,
                parsed_query: hint.map(|h| TaskLogAiParsedQuery {
                    title: Some(h.title.clone()),
                    artist: h.artist.clone().or_else(|| outcome.result.as_ref().and_then(|r| r.artist.clone())),
                    album: h.album.clone().or_else(|| outcome.result.as_ref().and_then(|r| r.album.clone())),
                }),
                error: outcome.debug.error,
            });
            if let Some(h) = hint {
                if !h.title.is_empty() {
                    query.title = h.title.clone();
                }
                if let Some(ref a) = h.artist {
                    query.artist = Some(a.clone());
                }
                if let Some(ref alb) = h.album {
                    query.album = Some(alb.clone());
                }
            }
        }

        let mut cjk_parts: Vec<Option<&str>> = vec![
            Some(query.title.as_str()),
            query.artist.as_deref(),
            query.album.as_deref(),
        ];
        for a in &query.artist_aliases {
            cjk_parts.push(Some(a.as_str()));
        }
        let is_chinese = has_cjk_text(&cjk_parts);
        let sources = resolve_ordered_sources(
            &settings,
            album_preferred.as_deref(),
            options.preferred_source.as_deref(),
            Some(is_chinese),
        );

        let ctx = ScraperContext {
            discogs_token: if settings.discogs_token.trim().is_empty() {
                None
            } else {
                Some(settings.discogs_token.clone())
            },
        };

        for source_id in &sources {
            let in_primary_tier = if is_chinese {
                is_cjk_source(source_id)
            } else {
                is_intl_source(source_id)
            };
            if !options.collect_all_candidates
                && options.preferred_source.is_none()
                && !in_primary_tier
            {
                let has_primary_match = all_candidates.iter().any(|c| {
                    let c_primary = if is_chinese {
                        is_cjk_source(&c.source_id)
                    } else {
                        is_intl_source(&c.source_id)
                    };
                    c_primary
                        && c.score >= 70
                        && (query.album.is_none()
                            || c.album.is_none()
                            || is_album_match(query.album.as_deref(), c.album.as_deref()))
                });
                if has_primary_match {
                    break;
                }
            }

            let source_name = get_source_display_name(source_id);
            match search_provider(source_id, &query, &ctx).await {
                Ok(results) => {
                    let hits = results.len();
                    let (top_score, best_cand) = append_scored_results(
                        &mut all_candidates,
                        &mut seen_ids,
                        album_preferred.as_deref(),
                        source_id,
                        results,
                    );
                    tried_sources.push(TaskLogSourceAttempt {
                        source_id: source_id.clone(),
                        source_name,
                        hits,
                        top_score,
                        error: None,
                    });
                    let album_ok = query.album.is_none()
                        || best_cand.as_ref().and_then(|c| c.album.as_deref()).is_none()
                        || is_album_match(
                            query.album.as_deref(),
                            best_cand.as_ref().and_then(|c| c.album.as_deref()),
                        );
                    if !options.collect_all_candidates
                        && best_cand.as_ref().map(|c| c.score >= 82).unwrap_or(false)
                        && album_ok
                    {
                        break;
                    }
                }
                Err(err) => {
                    let err_text = err.to_string();
                    tried_sources.push(TaskLogSourceAttempt {
                        source_id: source_id.clone(),
                        source_name: source_name.clone(),
                        hits: 0,
                        top_score: None,
                        error: Some(err_text.clone()),
                    });
                    errors.push(format!("{}: {}", source_name, err_text));
                }
            }
        }

        // Dynamic artist alias fallback
        if !artist_aliases.is_empty() && !all_candidates.iter().any(|c| c.score >= 78) {
            let mut alias_query = query.clone();
            alias_query.artist = Some(artist_aliases[0].clone());
            for source_id in sources.iter().take(2) {
                if let Ok(results) = search_provider(source_id, &alias_query, &ctx).await {
                    append_scored_results(
                        &mut all_candidates,
                        &mut seen_ids,
                        album_preferred.as_deref(),
                        source_id,
                        results,
                    );
                }
            }
        }

        // Targeted album fallback
        if query.album.is_some()
            && !query.search_with_album
            && !all_candidates
                .iter()
                .any(|c| is_album_match(query.album.as_deref(), c.album.as_deref()))
        {
            let mut album_query = query.clone();
            album_query.search_with_album = true;
            for source_id in sources.iter().take(2) {
                if let Ok(results) = search_provider(source_id, &album_query, &ctx).await {
                    append_scored_results(
                        &mut all_candidates,
                        &mut seen_ids,
                        album_preferred.as_deref(),
                        source_id,
                        results,
                    );
                    if all_candidates
                        .iter()
                        .any(|c| is_album_match(query.album.as_deref(), c.album.as_deref()))
                    {
                        break;
                    }
                }
            }
        }

        // No-album fallback
        if query.album.is_some()
            && options.only_update_if_album_matches.is_none()
            && !all_candidates.iter().any(|c| c.score >= 60)
        {
            let mut no_album_query = query.clone();
            no_album_query.album = None;
            no_album_query.search_with_album = false;
            for source_id in sources.iter().take(2) {
                if let Ok(results) = search_provider(source_id, &no_album_query, &ctx).await {
                    append_scored_results(
                        &mut all_candidates,
                        &mut seen_ids,
                        album_preferred.as_deref(),
                        source_id,
                        results,
                    );
                }
            }
        }

        // AI fallback for single-track scraping
        if !options.part_of_batch
            && settings.ai.enabled
            && settings.ai.mode == "fallback"
            && !settings.ai.api_key.is_empty()
            && !all_candidates.iter().any(|c| c.score >= 75)
        {
            let folder_hint = posix_dirname(&track.relative_path);
            let mut track_for_ai = track.clone();
            if has_override {
                track_for_ai.original_meta.title = Some(query.title.clone());
                if query.artist.is_some() {
                    track_for_ai.original_meta.artist = query.artist.clone();
                }
                if query.album.is_some() {
                    track_for_ai.original_meta.album = query.album.clone();
                }
            }
            let outcome = resolve_tracks_with_ai(
                &settings.ai,
                &[track_for_ai],
                if folder_hint == "." { None } else { Some(folder_hint.as_str()) },
            )
            .await;
            let hint = outcome.result.as_ref().and_then(|r| r.tracks.first()).cloned();
            ai_debug = Some(TaskLogAiDebug {
                used: true,
                mode: Some(settings.ai.mode.clone()),
                model: Some(outcome.debug.model),
                endpoint: Some(outcome.debug.endpoint),
                duration_ms: Some(outcome.debug.duration_ms),
                raw_reply: outcome.debug.raw_reply,
                parsed_query: hint.as_ref().map(|h| TaskLogAiParsedQuery {
                    title: Some(h.title.clone()),
                    artist: h.artist.clone().or_else(|| outcome.result.as_ref().and_then(|r| r.artist.clone())),
                    album: h.album.clone().or_else(|| outcome.result.as_ref().and_then(|r| r.album.clone())),
                }),
                error: outcome.debug.error,
            });
            if let Some(h) = hint {
                let ai_query = ScrapeQuery {
                    title: h.title,
                    artist: h.artist.or_else(|| query.artist.clone()),
                    artist_aliases: Vec::new(),
                    album: h.album.clone().or_else(|| query.album.clone()),
                    duration: query.duration,
                    search_with_album: h.album.is_some() || query.album.is_some(),
                };
                for source_id in sources.iter().take(3) {
                    if let Ok(results) = search_provider(source_id, &ai_query, &ctx).await {
                        append_scored_results(
                        &mut all_candidates,
                        &mut seen_ids,
                        album_preferred.as_deref(),
                        source_id,
                        results,
                    );
                    }
                }
            }
        }

        let priority_map: HashMap<&str, usize> = sources
            .iter()
            .enumerate()
            .map(|(i, s)| (s.as_str(), i))
            .collect();
        all_candidates.sort_by(|a, b| {
            b.score.cmp(&a.score).then_with(|| {
                let pa = priority_map.get(a.source_id.as_str()).copied().unwrap_or(99);
                let pb = priority_map.get(b.source_id.as_str()).copied().unwrap_or(99);
                pa.cmp(&pb)
            })
        });

        if let Some(ref required_album) = options.only_update_if_album_matches {
            let matches_req = all_candidates
                .first()
                .map(|b| is_album_match(Some(required_album), b.album.as_deref()))
                .unwrap_or(false);
            if !matches_req {
                return Ok(track.clone());
            }
        }

        const MIN_ACCEPTABLE_SCORE: i32 = 55;
        let best_ok = all_candidates
            .first()
            .map(|b| b.score >= MIN_ACCEPTABLE_SCORE)
            .unwrap_or(false);

        if !best_ok {
            let err_msg = if let Some(best) = all_candidates.first() {
                format!(
                    "未找到高匹配度结果（最高仅 {} 分：{}，低于 {} 分阈值）",
                    best.score, best.title, MIN_ACCEPTABLE_SCORE
                )
            } else if !errors.is_empty() {
                let snippet: Vec<&str> = errors.iter().take(2).map(String::as_str).collect();
                format!("所有刮削源均未匹配 ({})", snippet.join("; "))
            } else {
                "未找到匹配的元数据结果".to_string()
            };
            let kept: Vec<ScrapeCandidate> = all_candidates.into_iter().take(15).collect();
            let next_status = if track.status == "organized" {
                "organized"
            } else {
                "pending_scrape"
            };
            let updated = db
                .update_track_scrape_result(
                    &track.id,
                    next_status,
                    track.scraped_meta.as_ref(),
                    track.matched_source.as_deref(),
                    &kept,
                    Some(&err_msg),
                )
                .ok_or_else(|| anyhow!("更新曲目失败"))?;

            if let Some(tid) = log_task_id {
                db.append_task_log_entry(
                    tid,
                    TaskLogEntry {
                        track_id: Some(track.id.clone()),
                        file_name: track.file_name.clone(),
                        status: "failed".into(),
                        tried_sources: Some(tried_sources),
                        ai_debug,
                        message: Some(err_msg),
                        ..Default::default()
                    },
                );
            }
            if let Some(ref st) = single_task {
                db.finish_task_history(
                    &st.id,
                    "completed",
                    &format!("单曲刮削未匹配: {}", track.file_name),
                    1,
                    0,
                    1,
                );
                events.emit_progress(TaskProgressEvent {
                    task_id: st.id.clone(),
                    task_type: "scrape".into(),
                    scope: Some("single".into()),
                    phase: "completed".into(),
                    current: 1,
                    total: 1,
                    message: format!("未匹配: {}", track.file_name),
                    track_id: Some(track.id.clone()),
                    track_ids: None,
                    timestamp: String::new(),
                });
            }
            return Ok(updated);
        }

        let best = &mut all_candidates[0];
        if !track.album_group_key.is_empty() && !options.skip_album_affinity {
            db.set_album_preferred_source(&track.album_group_key, &best.source_id);
        }

        let primary_source_name = get_source_display_name(&best.source_id);
        let mut lyrics_source_name = if best
            .lyrics
            .as_deref()
            .map(|s| !s.trim().is_empty())
            .unwrap_or(false)
        {
            Some(primary_source_name.clone())
        } else {
            None
        };

        if settings.scrape_fields.lyrics && best.lyrics.is_none() {
            let best_clone = best.clone();
            if let Some(resolved) = resolve_lyrics_with_source(&best_clone, &all_candidates).await {
                all_candidates[0].lyrics = Some(resolved.lyrics);
                lyrics_source_name = Some(resolved.source_name);
            }
        }

        let final_candidates: Vec<ScrapeCandidate> = all_candidates
            .into_iter()
            .take(15)
            .map(|c| {
                if settings.convert_traditional_to_simplified {
                    convert_candidate_to_simplified(&c)
                } else {
                    c
                }
            })
            .collect();
        let final_best = &final_candidates[0];

        let raw_meta = candidate_to_metadata(final_best, &track.original_meta, &settings.scrape_fields);
        let scraped_meta = if settings.convert_traditional_to_simplified {
            convert_metadata_to_simplified(&raw_meta)
        } else {
            raw_meta
        };

        let updated = db
            .update_track_scrape_result(
                &track.id,
                "pending_organize",
                Some(&scraped_meta),
                Some(&final_best.source_id),
                &final_candidates,
                None,
            )
            .ok_or_else(|| anyhow!("更新曲目刮削结果失败"))?;

        let field_details = build_scraped_field_details(
            final_best,
            &scraped_meta,
            &settings.scrape_fields,
            &primary_source_name,
            lyrics_source_name.as_deref(),
        );

        if let Some(tid) = log_task_id {
            db.append_task_log_entry(
                tid,
                TaskLogEntry {
                    track_id: Some(track.id.clone()),
                    file_name: track.file_name.clone(),
                    status: "succeeded".into(),
                    source_id: Some(final_best.source_id.clone()),
                    source_name: Some(primary_source_name.clone()),
                    lyrics_source_name: if settings.scrape_fields.lyrics && scraped_meta.lyrics.is_some() {
                        lyrics_source_name
                    } else {
                        None
                    },
                    match_score: Some(final_best.score),
                    tried_sources: Some(tried_sources),
                    ai_debug,
                    fields: Some(field_details),
                    message: Some(if settings.convert_traditional_to_simplified {
                        format!("{} · 已转简体", final_best.match_reason)
                    } else {
                        final_best.match_reason.clone()
                    }),
                    ..Default::default()
                },
            );
        }

        if let Some(ref st) = single_task {
            let done_msg = format!("单曲刮削完成: {} → {}", track.file_name, primary_source_name);
            db.finish_task_history(&st.id, "completed", &done_msg, 1, 1, 0);
            events.emit_progress(TaskProgressEvent {
                task_id: st.id.clone(),
                task_type: "scrape".into(),
                scope: Some("single".into()),
                phase: "completed".into(),
                current: 1,
                total: 1,
                message: done_msg,
                track_id: Some(track.id.clone()),
                track_ids: None,
                timestamp: String::new(),
            });
        }

        Ok(updated)
    }
    .await;

    if let Some(ref st) = single_task {
        if let Err(ref err) = res {
            let msg = err.to_string();
            db.append_task_log_entry(
                &st.id,
                TaskLogEntry {
                    track_id: Some(track.id.clone()),
                    file_name: track.file_name.clone(),
                    status: "failed".into(),
                    message: Some(msg.clone()),
                    ..Default::default()
                },
            );
            db.finish_task_history(
                &st.id,
                "failed",
                &format!("单曲刮削失败: {} - {}", track.file_name, msg),
                1,
                0,
                1,
            );
            events.emit_progress(TaskProgressEvent {
                task_id: st.id.clone(),
                task_type: "scrape".into(),
                scope: Some("single".into()),
                phase: "failed".into(),
                current: 1,
                total: 1,
                message: format!("刮削失败: {}", msg),
                track_id: Some(track.id.clone()),
                track_ids: None,
                timestamp: String::new(),
            });
        }
        events.finish_task(&st.id);
    }

    res
}

pub async fn apply_track_candidate(
    db: &AppDatabase,
    track_id: &str,
    candidate_id: &str,
) -> Result<TrackRecord> {
    let track = db
        .get_track_by_id(track_id)
        .ok_or_else(|| anyhow!("未找到音轨: {}", track_id))?;

    let mut candidate = track
        .candidates
        .iter()
        .find(|c| c.id == candidate_id)
        .cloned()
        .ok_or_else(|| anyhow!("未找到候选匹配项: {}", candidate_id))?;

    let settings = db.get_settings();
    if !track.album_group_key.is_empty() {
        db.set_album_preferred_source(&track.album_group_key, &candidate.source_id);
    }

    if settings.scrape_fields.lyrics && candidate.lyrics.is_none() {
        if let Some(resolved) = resolve_lyrics_with_source(&candidate, &track.candidates).await {
            candidate.lyrics = Some(resolved.lyrics);
        }
    }

    let effective_cand = if settings.convert_traditional_to_simplified {
        convert_candidate_to_simplified(&candidate)
    } else {
        candidate
    };

    let raw_meta = candidate_to_metadata(&effective_cand, &track.original_meta, &settings.scrape_fields);
    let scraped_meta = if settings.convert_traditional_to_simplified {
        convert_metadata_to_simplified(&raw_meta)
    } else {
        raw_meta
    };

    db.update_track_scrape_result(
        &track.id,
        "pending_organize",
        Some(&scraped_meta),
        Some(&effective_cand.source_id),
        &track.candidates,
        None,
    )
    .ok_or_else(|| anyhow!("更新曲目失败"))
}

pub fn update_track_metadata_manual(
    db: &AppDatabase,
    track_id: &str,
    meta_patch: TrackMetadata,
) -> Result<TrackRecord> {
    let track = db
        .get_track_by_id(track_id)
        .ok_or_else(|| anyhow!("未找到音轨: {}", track_id))?;

    let base = track.scraped_meta.as_ref().unwrap_or(&track.original_meta);
    let merged = base.merged_with(&meta_patch);

    db.update_track_scrape_result(
        &track.id,
        "pending_organize",
        Some(&merged),
        track.matched_source.as_deref(),
        &track.candidates,
        None,
    )
    .ok_or_else(|| anyhow!("更新曲目元数据失败"))
}

pub async fn scrape_batch_tracks(
    db: &AppDatabase,
    events: &EventHub,
    track_ids: Option<Vec<String>>,
) -> Result<BatchResult> {
    let raw_targets: Vec<TrackRecord> = match track_ids {
        Some(ids) if !ids.is_empty() => ids.iter().filter_map(|id| db.get_track_by_id(id)).collect(),
        _ => db.list_tracks(&TrackListFilters {
            status: Some("pending_scrape".into()),
            ..Default::default()
        }),
    };

    let mut targets: Vec<TrackRecord> = raw_targets
        .into_iter()
        .filter(|t| !events.is_track_busy(&t.id))
        .collect();

    if targets.is_empty() {
        return Ok(BatchResult {
            total: 0,
            succeeded: 0,
            failed: 0,
        });
    }

    targets.sort_by(|a, b| a.album_group_key.cmp(&b.album_group_key));
    let total = targets.len();
    let target_ids: Vec<String> = targets.iter().map(|t| t.id.clone()).collect();
    let task = db.create_task_history("scrape", &format!("批量刮削 {} 首音乐", total));
    let start_msg = format!("开始批量刮削 {} 首音乐", total);

    events.start_task(
        task.id.clone(),
        "scrape",
        "batch",
        target_ids.clone(),
        0,
        total,
        start_msg.clone(),
    );
    events.emit_progress(TaskProgressEvent {
        task_id: task.id.clone(),
        task_type: "scrape".into(),
        scope: Some("batch".into()),
        phase: "started".into(),
        current: 0,
        total,
        message: start_msg,
        track_id: None,
        track_ids: Some(target_ids),
        timestamp: String::new(),
    });

    let batch_settings = db.get_settings();
    let mut succeeded = 0usize;
    let mut failed = 0usize;
    let mut ai_pre_hints: HashMap<String, QueryOverride> = HashMap::new();
    let mut ai_pre_debugs: HashMap<String, TaskLogAiDebug> = HashMap::new();
    let mut pre_aligned_ids: HashSet<String> = HashSet::new();

    // Group by folder
    let mut folder_groups: HashMap<String, Vec<TrackRecord>> = HashMap::new();
    let mut folder_order: Vec<String> = Vec::new();
    for t in &targets {
        let key = get_batch_album_group_key(t);
        if !folder_groups.contains_key(&key) {
            folder_order.push(key.clone());
        }
        folder_groups.entry(key).or_default().push(t.clone());
    }

    let mut mixed_keys: HashSet<String> = HashSet::new();
    for (k, group) in &folder_groups {
        if is_mixed_or_compilation_folder(group) {
            mixed_keys.insert(k.clone());
        }
    }

    // AI 'always' mode pre-resolution
    if batch_settings.ai.enabled
        && batch_settings.ai.mode == "always"
        && !batch_settings.ai.api_key.is_empty()
    {
        for key in &folder_order {
            let group = &folder_groups[key];
            let dir = posix_dirname(&group[0].relative_path);
            let outcome = resolve_tracks_with_ai(
                &batch_settings.ai,
                group,
                if dir == "." { None } else { Some(dir.as_str()) },
            )
            .await;
            let mut matched_indices: HashMap<usize, QueryOverride> = HashMap::new();
            if let Some(ref res) = outcome.result {
                for item in &res.tracks {
                    matched_indices.insert(
                        item.index,
                        QueryOverride {
                            title: Some(item.title.clone()),
                            artist: item.artist.clone().or_else(|| res.artist.clone()),
                            album: item.album.clone().or_else(|| res.album.clone()),
                        },
                    );
                }
            }
            for (idx, t) in group.iter().enumerate() {
                let pq = matched_indices.get(&idx).cloned();
                if let Some(ref q) = pq {
                    ai_pre_hints.insert(t.id.clone(), q.clone());
                }
                ai_pre_debugs.insert(
                    t.id.clone(),
                    TaskLogAiDebug {
                        used: true,
                        mode: Some(batch_settings.ai.mode.clone()),
                        model: Some(outcome.debug.model.clone()),
                        endpoint: Some(outcome.debug.endpoint.clone()),
                        duration_ms: Some(outcome.debug.duration_ms),
                        raw_reply: outcome.debug.raw_reply.clone(),
                        parsed_query: pq.map(|q| TaskLogAiParsedQuery {
                            title: q.title,
                            artist: q.artist,
                            album: q.album,
                        }),
                        error: outcome.debug.error.clone(),
                    },
                );
            }
        }
    }

    // Phase 1: Whole-Album-First for placeholder-titled folders
    for key in &folder_order {
        let group = &folder_groups[key];
        if group.len() < 2 || mixed_keys.contains(key) {
            continue;
        }
        let placeholder_count = group
            .iter()
            .filter(|t| is_placeholder_title(t.original_meta.title.as_deref()))
            .count();
        if placeholder_count < (group.len() + 1) / 2 {
            continue;
        }
        let first = &group[0];
        let first_hint = ai_pre_hints.get(&first.id);
        let first_eff = resolve_effective_query_meta(
            &first.relative_path,
            &first.file_name,
            &first.original_meta,
        );
        let expected_album = first_hint
            .and_then(|h| h.album.as_deref())
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .map(ToString::to_string)
            .or(first_eff.album);
        let Some(expected_album) = expected_album else {
            continue;
        };

        let orig_aa = first.original_meta.album_artist.as_deref().map(str::trim);
        let raw_artist = first_hint
            .and_then(|h| h.artist.as_deref())
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .map(ToString::to_string)
            .or_else(|| {
                orig_aa
                    .filter(|a| !is_placeholder_artist(Some(a)))
                    .map(ToString::to_string)
            })
            .or(first_eff.artist);

        let mut expected_artists = Vec::new();
        if let Some(ref ra) = raw_artist {
            expected_artists.push(ra.clone());
            expected_artists.extend(resolve_dynamic_artist_aliases(Some(ra)).await);
        }

        let mut cjk_check: Vec<Option<&str>> = vec![Some(expected_album.as_str())];
        for a in &expected_artists {
            cjk_check.push(Some(a.as_str()));
        }
        let is_chinese = has_cjk_text(&cjk_check);
        let album_sources = resolve_ordered_sources(&batch_settings, None, None, Some(is_chinese));

        if let Some(aligned) = find_best_album_tracklist_match(
            group,
            &expected_album,
            &expected_artists,
            &album_sources,
        )
        .await
        {
            let min_needed = 2usize.max(((group.len() as f64) * 0.65).ceil() as usize);
            if aligned.matches.len() >= min_needed {
                apply_aligned_group(
                    db,
                    &task.id,
                    &batch_settings,
                    group,
                    &aligned,
                    &ai_pre_debugs,
                    &mut pre_aligned_ids,
                    &mut succeeded,
                )
                .await;
            }
        }
    }

    // Phase 2: Per-track scraping
    for (i, track) in targets.iter().enumerate() {
        if pre_aligned_ids.contains(&track.id) {
            let msg = format!("整专对齐 ({}/{}): {}", i + 1, total, track.file_name);
            events.update_task(&task.id, i + 1, total, msg.clone());
            events.emit_progress(TaskProgressEvent {
                task_id: task.id.clone(),
                task_type: "scrape".into(),
                scope: Some("batch".into()),
                phase: "progress".into(),
                current: i + 1,
                total,
                message: msg,
                track_id: Some(track.id.clone()),
                track_ids: None,
                timestamp: String::new(),
            });
            continue;
        }

        let pre_hint = ai_pre_hints.get(&track.id).cloned();
        let search_with_album = pre_hint.as_ref().and_then(|h| h.album.as_ref()).is_some();
        match scrape_single_track(
            db,
            events,
            &track.id,
            ScrapeTrackOptions {
                part_of_batch: true,
                parent_task_id: Some(task.id.clone()),
                skip_album_affinity: true,
                query_override: pre_hint,
                search_with_album,
                ai_debug: ai_pre_debugs.get(&track.id).cloned(),
                ..Default::default()
            },
        )
        .await
        {
            Ok(updated) => {
                if updated.matched_source.is_some() {
                    succeeded += 1;
                } else {
                    failed += 1;
                }
                let matched_name = updated
                    .matched_source
                    .as_deref()
                    .map(|s| format!(" → {}", get_source_display_name(s)))
                    .unwrap_or_else(|| " (未匹配)".to_string());
                let msg = format!("刮削 ({}/{}): {}{}", i + 1, total, track.file_name, matched_name);
                events.update_task(&task.id, i + 1, total, msg.clone());
                events.emit_progress(TaskProgressEvent {
                    task_id: task.id.clone(),
                    task_type: "scrape".into(),
                    scope: Some("batch".into()),
                    phase: "progress".into(),
                    current: i + 1,
                    total,
                    message: msg,
                    track_id: Some(track.id.clone()),
                    track_ids: None,
                    timestamp: String::new(),
                });
            }
            Err(err) => {
                failed += 1;
                let msg = format!("刮削失败 ({}/{}): {} - {}", i + 1, total, track.file_name, err);
                events.update_task(&task.id, i + 1, total, msg.clone());
                events.emit_progress(TaskProgressEvent {
                    task_id: task.id.clone(),
                    task_type: "scrape".into(),
                    scope: Some("batch".into()),
                    phase: "progress".into(),
                    current: i + 1,
                    total,
                    message: msg,
                    track_id: Some(track.id.clone()),
                    track_ids: None,
                    timestamp: String::new(),
                });
            }
        }
    }

    // Phase 3: AI fallback for unmatched tracks
    if batch_settings.ai.enabled
        && batch_settings.ai.mode == "fallback"
        && !batch_settings.ai.api_key.is_empty()
    {
        for key in &folder_order {
            let group = &folder_groups[key];
            let unmatched: Vec<TrackRecord> = group
                .iter()
                .map(|t| db.get_track_by_id(&t.id).unwrap_or_else(|| t.clone()))
                .filter(|t| t.matched_source.is_none())
                .collect();
            if unmatched.is_empty() {
                continue;
            }
            let dir = posix_dirname(&group[0].relative_path);
            let outcome = resolve_tracks_with_ai(
                &batch_settings.ai,
                &unmatched,
                if dir == "." { None } else { Some(dir.as_str()) },
            )
            .await;
            if let Some(ref res) = outcome.result {
                for item in &res.tracks {
                    let Some(target) = unmatched.get(item.index) else {
                        continue;
                    };
                    let parsed_query = QueryOverride {
                        title: Some(item.title.clone()),
                        artist: item.artist.clone().or_else(|| res.artist.clone()),
                        album: item.album.clone().or_else(|| res.album.clone()),
                    };
                    if let Ok(retried) = scrape_single_track(
                        db,
                        events,
                        &target.id,
                        ScrapeTrackOptions {
                            part_of_batch: true,
                            parent_task_id: Some(task.id.clone()),
                            skip_album_affinity: true,
                            search_with_album: parsed_query.album.is_some(),
                            query_override: Some(parsed_query.clone()),
                            ai_debug: Some(TaskLogAiDebug {
                                used: true,
                                mode: Some(batch_settings.ai.mode.clone()),
                                model: Some(outcome.debug.model.clone()),
                                endpoint: Some(outcome.debug.endpoint.clone()),
                                duration_ms: Some(outcome.debug.duration_ms),
                                raw_reply: outcome.debug.raw_reply.clone(),
                                parsed_query: Some(TaskLogAiParsedQuery {
                                    title: parsed_query.title,
                                    artist: parsed_query.artist,
                                    album: parsed_query.album,
                                }),
                                error: outcome.debug.error.clone(),
                            }),
                            ..Default::default()
                        },
                    )
                    .await
                    {
                        if retried.matched_source.is_some() {
                            succeeded += 1;
                            failed = failed.saturating_sub(1);
                        }
                    }
                }
            }
        }
    }

    // Phase 4: Same-album edition unification
    let refreshed_all: Vec<TrackRecord> = targets
        .iter()
        .map(|t| db.get_track_by_id(&t.id).unwrap_or_else(|| t.clone()))
        .filter(|t| {
            t.scraped_meta
                .as_ref()
                .and_then(|m| m.album.as_deref())
                .map(|s| !s.trim().is_empty())
                .unwrap_or(false)
        })
        .collect();

    let mut clusters: Vec<Vec<TrackRecord>> = Vec::new();
    for t in refreshed_all {
        let t_alb = t.scraped_meta.as_ref().unwrap().album.as_deref().unwrap().trim();
        let t_art = t
            .scraped_meta
            .as_ref()
            .and_then(|m| m.album_artist.as_deref().or(m.artist.as_deref()))
            .unwrap_or("")
            .trim();
        let mut placed = false;
        for cluster in &mut clusters {
            let rep = &cluster[0];
            let rep_alb = rep.scraped_meta.as_ref().unwrap().album.as_deref().unwrap().trim();
            let rep_art = rep
                .scraped_meta
                .as_ref()
                .and_then(|m| m.album_artist.as_deref().or(m.artist.as_deref()))
                .unwrap_or("")
                .trim();
            let alb_match = normalize_text(Some(t_alb)) == normalize_text(Some(rep_alb))
                || bilingual_similarity(Some(t_alb), Some(rep_alb)) >= 0.85;
            let art_match = t_art.is_empty()
                || rep_art.is_empty()
                || bilingual_similarity(Some(t_art), Some(rep_art)) >= 0.6;
            if alb_match && art_match {
                cluster.push(t.clone());
                placed = true;
                break;
            }
        }
        if !placed {
            clusters.push(vec![t]);
        }
    }

    for cluster in clusters {
        if cluster.len() < 2 {
            continue;
        }
        let score_rep = |t: &TrackRecord| -> f64 {
            let alb = t
                .scraped_meta
                .as_ref()
                .and_then(|m| m.album.as_deref())
                .unwrap_or("")
                .trim();
            let mut s = 0.0;
            if t.candidates.first().and_then(|c| c.year).is_some() {
                s += 40.0;
            }
            if t.scraped_meta.as_ref().and_then(|m| m.year).is_some() {
                s += 15.0;
            }
            if t.scraped_meta.as_ref().and_then(|m| m.cover_url.as_ref()).is_some() {
                s += 20.0;
            }
            if t.scraped_meta.as_ref().and_then(|m| m.album_artist.as_ref()).is_some() {
                s += 10.0;
            }
            if !PAREN_ANY_RE.is_match(alb) {
                s += 25.0;
            }
            s -= (alb.chars().count() as f64 * 0.2).min(20.0);
            s
        };
        let canonical = cluster
            .iter()
            .max_by(|a, b| {
                score_rep(a)
                    .partial_cmp(&score_rep(b))
                    .unwrap_or(std::cmp::Ordering::Equal)
            })
            .unwrap();
        let can_meta = canonical.scraped_meta.as_ref().unwrap();
        let can_album = can_meta.album.clone();
        let can_artist = can_meta.album_artist.clone().or_else(|| can_meta.artist.clone());
        let can_year = can_meta.year;
        let can_cover = can_meta.cover_url.clone();

        for t in &cluster {
            let Some(ref sm) = t.scraped_meta else {
                continue;
            };
            let mut next = sm.clone();
            if can_album.is_some() {
                next.album = can_album.clone();
            }
            if can_artist.is_some() {
                next.album_artist = can_artist.clone();
            }
            if can_year.is_some() {
                next.year = can_year;
            }
            if can_cover.is_some() {
                next.cover_url = can_cover.clone();
            }
            if next != *sm {
                db.update_track_scrape_result(
                    &t.id,
                    &t.status,
                    Some(&next),
                    t.matched_source.as_deref(),
                    &t.candidates,
                    t.last_error.as_deref(),
                );
            }
        }
    }

    let summary = format!(
        "批量刮削完成：共 {} 首，成功 {} 首，未匹配/失败 {} 首",
        total, succeeded, failed
    );
    db.finish_task_history(&task.id, "completed", &summary, total, succeeded, failed);
    events.emit_progress(TaskProgressEvent {
        task_id: task.id.clone(),
        task_type: "scrape".into(),
        scope: Some("batch".into()),
        phase: "completed".into(),
        current: total,
        total,
        message: summary,
        track_id: None,
        track_ids: None,
        timestamp: String::new(),
    });
    events.finish_task(&task.id);

    Ok(BatchResult {
        total,
        succeeded,
        failed,
    })
}

#[allow(clippy::too_many_arguments)]
async fn apply_aligned_group(
    db: &AppDatabase,
    task_id: &str,
    batch_settings: &AppSettings,
    group: &[TrackRecord],
    aligned: &AlignedAlbumMatch,
    ai_pre_debugs: &HashMap<String, TaskLogAiDebug>,
    pre_aligned_ids: &mut HashSet<String>,
    succeeded: &mut usize,
) {
    let source_name = get_source_display_name(&aligned.release.source_id);
    for t in group {
        let Some(cand) = aligned.matches.get(&t.id) else {
            continue;
        };
        let mut merged_cands = vec![cand.clone()];
        for old in &t.candidates {
            if old.id != cand.id && merged_cands.len() < 15 {
                merged_cands.push(old.clone());
            }
        }
        db.update_track_scrape_result(
            &t.id,
            &t.status,
            t.scraped_meta.as_ref(),
            t.matched_source.as_deref(),
            &merged_cands,
            None,
        );
        if let Ok(updated) = apply_track_candidate(db, &t.id, &cand.id).await {
            pre_aligned_ids.insert(t.id.clone());
            *succeeded += 1;
            let fields = updated.scraped_meta.as_ref().map(|sm| {
                build_scraped_field_details(cand, sm, &batch_settings.scrape_fields, &source_name, None)
            });
            db.append_task_log_entry(
                task_id,
                TaskLogEntry {
                    track_id: Some(updated.id.clone()),
                    file_name: updated.file_name.clone(),
                    status: "succeeded".into(),
                    source_id: Some(aligned.release.source_id.clone()),
                    source_name: Some(source_name.clone()),
                    match_score: Some(cand.score),
                    ai_debug: ai_pre_debugs.get(&t.id).cloned(),
                    fields,
                    message: Some(format!(
                        "整专匹配: {} · {} ({}分)",
                        source_name, aligned.release.album_title, cand.score
                    )),
                    ..Default::default()
                },
            );
        }
    }
}
