use anyhow::{bail, Result};
use lofty::file::{AudioFile, TaggedFileExt};
use lofty::tag::Accessor;
use std::collections::HashSet;
use std::path::{Path, PathBuf};
use std::time::UNIX_EPOCH;
use walkdir::WalkDir;

use crate::cue::{parse_single_file_cue, ParsedSingleFileCue};
use crate::db::{AppDatabase, UpsertScannedTrackInput};
use crate::events::EventHub;
use crate::models::{CueTrackInfo, ScanResult, TaskProgressEvent, TrackMetadata};
use crate::path_meta::{
    is_disc_subdir, is_placeholder_album, is_placeholder_artist, is_placeholder_title,
    parse_metadata_from_path, posix_dirname,
};

pub const AUDIO_EXTENSIONS: &[&str] = &[
    ".flac", ".mp3", ".m4a", ".aac", ".ogg", ".opus", ".wav", ".aiff", ".alac", ".wma", ".ape",
    ".wv", ".dsf", ".dff",
];

const IGNORED_DIRS: &[&str] = &[".git", "node_modules", "@eaDir", "#recycle", ".Trash"];

pub fn is_audio_ext(ext: &str) -> bool {
    let lower = ext.to_lowercase();
    AUDIO_EXTENSIONS.iter().any(|e| *e == lower)
}

fn walk_media_files(root_dir: &Path) -> (Vec<PathBuf>, Vec<PathBuf>) {
    let mut audio_files = Vec::new();
    let mut cue_files = Vec::new();

    for entry in WalkDir::new(root_dir)
        .follow_links(false)
        .into_iter()
        .filter_entry(|e| {
            if e.depth() == 0 {
                return true;
            }
            let name = e.file_name().to_string_lossy();
            if name.starts_with('.') || IGNORED_DIRS.iter().any(|d| *d == name.as_ref()) {
                return false;
            }
            true
        })
        .flatten()
    {
        if !entry.file_type().is_file() {
            continue;
        }
        let path = entry.path();
        if let Some(ext) = path.extension().and_then(|s| s.to_str()) {
            let dotted = format!(".{}", ext.to_lowercase());
            if dotted == ".cue" {
                cue_files.push(path.to_path_buf());
            } else if is_audio_ext(&dotted) {
                audio_files.push(path.to_path_buf());
            }
        }
    }

    (audio_files, cue_files)
}

fn build_album_group_key(relative_path: &str, meta: &TrackMetadata) -> String {
    let normalized_dir = posix_dirname(relative_path);
    let dir_segments: Vec<&str> = if !normalized_dir.is_empty() && normalized_dir != "." {
        normalized_dir.split('/').filter(|s| !s.is_empty()).collect()
    } else {
        Vec::new()
    };
    let effective_dir = if dir_segments.len() >= 2
        && is_disc_subdir(dir_segments[dir_segments.len() - 1])
    {
        dir_segments[..dir_segments.len() - 1].join("/").to_lowercase()
    } else {
        normalized_dir.to_lowercase()
    };

    let album = meta.album.as_deref().unwrap_or("").trim().to_lowercase();
    let album_artist = meta
        .album_artist
        .as_deref()
        .or(meta.artist.as_deref())
        .unwrap_or("")
        .trim()
        .to_lowercase();

    if !album.is_empty() && !is_disc_subdir(&album) && !album_artist.is_empty() {
        return format!("{}::{}", album_artist, album);
    }
    if !effective_dir.is_empty() && effective_dir != "." {
        return format!("dir::{}", effective_dir);
    }
    format!("single::{}", relative_path.to_lowercase())
}

fn file_mtime_ms(meta: &std::fs::Metadata) -> f64 {
    meta.modified()
        .ok()
        .and_then(|t| t.duration_since(UNIX_EPOCH).ok())
        .map(|d| d.as_secs_f64() * 1000.0)
        .unwrap_or(0.0)
}

fn read_audio_header_meta(file_path: &Path, ext: &str) -> TrackMetadata {
    let format_str = ext.trim_start_matches('.').to_uppercase();
    let Ok(tagged_file) = lofty::read_from_path(file_path) else {
        return TrackMetadata {
            format: Some(format_str),
            ..Default::default()
        };
    };

    let props = tagged_file.properties();
    let duration = {
        let secs = props.duration().as_secs_f64();
        if secs > 0.0 {
            Some(secs.round() as u32)
        } else {
            None
        }
    };
    let bitrate = props.audio_bitrate();
    let sample_rate = props.sample_rate();

    let tag = tagged_file
        .primary_tag()
        .or_else(|| tagged_file.first_tag());

    let mut meta = TrackMetadata {
        duration,
        bitrate,
        sample_rate,
        format: Some(format_str),
        ..Default::default()
    };

    if let Some(t) = tag {
        let title_raw = t.title().map(|s| s.trim().to_string());
        if !is_placeholder_title(title_raw.as_deref()) {
            meta.title = title_raw;
        }
        let artist_raw = t.artist().map(|s| s.trim().to_string());
        if !is_placeholder_artist(artist_raw.as_deref()) {
            meta.artist = artist_raw;
        }
        let album_artist_raw = t
            .get_string(&lofty::tag::ItemKey::AlbumArtist)
            .map(|s| s.trim().to_string());
        if !is_placeholder_artist(album_artist_raw.as_deref()) {
            meta.album_artist = album_artist_raw;
        }
        let album_raw = t.album().map(|s| s.trim().to_string());
        if !is_placeholder_album(album_raw.as_deref()) {
            meta.album = album_raw;
        }
        meta.year = t.year().map(|y| y as i32);
        meta.track_number = t.track();
        meta.total_tracks = t.track_total();
        meta.disc_number = t.disk();
        meta.total_discs = t.disk_total();
        meta.genre = t.genre().map(|s| s.trim().to_string()).filter(|s| !s.is_empty());
        meta.has_embedded_cover = Some(!t.pictures().is_empty());
        if let Some(lyrics) = t.get_string(&lofty::tag::ItemKey::Lyrics) {
            let trimmed = lyrics.trim();
            if !trimmed.is_empty() {
                meta.lyrics = Some(trimmed.to_string());
            }
        }
    }

    meta
}

pub async fn run_incremental_scan(db: &AppDatabase, events: &EventHub) -> Result<ScanResult> {
    let settings = db.get_settings();
    if settings.source_dir.trim().is_empty() {
        bail!("请先在设置页面配置源目录（Source Directory）");
    }

    let source_dir = PathBuf::from(&settings.source_dir);
    let stat = tokio::fs::metadata(&source_dir).await.ok();
    if !stat.map(|m| m.is_dir()).unwrap_or(false) {
        bail!("源目录不存在或不可访问: {}", settings.source_dir);
    }

    if events.has_batch_task(Some("scan")) {
        bail!("扫描任务正在进行中，请稍候");
    }

    let task = db.create_task_history("scan", &format!("扫描目录 {}", settings.source_dir));
    let start_msg = format!("正在扫描目录: {}", settings.source_dir);
    events.start_task(
        task.id.clone(),
        "scan",
        "batch",
        Vec::new(),
        0,
        0,
        start_msg.clone(),
    );
    events.emit_progress(TaskProgressEvent {
        task_id: task.id.clone(),
        task_type: "scan".into(),
        scope: Some("batch".into()),
        phase: "started".into(),
        current: 0,
        total: 0,
        message: start_msg,
        track_id: None,
        track_ids: None,
        timestamp: String::new(),
    });

    let res = run_scan_inner(db, events, &task.id, &source_dir).await;
    match res {
        Ok(scan_res) => {
            events.finish_task(&task.id);
            Ok(scan_res)
        }
        Err(err) => {
            let msg = format!("扫描失败: {}", err);
            db.finish_task_history(&task.id, "failed", &msg, 0, 0, 1);
            events.emit_progress(TaskProgressEvent {
                task_id: task.id.clone(),
                task_type: "scan".into(),
                scope: Some("batch".into()),
                phase: "failed".into(),
                current: 0,
                total: 0,
                message: msg,
                track_id: None,
                track_ids: None,
                timestamp: String::new(),
            });
            events.finish_task(&task.id);
            Err(err)
        }
    }
}

async fn run_scan_inner(
    db: &AppDatabase,
    events: &EventHub,
    task_id: &str,
    source_dir: &Path,
) -> Result<ScanResult> {
    let dir_clone = source_dir.to_path_buf();
    let (audio_files, cue_files) =
        tokio::task::spawn_blocking(move || walk_media_files(&dir_clone)).await?;

    let mut single_file_cues: Vec<ParsedSingleFileCue> = Vec::new();
    let mut cue_handled_audio_paths: HashSet<PathBuf> = HashSet::new();

    for cue_path in &cue_files {
        if let Some(parsed) = parse_single_file_cue(cue_path).await {
            let canon = std::fs::canonicalize(&parsed.audio_path)
                .unwrap_or_else(|_| PathBuf::from(&parsed.audio_path));
            cue_handled_audio_paths.insert(canon);
            single_file_cues.push(parsed);
        }
    }

    let standalone_files: Vec<PathBuf> = audio_files
        .into_iter()
        .filter(|f| {
            let canon = std::fs::canonicalize(f).unwrap_or_else(|_| f.clone());
            !cue_handled_audio_paths.contains(&canon)
        })
        .collect();

    let cue_track_count: usize = single_file_cues.iter().map(|c| c.tracks.len()).sum();
    let total_items = standalone_files.len() + cue_track_count;

    let mut existing_set: HashSet<String> = HashSet::new();
    let mut added_or_updated = 0usize;
    let mut skipped_unchanged = 0usize;
    let mut processed_count = 0usize;

    // 1. CUE-expanded virtual tracks
    for cue in &single_file_cues {
        let Ok(audio_stat) = tokio::fs::metadata(&cue.audio_path).await else {
            continue;
        };
        let Ok(cue_stat) = tokio::fs::metadata(&cue.cue_path).await else {
            continue;
        };
        let combined_mtime = file_mtime_ms(&audio_stat).max(file_mtime_ms(&cue_stat));
        let audio_pb = PathBuf::from(&cue.audio_path);
        let ext = audio_pb
            .extension()
            .and_then(|s| s.to_str())
            .map(|s| format!(".{}", s.to_lowercase()))
            .unwrap_or_else(|| ".wav".to_string());
        let rel_audio = audio_pb
            .strip_prefix(source_dir)
            .unwrap_or(&audio_pb)
            .to_string_lossy()
            .replace('\\', "/");
        let rel_dir = posix_dirname(&rel_audio);

        let mut audio_format_meta: Option<TrackMetadata> = None;

        for ct in &cue.tracks {
            let track_tag = format!("{:02}", ct.track_number);
            let virtual_source_path = format!("{}#track={}", cue.audio_path, track_tag);
            existing_set.insert(virtual_source_path.clone());

            if let Some(existing) = db.get_track_by_source_path(&virtual_source_path) {
                if existing.file_size == audio_stat.len() as i64
                    && (existing.mtime_ms - combined_mtime).abs() < 1.0
                    && existing
                        .original_meta
                        .cue
                        .as_ref()
                        .map(|c| c.cue_path.as_str())
                        == Some(cue.cue_path.as_str())
                {
                    skipped_unchanged += 1;
                    processed_count += 1;
                    continue;
                }
            }

            if audio_format_meta.is_none() {
                let p_clone = audio_pb.clone();
                let ext_clone = ext.clone();
                let parsed = tokio::task::spawn_blocking(move || {
                    read_audio_header_meta(&p_clone, &ext_clone)
                })
                .await
                .unwrap_or_default();
                audio_format_meta = Some(parsed);
            }
            let fmt_meta = audio_format_meta.as_ref().unwrap();

            let duration_sec = match ct.end_sec {
                Some(end) => Some((end - ct.start_sec).round().max(1.0) as u32),
                None => fmt_meta
                    .duration
                    .map(|d| (d as f64 - ct.start_sec).round().max(1.0) as u32),
            };

            let track_title = ct
                .title
                .clone()
                .unwrap_or_else(|| format!("Track {}", track_tag));
            let display_file_name = format!("{} - {}{}", track_tag, track_title, ext);
            let relative_path = if !rel_dir.is_empty() && rel_dir != "." {
                format!("{}/{}", rel_dir, display_file_name)
            } else {
                display_file_name.clone()
            };

            let merged_meta = TrackMetadata {
                title: Some(track_title),
                artist: ct.artist.clone().or_else(|| cue.album_artist.clone()),
                album_artist: cue.album_artist.clone().or_else(|| ct.artist.clone()),
                album: cue.album_title.clone(),
                year: cue.year,
                genre: cue.genre.clone(),
                track_number: Some(ct.track_number),
                total_tracks: Some(cue.tracks.len() as u32),
                disc_number: Some(1),
                duration: duration_sec,
                bitrate: fmt_meta.bitrate,
                sample_rate: fmt_meta.sample_rate,
                format: fmt_meta.format.clone(),
                cue: Some(CueTrackInfo {
                    cue_path: cue.cue_path.clone(),
                    audio_path: cue.audio_path.clone(),
                    track_number: ct.track_number,
                    start_sec: ct.start_sec,
                    end_sec: ct.end_sec,
                }),
                ..Default::default()
            };

            let album_group_key = build_album_group_key(&relative_path, &merged_meta);
            db.upsert_scanned_track(UpsertScannedTrackInput {
                source_path: virtual_source_path,
                relative_path,
                file_name: display_file_name.clone(),
                ext: ext.clone(),
                file_size: audio_stat.len() as i64,
                mtime_ms: combined_mtime,
                status: "pending_scrape".into(),
                original_meta: merged_meta,
                album_group_key,
            });

            added_or_updated += 1;
            processed_count += 1;

            if processed_count % 5 == 0 || processed_count == total_items {
                let msg = format!("已扫描 {}/{} 首 ({})", processed_count, total_items, display_file_name);
                events.update_task(task_id, processed_count, total_items, msg.clone());
                events.emit_progress(TaskProgressEvent {
                    task_id: task_id.to_string(),
                    task_type: "scan".into(),
                    scope: Some("batch".into()),
                    phase: "progress".into(),
                    current: processed_count,
                    total: total_items,
                    message: msg,
                    track_id: None,
                    track_ids: None,
                    timestamp: String::new(),
                });
            }
        }
    }

    // 2. Standalone audio files
    for file_path in &standalone_files {
        let source_path_str = file_path.to_string_lossy().into_owned();
        existing_set.insert(source_path_str.clone());

        let Ok(file_stat) = tokio::fs::metadata(file_path).await else {
            continue;
        };
        let mtime = file_mtime_ms(&file_stat);
        let size = file_stat.len() as i64;

        if let Some(existing) = db.get_track_by_source_path(&source_path_str) {
            if existing.file_size == size && (existing.mtime_ms - mtime).abs() < 1.0 {
                skipped_unchanged += 1;
                processed_count += 1;
                continue;
            }
        }

        let ext = file_path
            .extension()
            .and_then(|s| s.to_str())
            .map(|s| format!(".{}", s.to_lowercase()))
            .unwrap_or_default();
        let relative_path = file_path
            .strip_prefix(source_dir)
            .unwrap_or(file_path)
            .to_string_lossy()
            .replace('\\', "/");
        let file_name = file_path
            .file_name()
            .map(|s| s.to_string_lossy().into_owned())
            .unwrap_or_default();

        let p_clone = file_path.clone();
        let ext_clone = ext.clone();
        let embedded_meta = tokio::task::spawn_blocking(move || {
            read_audio_header_meta(&p_clone, &ext_clone)
        })
        .await
        .unwrap_or_default();

        let heuristic = parse_metadata_from_path(file_path, source_dir);
        let merged_meta = heuristic.merged_with(&embedded_meta);
        let album_group_key = build_album_group_key(&relative_path, &merged_meta);

        db.upsert_scanned_track(UpsertScannedTrackInput {
            source_path: source_path_str,
            relative_path,
            file_name: file_name.clone(),
            ext,
            file_size: size,
            mtime_ms: mtime,
            status: "pending_scrape".into(),
            original_meta: merged_meta,
            album_group_key,
        });

        added_or_updated += 1;
        processed_count += 1;

        if processed_count % 5 == 0 || processed_count == total_items {
            let msg = format!("已扫描 {}/{} 首 ({})", processed_count, total_items, file_name);
            events.update_task(task_id, processed_count, total_items, msg.clone());
            events.emit_progress(TaskProgressEvent {
                task_id: task_id.to_string(),
                task_type: "scan".into(),
                scope: Some("batch".into()),
                phase: "progress".into(),
                current: processed_count,
                total: total_items,
                message: msg,
                track_id: None,
                track_ids: None,
                timestamp: String::new(),
            });
        }
    }

    let removed_missing = db.delete_missing_source_paths(&existing_set);
    let cue_note = if cue_track_count > 0 {
        format!("（含 CUE 整轨分轨 {} 首）", cue_track_count)
    } else {
        String::new()
    };
    let summary = format!(
        "扫描完成：共发现 {} 首{}，新增/更新 {} 首，跳过未变更 {} 首，移除缺失 {} 首",
        total_items, cue_note, added_or_updated, skipped_unchanged, removed_missing
    );

    db.finish_task_history(
        task_id,
        "completed",
        &summary,
        total_items,
        added_or_updated + skipped_unchanged,
        0,
    );
    events.emit_progress(TaskProgressEvent {
        task_id: task_id.to_string(),
        task_type: "scan".into(),
        scope: Some("batch".into()),
        phase: "completed".into(),
        current: total_items,
        total: total_items,
        message: summary,
        track_id: None,
        track_ids: None,
        timestamp: String::new(),
    });

    Ok(ScanResult {
        total_found: total_items,
        added_or_updated,
        skipped_unchanged,
        removed_missing,
    })
}
