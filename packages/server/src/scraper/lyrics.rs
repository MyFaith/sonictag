use base64::Engine;
use once_cell::sync::Lazy;
use regex::Regex;
use serde::Deserialize;

use crate::chinese::to_simplified_str;
use crate::models::{get_source_display_name, ScrapeCandidate};
use crate::scraper::base::{fetch_json, title_similarity, token_similarity, ScrapeQuery};
use crate::scraper::providers::{fetch_netease_lyric_raw, search_qq};

static HTML_NUM_ENTITY_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"&#(\d+);").unwrap());
static MEDLEY_SEP_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"[+/×]").unwrap());
static MEDLEY_SPACED_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"\s*[+/×]\s*").unwrap());
static ARTIST_SPLIT_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"\s*[/、,]\s*").unwrap());

fn decode_html_entities(input: &str) -> String {
    let step1 = HTML_NUM_ENTITY_RE.replace_all(input, |caps: &regex::Captures| {
        caps[1]
            .parse::<u32>()
            .ok()
            .and_then(char::from_u32)
            .map(|c| c.to_string())
            .unwrap_or_default()
    });
    step1
        .replace("&apos;", "'")
        .replace("&quot;", "\"")
        .replace("&amp;", "&")
        .replace("&lt;", "<")
        .replace("&gt;", ">")
}

fn clean_lrc(raw: Option<&str>) -> Option<String> {
    let raw = raw?;
    let cleaned = decode_html_entities(raw)
        .trim_start_matches('\u{FEFF}')
        .trim()
        .to_string();
    if cleaned.chars().count() < 15 {
        return None;
    }
    Some(cleaned)
}

pub async fn fetch_netease_lyric(song_id: &str) -> Option<String> {
    let raw = fetch_netease_lyric_raw(song_id).await?;
    clean_lrc(Some(&raw))
}

#[derive(Deserialize)]
struct QQLyricResp {
    lyric: Option<String>,
}

pub async fn fetch_qq_lyric(song_mid: &str) -> Option<String> {
    let url = format!(
        "https://c.y.qq.com/lyric/fcgi-bin/fcg_query_lyric_new.fcg?songmid={}&format=json&nobase64=1",
        urlencoding::encode(song_mid)
    );
    let data = fetch_json::<QQLyricResp>(
        &url,
        reqwest::Method::GET,
        &[("Referer", "https://y.qq.com/")],
        None,
        4500,
    )
    .await
    .ok()?;
    clean_lrc(data.lyric.as_deref())
}

#[derive(Deserialize)]
struct KugouLyricSearchResp {
    candidates: Option<Vec<KugouLyricCand>>,
}

#[derive(Deserialize)]
struct KugouLyricCand {
    id: Option<String>,
    accesskey: Option<String>,
    song: Option<String>,
    duration: Option<u64>,
    score: Option<f64>,
}

#[derive(Deserialize)]
struct KugouLyricDownloadResp {
    content: Option<String>,
}

async fn search_kugou_lyric_candidates(
    title: &str,
    artist: Option<&str>,
    duration_sec: Option<u32>,
) -> Vec<KugouLyricCand> {
    let keyword = match artist.filter(|a| !a.is_empty()) {
        Some(a) => format!("{} - {}", a, title),
        None => title.to_string(),
    };
    if keyword.trim().is_empty() {
        return Vec::new();
    }
    let dur_ms = duration_sec
        .map(|d| (d as u64 * 1000).to_string())
        .unwrap_or_default();
    let url = format!(
        "http://krcs.kugou.com/search?ver=1&man=yes&client=mobi&keyword={}&duration={}",
        urlencoding::encode(&keyword),
        dur_ms
    );
    fetch_json::<KugouLyricSearchResp>(&url, reqwest::Method::GET, &[], None, 4500)
        .await
        .ok()
        .and_then(|d| d.candidates)
        .unwrap_or_default()
}

pub async fn fetch_kugou_lyric_by_query(
    title: &str,
    artist: Option<&str>,
    duration_sec: Option<u32>,
) -> Option<String> {
    let mut candidates = search_kugou_lyric_candidates(title, artist, duration_sec).await;
    if candidates.is_empty() {
        let simp_title = to_simplified_str(title);
        let simp_artist = artist.map(to_simplified_str);
        if simp_title != title || simp_artist.as_deref() != artist {
            candidates =
                search_kugou_lyric_candidates(&simp_title, simp_artist.as_deref(), duration_sec)
                    .await;
        }
    }
    if candidates.is_empty() {
        return None;
    }

    let mut scored: Vec<(f64, KugouLyricCand)> = candidates
        .into_iter()
        .filter(|c| c.id.is_some() && c.accesskey.is_some())
        .filter_map(|c| {
            let song_sim = c
                .song
                .as_deref()
                .map(|s| title_similarity(Some(title), Some(s)))
                .unwrap_or(0.6);
            if song_sim < 0.45 {
                return None;
            }
            let dur_diff = match (duration_sec, c.duration) {
                (Some(ds), Some(ms)) => (ms as f64 / 1000.0 - ds as f64).abs(),
                _ => 0.0,
            };
            let dur_penalty = if dur_diff > 30.0 {
                0.35
            } else if dur_diff > 12.0 {
                0.1
            } else {
                0.0
            };
            let rank = song_sim - dur_penalty + (c.score.unwrap_or(0.0) / 100.0) * 0.15;
            Some((rank, c))
        })
        .collect();

    scored.sort_by(|a, b| b.0.partial_cmp(&a.0).unwrap_or(std::cmp::Ordering::Equal));
    let best = scored.into_iter().next()?.1;
    let id = best.id?;
    let key = best.accesskey?;

    let dl_url = format!(
        "http://lyrics.kugou.com/download?ver=1&client=pc&id={}&accesskey={}&fmt=lrc&charset=utf8",
        urlencoding::encode(&id),
        urlencoding::encode(&key)
    );
    let dl: KugouLyricDownloadResp =
        fetch_json(&dl_url, reqwest::Method::GET, &[], None, 4500)
            .await
            .ok()?;
    let b64 = dl.content?;
    let bytes = base64::engine::general_purpose::STANDARD.decode(b64).ok()?;
    let decoded = String::from_utf8(bytes).ok()?;
    clean_lrc(Some(&decoded))
}

#[derive(Deserialize)]
struct LrclibItem {
    #[serde(rename = "trackName")]
    track_name: Option<String>,
    #[serde(rename = "artistName")]
    artist_name: Option<String>,
    duration: Option<f64>,
    #[serde(rename = "syncedLyrics")]
    synced_lyrics: Option<String>,
    #[serde(rename = "plainLyrics")]
    plain_lyrics: Option<String>,
}

pub async fn fetch_lrclib_lyric(
    title: &str,
    artist: Option<&str>,
    duration_sec: Option<u32>,
) -> Option<String> {
    let mut url = format!(
        "https://lrclib.net/api/search?track_name={}",
        urlencoding::encode(title)
    );
    if let Some(a) = artist.filter(|s| !s.is_empty()) {
        url.push_str(&format!("&artist_name={}", urlencoding::encode(a)));
    }
    let data: Vec<LrclibItem> = fetch_json(
        &url,
        reqwest::Method::GET,
        &[("User-Agent", "SonicTag/1.0.0")],
        None,
        5000,
    )
    .await
    .ok()?;

    let query_has_medley = MEDLEY_SEP_RE.is_match(title);
    let mut scored: Vec<(f64, LrclibItem)> = data
        .into_iter()
        .filter(|d| {
            d.synced_lyrics.as_deref().map(|s| !s.trim().is_empty()).unwrap_or(false)
                || d.plain_lyrics.as_deref().map(|s| !s.trim().is_empty()).unwrap_or(false)
        })
        .filter_map(|d| {
            let tn = d.track_name.as_deref().unwrap_or("").trim();
            if !query_has_medley && MEDLEY_SPACED_RE.is_match(tn) {
                return None;
            }
            let t_sim = if tn.is_empty() {
                0.0
            } else {
                title_similarity(Some(title), Some(tn))
            };
            let a_sim = match (artist, d.artist_name.as_deref()) {
                (Some(a), Some(da)) if !a.is_empty() && !da.is_empty() => {
                    token_similarity(Some(a), Some(da))
                }
                _ => 0.6,
            };
            if t_sim < 0.55
                || (artist.is_some() && d.artist_name.is_some() && a_sim < 0.35)
            {
                return None;
            }
            let dur_diff = match (duration_sec, d.duration) {
                (Some(ds), Some(dd)) => (dd - ds as f64).abs(),
                _ => 0.0,
            };
            if duration_sec.is_some() && d.duration.is_some() && dur_diff > 40.0 {
                return None;
            }
            let synced_bonus = if d
                .synced_lyrics
                .as_deref()
                .map(|s| !s.trim().is_empty())
                .unwrap_or(false)
            {
                0.25
            } else {
                0.0
            };
            let dur_bonus = if duration_sec.is_some() && d.duration.is_some() {
                (0.15 - dur_diff * 0.004).max(0.0)
            } else {
                0.0
            };
            Some((t_sim + a_sim * 0.5 + synced_bonus + dur_bonus, d))
        })
        .collect();

    scored.sort_by(|a, b| b.0.partial_cmp(&a.0).unwrap_or(std::cmp::Ordering::Equal));
    let best = scored.into_iter().next()?.1;
    let raw = best
        .synced_lyrics
        .as_deref()
        .filter(|s| !s.trim().is_empty())
        .or(best.plain_lyrics.as_deref());
    clean_lrc(raw)
}

pub struct ResolvedLyrics {
    pub lyrics: String,
    pub source_name: String,
}

async fn fetch_native_candidate_lyrics(candidate: &ScrapeCandidate) -> Option<ResolvedLyrics> {
    if let Some(cleaned) = clean_lrc(candidate.lyrics.as_deref()) {
        return Some(ResolvedLyrics {
            lyrics: cleaned,
            source_name: get_source_display_name(&candidate.source_id),
        });
    }
    if candidate.source_id == "qq" && !candidate.source_track_id.is_empty() {
        if let Some(lrc) = fetch_qq_lyric(&candidate.source_track_id).await {
            return Some(ResolvedLyrics {
                lyrics: lrc,
                source_name: "QQ音乐".into(),
            });
        }
    } else if candidate.source_id == "netease" && !candidate.source_track_id.is_empty() {
        if let Some(lrc) = fetch_netease_lyric(&candidate.source_track_id).await {
            return Some(ResolvedLyrics {
                lyrics: lrc,
                source_name: "网易云音乐".into(),
            });
        }
    }
    None
}

pub async fn resolve_lyrics_with_source(
    candidate: &ScrapeCandidate,
    fallback_candidates: &[ScrapeCandidate],
) -> Option<ResolvedLyrics> {
    if let Some(primary) = fetch_native_candidate_lyrics(candidate).await {
        return Some(primary);
    }

    for alt in fallback_candidates {
        if alt.id == candidate.id || alt.score < 70 {
            continue;
        }
        if title_similarity(Some(&candidate.title), Some(&alt.title)) < 0.6 {
            continue;
        }
        if let Some(alt_res) = fetch_native_candidate_lyrics(alt).await {
            return Some(alt_res);
        }
    }

    let primary_artist = ARTIST_SPLIT_RE
        .split(&candidate.artist)
        .next()
        .map(str::trim)
        .filter(|s| !s.is_empty());

    if candidate.source_id != "qq" {
        let q = ScrapeQuery {
            title: to_simplified_str(&candidate.title),
            artist: primary_artist.map(to_simplified_str),
            album: candidate.album.as_deref().map(to_simplified_str),
            duration: candidate.duration,
            ..Default::default()
        };
        if let Ok(qq_cands) = search_qq(&q).await {
            if let Some(best_qq) = qq_cands.into_iter().find(|c| {
                c.score >= 75
                    && title_similarity(Some(&candidate.title), Some(&c.title)) >= 0.65
                    && match (candidate.duration, c.duration) {
                        (Some(a), Some(b)) => (a as i64 - b as i64).abs() <= 15,
                        _ => true,
                    }
            }) {
                if !best_qq.source_track_id.is_empty() {
                    if let Some(lrc) = fetch_qq_lyric(&best_qq.source_track_id).await {
                        return Some(ResolvedLyrics {
                            lyrics: lrc,
                            source_name: "QQ音乐".into(),
                        });
                    }
                }
            }
        }
    }

    if let Some(kugou_lrc) =
        fetch_kugou_lyric_by_query(&candidate.title, primary_artist, candidate.duration).await
    {
        return Some(ResolvedLyrics {
            lyrics: kugou_lrc,
            source_name: "酷狗音乐".into(),
        });
    }

    if let Some(lrclib_lrc) =
        fetch_lrclib_lyric(&candidate.title, primary_artist, candidate.duration).await
    {
        return Some(ResolvedLyrics {
            lyrics: lrclib_lrc,
            source_name: "LRCLIB".into(),
        });
    }

    None
}
