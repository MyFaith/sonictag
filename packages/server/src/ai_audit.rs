use anyhow::{anyhow, bail, Result};
use chrono::Utc;
use once_cell::sync::Lazy;
use regex::Regex;
use serde_json::{json, Value};
use sha2::{Digest, Sha256};
use std::collections::{HashMap, HashSet};
use std::path::Path;

use crate::ai::{call_ai_model, extract_json_object};
use crate::chinese::to_simplified_str;
use crate::db::{AppDatabase, TrackListFilters};
use crate::events::EventHub;
use crate::models::{
    get_source_display_name, AiAuditFieldCheck, AiAuditResult, AppSettings, BatchResult,
    TaskLogEntry, TaskProgressEvent, TrackRecord,
};
use crate::tagger::download_cover_buffer;
use crate::template::render_path_template;

static LRC_HEADER_RE: Lazy<Regex> = Lazy::new(|| {
    Regex::new(r"(?i)^\[(?:ti|ar|al|by|offset|re|ve|id|hash|sign|qq|total|language|kana|tool):[^\]]*\]$").unwrap()
});
static LRC_TIME_RE: Lazy<Regex> =
    Lazy::new(|| Regex::new(r"\[\d{1,3}:\d{2}(?:\.\d{1,3})?\]").unwrap());
static SYNCED_LRC_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"\[\d{2}:\d{2}").unwrap());

pub fn extract_lyrics_snippet(raw: Option<&str>, max_lines: usize, max_chars: usize) -> String {
    let Some(raw) = raw else {
        return String::new();
    };
    if raw.trim().is_empty() {
        return String::new();
    }
    let mut lines = Vec::new();
    for line in raw.lines() {
        let trimmed = line.trim();
        if trimmed.is_empty() || LRC_HEADER_RE.is_match(trimmed) {
            continue;
        }
        let cleaned = LRC_TIME_RE.replace_all(trimmed, "").trim().to_string();
        if cleaned.is_empty() {
            continue;
        }
        lines.push(cleaned);
        if lines.len() >= max_lines {
            break;
        }
    }
    let joined = lines.join(" / ");
    if joined.chars().count() > max_chars {
        let truncated: String = joined.chars().take(max_chars).collect();
        format!("{}…", truncated)
    } else {
        joined
    }
}

pub fn resolve_target_display_path(track: &TrackRecord, settings: &AppSettings) -> String {
    if let Some(ref target_path) = track.target_path {
        if !settings.target_dir.trim().is_empty() {
            let root = Path::new(&settings.target_dir);
            let tp = Path::new(target_path);
            if let Ok(rel) = tp.strip_prefix(root) {
                return rel.to_string_lossy().replace('\\', "/");
            }
        }
        return target_path.clone();
    }

    let effective_meta = match &track.scraped_meta {
        Some(scr) => track.original_meta.merged_with(scr),
        None => track.original_meta.clone(),
    };
    render_path_template(&settings.path_template, &effective_meta, &track.ext).relative_path
}

pub fn compute_changed_tag_fields(track: &TrackRecord, settings: &AppSettings) -> Vec<String> {
    let effective = match &track.scraped_meta {
        Some(scr) => track.original_meta.merged_with(scr),
        None => track.original_meta.clone(),
    };
    let norm = |val: Option<String>| -> String {
        let Some(v) = val else {
            return String::new();
        };
        let trimmed = v.trim();
        if trimmed.is_empty() {
            return String::new();
        }
        if settings.convert_traditional_to_simplified {
            to_simplified_str(trimmed)
        } else {
            trimmed.to_string()
        }
    };

    let pairs: [(&str, Option<String>, Option<String>); 8] = [
        ("title", track.original_meta.title.clone(), effective.title),
        ("artist", track.original_meta.artist.clone(), effective.artist),
        (
            "albumArtist",
            track.original_meta.album_artist.clone(),
            effective.album_artist,
        ),
        ("album", track.original_meta.album.clone(), effective.album),
        (
            "year",
            track.original_meta.year.map(|v| v.to_string()),
            effective.year.map(|v| v.to_string()),
        ),
        (
            "trackNumber",
            track.original_meta.track_number.map(|v| v.to_string()),
            effective.track_number.map(|v| v.to_string()),
        ),
        (
            "discNumber",
            track.original_meta.disc_number.map(|v| v.to_string()),
            effective.disc_number.map(|v| v.to_string()),
        ),
        ("genre", track.original_meta.genre.clone(), effective.genre),
    ];

    let mut changed = Vec::new();
    for (k, orig, eff) in pairs {
        if norm(orig) != norm(eff) {
            changed.push(k.to_string());
        }
    }
    changed
}

pub fn compute_track_audit_snapshot_hash(track: &TrackRecord, settings: &AppSettings) -> String {
    let effective = match &track.scraped_meta {
        Some(scr) => track.original_meta.merged_with(scr),
        None => track.original_meta.clone(),
    };
    let payload = json!({
        "relativePath": track.relative_path,
        "targetDisplayPath": resolve_target_display_path(track, settings),
        "matchedSource": track.matched_source,
        "original": {
            "title": track.original_meta.title,
            "artist": track.original_meta.artist,
            "albumArtist": track.original_meta.album_artist,
            "album": track.original_meta.album,
            "year": track.original_meta.year,
            "trackNumber": track.original_meta.track_number,
            "discNumber": track.original_meta.disc_number,
            "genre": track.original_meta.genre,
            "hasEmbeddedCover": track.original_meta.has_embedded_cover,
            "lyricsLen": track.original_meta.lyrics.as_deref().map(|s| s.len()).unwrap_or(0),
        },
        "target": {
            "title": effective.title,
            "artist": effective.artist,
            "albumArtist": effective.album_artist,
            "album": effective.album,
            "year": effective.year,
            "trackNumber": effective.track_number,
            "discNumber": effective.disc_number,
            "genre": effective.genre,
            "coverUrl": effective.cover_url,
            "lyricsHead": extract_lyrics_snippet(effective.lyrics.as_deref(), 4, 140),
        },
    });
    let mut hasher = Sha256::new();
    hasher.update(payload.to_string().as_bytes());
    let hex_str = hex::encode(hasher.finalize());
    hex_str.chars().take(16).collect()
}

fn field_label(field: &str) -> Option<&'static str> {
    match field {
        "title" => Some("歌曲标题"),
        "artist" => Some("艺术家"),
        "albumArtist" => Some("专辑艺术家"),
        "album" => Some("专辑名"),
        "year" => Some("发行年份"),
        "trackNumber" => Some("音轨号"),
        "discNumber" => Some("碟片号"),
        "genre" => Some("流派"),
        "cover" => Some("专辑封面"),
        "lyrics" => Some("歌词内容"),
        _ => None,
    }
}

fn normalize_checks(raw_checks: Option<&Value>) -> Vec<AiAuditFieldCheck> {
    let mut by_field: HashMap<String, AiAuditFieldCheck> = HashMap::new();
    let mut order: Vec<String> = Vec::new();
    if let Some(arr) = raw_checks.and_then(|v| v.as_array()) {
        for item in arr {
            let Some(obj) = item.as_object() else {
                continue;
            };
            let Some(field) = obj.get("field").and_then(|v| v.as_str()) else {
                continue;
            };
            let Some(label) = field_label(field) else {
                continue;
            };
            let status = match obj.get("status").and_then(|v| v.as_str()) {
                Some("error") => "error",
                Some("warn") => "warn",
                _ => "ok",
            };
            let detail = obj
                .get("detail")
                .and_then(|v| v.as_str())
                .map(str::trim)
                .filter(|s| !s.is_empty())
                .unwrap_or(if status == "ok" { "一致" } else { "存在差异" });

            if !by_field.contains_key(field) {
                order.push(field.to_string());
            }
            by_field.insert(
                field.to_string(),
                AiAuditFieldCheck {
                    field: field.to_string(),
                    label: label.to_string(),
                    status: status.to_string(),
                    detail: detail.to_string(),
                },
            );
        }
    }
    order
        .into_iter()
        .filter_map(|k| by_field.remove(&k))
        .collect()
}

fn assert_ai_ready(settings: &AppSettings) -> Result<()> {
    if !settings.ai.enabled
        || settings.ai.api_key.trim().is_empty()
        || settings.ai.model.trim().is_empty()
    {
        bail!("请先在系统设置 → AI 配置中启用并填写完整的 AI 接口配置");
    }
    Ok(())
}

pub async fn audit_single_track(db: &AppDatabase, track_id: &str) -> Result<TrackRecord> {
    let settings = db.get_settings();
    assert_ai_ready(&settings)?;

    let track = db
        .get_track_by_id(track_id)
        .ok_or_else(|| anyhow!("未找到音轨: {}", track_id))?;

    let effective_meta = match &track.scraped_meta {
        Some(scr) => track.original_meta.merged_with(scr),
        None => track.original_meta.clone(),
    };
    let target_display_path = resolve_target_display_path(&track, &settings);
    let snapshot_hash = compute_track_audit_snapshot_hash(&track, &settings);

    let target_cover_url = effective_meta
        .cover_url
        .as_deref()
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .map(ToString::to_string);
    let cover_accessible = if let Some(ref url) = target_cover_url {
        let buf = download_cover_buffer(Some(url)).await;
        Some(buf.map(|b| b.len() > 256).unwrap_or(false))
    } else {
        None
    };

    let album_majority_cover = if !track.album_group_key.is_empty() {
        db.get_majority_cover_url_for_album_group(&track.album_group_key)
    } else {
        None
    };
    let cover_matches_album_consensus = match (&album_majority_cover, &target_cover_url) {
        (Some(maj), Some(cur)) => Some(maj == cur),
        _ => None,
    };

    let mut duplicate_track_number_in_album = false;
    if !track.album_group_key.is_empty() {
        if let Some(trk_no) = effective_meta.track_number {
            let target_disc = effective_meta.disc_number.unwrap_or(1);
            let siblings = db.list_tracks(&TrackListFilters::default());
            duplicate_track_number_in_album = siblings.iter().any(|s| {
                if s.album_group_key != track.album_group_key || s.id == track.id {
                    return false;
                }
                let sm = match &s.scraped_meta {
                    Some(scr) => s.original_meta.merged_with(scr),
                    None => s.original_meta.clone(),
                };
                sm.track_number == Some(trk_no) && sm.disc_number.unwrap_or(1) == target_disc
            });
        }
    }

    let source_name = track
        .matched_source
        .as_deref()
        .map(get_source_display_name)
        .unwrap_or_else(|| "未刮削".to_string());

    let orig_lyrics_snippet = extract_lyrics_snippet(track.original_meta.lyrics.as_deref(), 6, 220);
    let target_lyrics_snippet = extract_lyrics_snippet(effective_meta.lyrics.as_deref(), 6, 220);

    let system_prompt = [
        "你是一个严谨且简洁的音乐曲库质检专家。请核对单首音乐的「整理前原始信息」与「刮削/整理后信息」（含全部标签、封面与歌词），给出准确率百分比（0-100）。",
        "重要判定规则：",
        "1. 属于「合理规范化/平台版本正常差异」的改动，对应字段 check 的 status 必须标为 \"ok\"，不要扣分，也不要写入 issues：",
        "   - 文件名与目录路径变动（original.fileName / relativePath 与 target.targetRelativePath 不同）是整理按模板重命名的必然行为，不属于核对差异项，绝不扣分、绝不写入 issues；原文件名仅用于辅助识别这首歌原本是什么曲目；",
        "   - 简繁转换（軌跡→轨迹）、外文+中文归一化（Jay Chou (周杰倫)→周杰伦）、补充原本缺失的专辑艺人（—→陶喆）、流派英文转中文（Pop→国语流行乐）、纯音乐/钢琴版/伴奏版没有歌词；",
        "   - 纯音轨号顺延差异：只要歌名、歌手、专辑与歌词匹配准确，且同碟没有重号冲突（duplicateTrackNumberInAlbum 为 false），因数字流媒体版本多/少前奏或加曲导致的音轨号顺延（如 11→12、13→14）属于正常现象，trackNumber 标为 \"ok\"（可注明\"流媒体曲序差异\"），不要扣分也不要写入 issues；",
        "   - 同专辑年份微差：若原本无年份现已补全，或专辑名实质一致仅因实体版/数字再版/跨年发行导致年份不同（如 1992 原版 vs 2002 重制版），year 标为 \"ok\"，不要扣分。",
        "2. 只有存在「真实异常或需人工确认的问题」时，才标为 \"warn\" 或 \"error\" 并写入 issues：",
        "   - 歌名或歌手错误匹配成另一首歌；",
        "   - 误匹配到精选集/其他专辑：原曲目属于特定原版专辑，但整理后专辑名和年份变成了精选集、合辑或演唱会版（如「精选」「Greatest Hits」「Live」），应在 album 或 year 标为 \"warn\" 提示建议换回原版；",
        "   - 版本明显冲突（如原文件为伴奏/Karaoke/Live/钢琴版，整理后变成普通人声版，或标题出现重复后缀如「(钢琴版) [钢琴版]」）；",
        "   - 同碟片内音轨号重复冲突（duplicateTrackNumberInAlbum 为 true）、碟号（discNumber）错位（如 CD2 变成 CD1），或发行年份明显错误；",
        "   - 封面缺失、链接失效（coverAccessible=false）或与同专辑封面不一致（coverMatchesAlbumConsensus=false）；",
        "   - 普通人声歌曲缺少歌词，或歌词正文与歌名明显不符（如歌名为《轨迹》却出现《彩虹》歌词）。",
        "3. 输出务必精炼：summary 用 1 句话概括结论；issues 只列真正的问题（每条不超过 20 字，无问题则为空数组 []）；checks 中 detail 控制在 15 字以内。",
        "4. 必须严格输出合法 JSON（不要 markdown 说明文字）：",
        r#"{"accuracy":95,"verdict":"高度准确","summary":"1句话中文总结","checks":[{"field":"title","status":"ok|warn|error","detail":"简短说明"},{"field":"artist","status":"ok|warn|error","detail":"..."},{"field":"albumArtist","status":"ok|warn|error","detail":"..."},{"field":"album","status":"ok|warn|error","detail":"..."},{"field":"year","status":"ok|warn|error","detail":"..."},{"field":"trackNumber","status":"ok|warn|error","detail":"..."},{"field":"discNumber","status":"ok|warn|error","detail":"..."},{"field":"genre","status":"ok|warn|error","detail":"..."},{"field":"cover","status":"ok|warn|error","detail":"..."},{"field":"lyrics","status":"ok|warn|error","detail":"..."}],"issues":["简短问题点"]}"#,
    ]
    .join("\n");

    let comparison_payload = json!({
        "status": track.status,
        "matchedSource": source_name,
        "convertTraditionalToSimplified": settings.convert_traditional_to_simplified,
        "original": {
            "relativePath": track.relative_path,
            "fileName": track.file_name,
            "title": track.original_meta.title,
            "artist": track.original_meta.artist,
            "albumArtist": track.original_meta.album_artist,
            "album": track.original_meta.album,
            "year": track.original_meta.year,
            "trackNumber": track.original_meta.track_number,
            "discNumber": track.original_meta.disc_number,
            "genre": track.original_meta.genre,
            "durationSec": track.original_meta.duration,
            "hasEmbeddedCover": track.original_meta.has_embedded_cover.unwrap_or(false) || track.original_meta.cover_url.is_some(),
            "hasLyrics": track.original_meta.lyrics.as_deref().map(|s| !s.trim().is_empty()).unwrap_or(false),
            "lyricsPreview": if orig_lyrics_snippet.is_empty() { Value::Null } else { Value::String(orig_lyrics_snippet) },
        },
        "target": {
            "targetRelativePath": target_display_path,
            "title": effective_meta.title,
            "artist": effective_meta.artist,
            "albumArtist": effective_meta.album_artist,
            "album": effective_meta.album,
            "year": effective_meta.year,
            "trackNumber": effective_meta.track_number,
            "discNumber": effective_meta.disc_number,
            "duplicateTrackNumberInAlbum": duplicate_track_number_in_album,
            "genre": effective_meta.genre,
            "coverUrl": target_cover_url,
            "coverAccessible": cover_accessible,
            "coverMatchesAlbumConsensus": cover_matches_album_consensus,
            "hasLyrics": effective_meta.lyrics.as_deref().map(|s| !s.trim().is_empty()).unwrap_or(false),
            "isSyncedLyrics": effective_meta.lyrics.as_deref().map(|s| SYNCED_LRC_RE.is_match(s)).unwrap_or(false),
            "lyricsPreview": if target_lyrics_snippet.is_empty() { Value::Null } else { Value::String(target_lyrics_snippet) },
        }
    });

    let user_prompt = format!(
        "请核对以下歌曲的整理前后信息：\n{}",
        serde_json::to_string_pretty(&comparison_payload)?
    );
    let raw = call_ai_model(&settings.ai, &system_prompt, &user_prompt, 35000).await?;
    let parsed = extract_json_object(&raw)?;

    let accuracy = parsed
        .get("accuracy")
        .and_then(|v| v.as_f64())
        .map(|n| (n.round() as i32).clamp(0, 100))
        .unwrap_or(0);
    let verdict = parsed
        .get("verdict")
        .and_then(|v| v.as_str())
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .map(ToString::to_string)
        .unwrap_or_else(|| {
            if accuracy >= 90 {
                "高度准确".into()
            } else if accuracy >= 70 {
                "存在疑点".into()
            } else {
                "明显错配".into()
            }
        });
    let summary = parsed
        .get("summary")
        .and_then(|v| v.as_str())
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .map(ToString::to_string)
        .unwrap_or_else(|| "已完成 AI 核对".into());
    let checks = normalize_checks(parsed.get("checks"));
    let issues: Vec<String> = parsed
        .get("issues")
        .and_then(|v| v.as_array())
        .map(|arr| {
            arr.iter()
                .filter_map(|x| x.as_str())
                .map(str::trim)
                .filter(|s| !s.is_empty())
                .map(ToString::to_string)
                .collect()
        })
        .unwrap_or_default();

    let audit_result = AiAuditResult {
        accuracy,
        verdict,
        summary,
        checks,
        issues,
        cover_accessible,
        snapshot_hash,
        model: Some(settings.ai.model.clone()),
        checked_at: Utc::now().to_rfc3339(),
    };

    db.update_track_ai_audit(&track.id, Some(&audit_result))
        .ok_or_else(|| anyhow!("保存 AI 核对结果失败"))
}

pub async fn audit_batch_tracks(
    db: &AppDatabase,
    events: &EventHub,
    track_ids: Vec<String>,
) -> Result<BatchResult> {
    let settings = db.get_settings();
    assert_ai_ready(&settings)?;

    let mut seen = HashSet::new();
    let targets: Vec<TrackRecord> = track_ids
        .into_iter()
        .filter(|id| !id.is_empty() && seen.insert(id.clone()))
        .filter_map(|id| db.get_track_by_id(&id))
        .filter(|t| !events.is_track_busy(&t.id))
        .collect();

    if targets.is_empty() {
        return Ok(BatchResult {
            total: 0,
            succeeded: 0,
            failed: 0,
        });
    }

    let total = targets.len();
    let scope = if total == 1 { "single" } else { "batch" };
    let ids: Vec<String> = targets.iter().map(|t| t.id.clone()).collect();
    let task = db.create_task_history("audit", &format!("AI 核对 {} 首音乐", total));
    let start_msg = format!("开始 AI 核对 {} 首音乐", total);

    events.start_task(
        task.id.clone(),
        "audit",
        scope,
        ids.clone(),
        0,
        total,
        start_msg.clone(),
    );
    events.emit_progress(TaskProgressEvent {
        task_id: task.id.clone(),
        task_type: "audit".into(),
        scope: Some(scope.into()),
        phase: "started".into(),
        current: 0,
        total,
        message: start_msg,
        track_id: None,
        track_ids: Some(ids),
        timestamp: String::new(),
    });

    let mut succeeded = 0usize;
    let mut failed = 0usize;

    for (i, track) in targets.iter().enumerate() {
        match audit_single_track(db, &track.id).await {
            Ok(updated) => {
                succeeded += 1;
                let audit = updated.ai_audit.as_ref();
                let acc_str = audit
                    .map(|a| a.accuracy.to_string())
                    .unwrap_or_else(|| "-".into());
                let msg = format!(
                    "AI 核对 ({}/{}): {} · 准确率 {}%",
                    i + 1,
                    total,
                    track.file_name,
                    acc_str
                );
                db.append_task_log_entry(
                    &task.id,
                    TaskLogEntry {
                        track_id: Some(track.id.clone()),
                        file_name: track.file_name.clone(),
                        status: "succeeded".into(),
                        match_score: audit.map(|a| a.accuracy),
                        message: Some(
                            audit
                                .map(|a| format!("{} ({}%): {}", a.verdict, a.accuracy, a.summary))
                                .unwrap_or_else(|| msg.clone()),
                        ),
                        ..Default::default()
                    },
                );
                events.update_task(&task.id, i + 1, total, msg.clone());
                events.emit_progress(TaskProgressEvent {
                    task_id: task.id.clone(),
                    task_type: "audit".into(),
                    scope: Some(scope.into()),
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
                let err_msg = err.to_string();
                let msg = format!(
                    "AI 核对失败 ({}/{}): {} - {}",
                    i + 1,
                    total,
                    track.file_name,
                    err_msg
                );
                db.append_task_log_entry(
                    &task.id,
                    TaskLogEntry {
                        track_id: Some(track.id.clone()),
                        file_name: track.file_name.clone(),
                        status: "failed".into(),
                        message: Some(err_msg),
                        ..Default::default()
                    },
                );
                events.update_task(&task.id, i + 1, total, msg.clone());
                events.emit_progress(TaskProgressEvent {
                    task_id: task.id.clone(),
                    task_type: "audit".into(),
                    scope: Some(scope.into()),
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

    let summary = format!(
        "AI 核对完成：共 {} 首，成功 {} 首，失败 {} 首",
        total, succeeded, failed
    );
    let final_status = if failed > 0 && succeeded == 0 {
        "failed"
    } else {
        "completed"
    };
    db.finish_task_history(&task.id, final_status, &summary, total, succeeded, failed);
    events.emit_progress(TaskProgressEvent {
        task_id: task.id.clone(),
        task_type: "audit".into(),
        scope: Some(scope.into()),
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
