use anyhow::{anyhow, bail, Result};
use chrono::Utc;
use once_cell::sync::Lazy;
use regex::Regex;
use std::path::{Path, PathBuf};
use tokio::process::Command;

use crate::db::{AppDatabase, TrackListFilters};
use crate::events::EventHub;
use crate::models::{
    BatchResult, CueTrackInfo, TaskLogEntry, TaskProgressEvent, TrackMetadata, TrackRecord,
};
use crate::tagger::{
    download_cover_buffer, write_embedded_tags, write_sidecar_files, SidecarOptions,
};
use crate::template::render_path_template;

static AUDIO_EXT_RE: Lazy<Regex> = Lazy::new(|| {
    Regex::new(r"(?i)\.(flac|mp3|m4a|aac|wav|ogg|opus|aiff|alac|ape|wv|dsf|dff|wma)$").unwrap()
});

async fn remove_file_if_exists(p: &Path) -> Result<bool> {
    match tokio::fs::remove_file(p).await {
        Ok(()) => Ok(true),
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => Ok(false),
        Err(e) => Err(e.into()),
    }
}

fn normalize_path(p: &Path) -> PathBuf {
    let mut out = PathBuf::new();
    for comp in p.components() {
        match comp {
            std::path::Component::CurDir => {}
            std::path::Component::ParentDir => {
                out.pop();
            }
            c => out.push(c.as_os_str()),
        }
    }
    out
}

fn resolve_abs(p: &Path) -> PathBuf {
    if p.is_absolute() {
        normalize_path(p)
    } else {
        let cwd = std::env::current_dir().unwrap_or_else(|_| PathBuf::from("."));
        normalize_path(&cwd.join(p))
    }
}

async fn cleanup_previous_organized_artifacts(
    old_target_path: &Path,
    resolved_target_root: &Path,
    remove_audio_file: bool,
) -> Vec<String> {
    let resolved_old = resolve_abs(old_target_path);
    if !resolved_old.starts_with(resolved_target_root) || resolved_old == resolved_target_root {
        return Vec::new();
    }

    let mut removed = Vec::new();

    if remove_audio_file {
        if let Ok(true) = remove_file_if_exists(&resolved_old).await {
            if let Some(name) = resolved_old.file_name() {
                removed.push(name.to_string_lossy().into_owned());
            }
        }
    }

    let Some(old_dir) = resolved_old.parent().map(Path::to_path_buf) else {
        return removed;
    };
    let old_base = resolved_old
        .file_stem()
        .map(|s| s.to_string_lossy().into_owned())
        .unwrap_or_default();

    for sidecar_name in [format!("{}.nfo", old_base), format!("{}.lrc", old_base)] {
        if let Ok(true) = remove_file_if_exists(&old_dir.join(&sidecar_name)).await {
            removed.push(sidecar_name);
        }
    }

    let mut current_dir = old_dir;
    while current_dir.starts_with(resolved_target_root) && current_dir != resolved_target_root {
        let Ok(mut rd) = tokio::fs::read_dir(&current_dir).await else {
            break;
        };
        let mut entries = Vec::new();
        while let Ok(Some(entry)) = rd.next_entry().await {
            entries.push(entry.file_name().to_string_lossy().into_owned());
        }
        let has_audio = entries.iter().any(|name| AUDIO_EXT_RE.is_match(name));
        if !has_audio
            && entries.iter().all(|name| {
                matches!(
                    name.as_str(),
                    "cover.jpg" | "album.nfo" | "artist.nfo" | ".DS_Store"
                )
            })
        {
            for leftover in &entries {
                let _ = remove_file_if_exists(&current_dir.join(leftover)).await;
            }
        }
        let is_empty = match tokio::fs::read_dir(&current_dir).await {
            Ok(mut rd2) => rd2.next_entry().await.ok().flatten().is_none(),
            Err(_) => false,
        };
        if is_empty {
            if tokio::fs::remove_dir(&current_dir).await.is_ok() {
                if let Some(parent) = current_dir.parent() {
                    current_dir = parent.to_path_buf();
                    continue;
                }
            }
        }
        break;
    }

    removed
}

fn resolve_non_conflicting_path(
    desired_path: &Path,
    previous_target_path: Option<&Path>,
) -> PathBuf {
    if previous_target_path == Some(desired_path) {
        return desired_path.to_path_buf();
    }
    if !desired_path.exists() {
        return desired_path.to_path_buf();
    }

    let dir = desired_path.parent().unwrap_or_else(|| Path::new("."));
    let ext = desired_path
        .extension()
        .and_then(|s| s.to_str())
        .map(|s| format!(".{}", s))
        .unwrap_or_default();
    let base = desired_path
        .file_stem()
        .map(|s| s.to_string_lossy().into_owned())
        .unwrap_or_else(|| "track".to_string());

    for i in 2..=99 {
        let candidate = dir.join(format!("{} ({}){}", base, i, ext));
        if !candidate.exists() {
            return candidate;
        }
    }

    let ts = Utc::now().timestamp_millis();
    dir.join(format!("{} ({}){}", base, ts, ext))
}

fn format_cue_sec(sec: f64) -> String {
    let m = (sec / 60.0).floor() as u64;
    let s = (sec % 60.0).floor() as u64;
    format!("{:02}:{:02}", m, s)
}

async fn extract_cue_track_lossless(cue: &CueTrackInfo, target_path: &Path) -> Result<()> {
    let mut args: Vec<String> = vec![
        "-hide_banner".into(),
        "-loglevel".into(),
        "error".into(),
        "-y".into(),
        "-i".into(),
        cue.audio_path.clone(),
        "-ss".into(),
        format!("{:.4}", cue.start_sec),
    ];

    if let Some(end_sec) = cue.end_sec {
        if end_sec > cue.start_sec {
            args.push("-to".into());
            args.push(format!("{:.4}", end_sec));
        }
    }

    let ext = target_path
        .extension()
        .and_then(|s| s.to_str())
        .map(|s| format!(".{}", s.to_lowercase()))
        .unwrap_or_default();

    args.push("-vn".into());
    if ext == ".flac" {
        args.push("-c:a".into());
        args.push("flac".into());
    } else {
        args.push("-c:a".into());
        args.push("copy".into());
    }
    args.push(target_path.to_string_lossy().into_owned());

    let output = Command::new("ffmpeg").args(&args).output().await;
    match output {
        Ok(out) if out.status.success() => Ok(()),
        Ok(out) => {
            let stderr = String::from_utf8_lossy(&out.stderr);
            bail!("CUE 整轨切割失败: {}", stderr.trim())
        }
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => {
            bail!("整轨 CUE 分轨需要系统安装 ffmpeg，请先安装 ffmpeg 后重试")
        }
        Err(e) => bail!("CUE 整轨切割失败: {}", e),
    }
}

async fn copy_file_smart(src: &Path, dest: &Path, use_reflink: bool) -> Result<()> {
    if use_reflink {
        let s = src.to_path_buf();
        let d = dest.to_path_buf();
        let res = tokio::task::spawn_blocking(move || reflink_copy::reflink(&s, &d)).await;
        if let Ok(Ok(())) = res {
            return Ok(());
        }
    }
    tokio::fs::copy(src, dest).await?;
    Ok(())
}

async fn move_file_smart(src: &Path, dest: &Path) -> Result<()> {
    match tokio::fs::rename(src, dest).await {
        Ok(()) => Ok(()),
        Err(e) => {
            // Cross-device fallback (EXDEV = 18 on Unix)
            if e.raw_os_error() == Some(18) || e.kind() == std::io::ErrorKind::CrossesDevices {
                tokio::fs::copy(src, dest).await?;
                tokio::fs::remove_file(src).await?;
                Ok(())
            } else {
                Err(e.into())
            }
        }
    }
}

pub async fn organize_single_track(
    db: &AppDatabase,
    events: &EventHub,
    track_id: &str,
    part_of_batch: bool,
    parent_task_id: Option<&str>,
) -> Result<TrackRecord> {
    let track = db
        .get_track_by_id(track_id)
        .ok_or_else(|| anyhow!("未找到音轨: {}", track_id))?;

    if !part_of_batch && events.is_track_busy(track_id) {
        bail!("该曲目正在刮削或整理中，请勿重复提交");
    }

    if track.status == "pending_scrape"
        || (track.scraped_meta.is_none() && track.matched_source.is_none())
    {
        bail!("该曲目尚未刮削，只有刮削完成后才能进行整理");
    }

    let settings = db.get_settings();
    if settings.target_dir.trim().is_empty() {
        bail!("请先在设置页面配置整理目录（Target Directory）");
    }
    let mode = settings.organize_mode.clone();

    let single_task = if !part_of_batch {
        let t = db.create_task_history("organize", &format!("单曲整理: {}", track.file_name));
        let start_msg = format!("正在整理: {}", track.file_name);
        events.start_task(
            t.id.clone(),
            "organize",
            "single",
            vec![track.id.clone()],
            0,
            1,
            start_msg.clone(),
        );
        events.emit_progress(TaskProgressEvent {
            task_id: t.id.clone(),
            task_type: "organize".into(),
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
        .or(parent_task_id);

    let outcome: Result<TrackRecord> = async {
        let resolved_target_root = resolve_abs(Path::new(&settings.target_dir));
        let previous_target_path = track
            .target_path
            .as_deref()
            .map(|p| resolve_abs(Path::new(p)));
        let cue_info = track.original_meta.cue.clone();

        let mut effective_source_path = if let Some(ref c) = cue_info {
            PathBuf::from(&c.audio_path)
        } else {
            PathBuf::from(&track.source_path)
        };

        if !effective_source_path.exists() {
            if cue_info.is_none() {
                if let Some(ref prev) = previous_target_path {
                    if prev.exists() {
                        effective_source_path = prev.clone();
                    } else {
                        bail!("源文件不存在: {}", effective_source_path.display());
                    }
                } else {
                    bail!("源文件不存在: {}", effective_source_path.display());
                }
            } else {
                bail!("源文件不存在: {}", effective_source_path.display());
            }
        }

        let mut effective_meta = match &track.scraped_meta {
            Some(scr) => track.original_meta.merged_with(scr),
            None => track.original_meta.clone(),
        };

        if effective_meta.total_discs.unwrap_or(0) <= 1 && !track.album_group_key.is_empty() {
            let group_max_disc = db.get_max_disc_for_album_group(&track.album_group_key);
            if group_max_disc > 1 {
                effective_meta.total_discs = Some(group_max_disc);
            }
        }

        let rendered = render_path_template(&settings.path_template, &effective_meta, &track.ext);
        let mut desired_target_path = resolved_target_root.clone();
        for seg in &rendered.folder_segments {
            desired_target_path.push(seg);
        }
        desired_target_path.push(&rendered.file_name);
        let desired_target_path = normalize_path(&desired_target_path);

        if !desired_target_path.starts_with(&resolved_target_root)
            || desired_target_path == resolved_target_root
        {
            bail!("目标路径越界，请检查命名模板配置");
        }

        if let Some(parent) = desired_target_path.parent() {
            tokio::fs::create_dir_all(parent).await?;
        }
        let target_path =
            resolve_non_conflicting_path(&desired_target_path, previous_target_path.as_deref());
        let path_changed = previous_target_path
            .as_deref()
            .map(|p| p != target_path.as_path())
            .unwrap_or(false);

        let abs_src = resolve_abs(&effective_source_path);
        if let Some(ref cue) = cue_info {
            extract_cue_track_lossless(cue, &target_path).await?;
        } else if mode == "copy" {
            if abs_src != target_path {
                copy_file_smart(&effective_source_path, &target_path, settings.copy_use_reflink)
                    .await?;
            }
        } else if mode == "move" {
            if abs_src != target_path {
                move_file_smart(&effective_source_path, &target_path).await?;
            }
        } else if mode == "hardlink" {
            if abs_src != target_path {
                if target_path.exists() {
                    tokio::fs::remove_file(&target_path).await?;
                }
                if let Err(e) = tokio::fs::hard_link(&effective_source_path, &target_path).await {
                    let raw = e.raw_os_error();
                    if raw == Some(18) || e.kind() == std::io::ErrorKind::CrossesDevices {
                        bail!("硬链接失败（跨文件系统/分区不支持硬链接），请确保源目录与整理目录在同一磁盘分区，或改用「复制」模式");
                    }
                    if e.kind() == std::io::ErrorKind::Unsupported
                        || matches!(raw, Some(45) | Some(95) | Some(38))
                    {
                        bail!("硬链接失败（SMB/网络挂载盘或当前文件系统不支持硬链接），请到系统设置改用「复制」或「移动」模式，或在 NAS 本机路径部署运行");
                    }
                    return Err(e.into());
                }
            }
        }

        let fields = &settings.scrape_fields;
        let filtered_meta = TrackMetadata {
            title: if fields.title { effective_meta.title.clone() } else { None },
            artist: if fields.artist { effective_meta.artist.clone() } else { None },
            album_artist: if fields.album_artist {
                effective_meta.album_artist.clone()
            } else {
                None
            },
            album: if fields.album { effective_meta.album.clone() } else { None },
            year: if fields.year { effective_meta.year } else { None },
            track_number: if fields.track_number {
                effective_meta.track_number
            } else {
                None
            },
            total_tracks: if fields.track_number {
                effective_meta.total_tracks
            } else {
                None
            },
            disc_number: if fields.disc_number {
                effective_meta.disc_number
            } else {
                None
            },
            genre: if fields.genre { effective_meta.genre.clone() } else { None },
            lyrics: if fields.lyrics { effective_meta.lyrics.clone() } else { None },
            ..Default::default()
        };

        let write_mode = if mode == "hardlink" {
            "sidecar"
        } else if settings.metadata_write_mode.is_empty() {
            "embedded"
        } else {
            settings.metadata_write_mode.as_str()
        };

        let preferred_sidecar_cover_url = if write_mode == "sidecar"
            && !track.album_group_key.is_empty()
        {
            db.get_majority_cover_url_for_album_group(&track.album_group_key)
                .or_else(|| effective_meta.cover_url.clone())
        } else {
            effective_meta.cover_url.clone()
        };

        let mut cover_buffer = if fields.cover {
            download_cover_buffer(preferred_sidecar_cover_url.as_deref()).await
        } else {
            None
        };
        if fields.cover
            && cover_buffer.is_none()
            && preferred_sidecar_cover_url != effective_meta.cover_url
        {
            cover_buffer = download_cover_buffer(effective_meta.cover_url.as_deref()).await;
        }

        let mut written_files: Vec<String> = vec![target_path
            .file_name()
            .map(|s| s.to_string_lossy().into_owned())
            .unwrap_or_default()];

        let base_no_ext = target_path
            .file_stem()
            .map(|s| s.to_string_lossy().into_owned())
            .unwrap_or_default();

        if write_mode == "embedded" {
            let use_external_lrc = settings.write_lyrics_sidecar;
            let mut embedded_meta = filtered_meta.clone();
            if use_external_lrc {
                embedded_meta.lyrics = None;
            }
            let embed_res = write_embedded_tags(
                &target_path,
                &embedded_meta,
                if fields.cover {
                    cover_buffer.as_deref()
                } else {
                    None
                },
            )
            .await;

            if embed_res.embedded {
                let mut parts = vec!["内嵌标签"];
                if fields.cover && cover_buffer.is_some() {
                    parts.push("内嵌封面");
                }
                if !use_external_lrc
                    && fields.lyrics
                    && filtered_meta
                        .lyrics
                        .as_deref()
                        .map(|s| !s.trim().is_empty())
                        .unwrap_or(false)
                {
                    parts.push("内嵌歌词");
                }
                written_files.push(parts.join(" + "));
            } else if let Some(note) = embed_res.note {
                written_files.push(note);
            }

            if use_external_lrc
                && fields.lyrics
                && filtered_meta
                    .lyrics
                    .as_deref()
                    .map(|s| !s.trim().is_empty())
                    .unwrap_or(false)
            {
                write_sidecar_files(
                    &target_path,
                    &filtered_meta,
                    None,
                    SidecarOptions {
                        write_lyrics: true,
                        write_cover: false,
                        write_nfo: false,
                        target_root: Some(&resolved_target_root),
                    },
                )
                .await?;
                written_files.push(format!("{}.lrc", base_no_ext));
            }
        } else {
            let has_any_nfo = fields.title
                || fields.artist
                || fields.album_artist
                || fields.album
                || fields.year
                || fields.track_number
                || fields.disc_number
                || fields.genre;
            write_sidecar_files(
                &target_path,
                &filtered_meta,
                cover_buffer.as_deref(),
                SidecarOptions {
                    write_lyrics: fields.lyrics,
                    write_cover: fields.cover,
                    write_nfo: has_any_nfo,
                    target_root: Some(&resolved_target_root),
                },
            )
            .await?;
            if has_any_nfo {
                written_files.push(format!("{}.nfo", base_no_ext));
            }
            if fields.lyrics
                && filtered_meta
                    .lyrics
                    .as_deref()
                    .map(|s| !s.trim().is_empty())
                    .unwrap_or(false)
            {
                written_files.push(format!("{}.lrc", base_no_ext));
            }
            if fields.cover && cover_buffer.is_some() {
                written_files.push("cover.jpg".to_string());
            }
        }

        let mut cleaned_files = Vec::new();
        if path_changed {
            if let Some(ref prev) = previous_target_path {
                let audio_already_moved = mode == "move" && abs_src == *prev;
                cleaned_files = cleanup_previous_organized_artifacts(
                    prev,
                    &resolved_target_root,
                    !audio_already_moved,
                )
                .await;
            }
        }

        let target_path_str = target_path.to_string_lossy().into_owned();
        let now = Utc::now().to_rfc3339();
        let updated = db
            .update_track_organize_result(
                &track.id,
                "organized",
                Some(&target_path_str),
                Some(&mode),
                Some(&now),
                None,
            )
            .ok_or_else(|| anyhow!("更新曲目状态失败"))?;

        if let Some(tid) = log_task_id {
            let mut notes = Vec::new();
            if let Some(ref c) = cue_info {
                let end_str = c
                    .end_sec
                    .map(format_cue_sec)
                    .unwrap_or_else(|| "结尾".to_string());
                notes.push(format!(
                    "CUE 无损分轨 ({} → {})",
                    format_cue_sec(c.start_sec),
                    end_str
                ));
            }
            if !cleaned_files.is_empty() {
                notes.push(format!("已自动清理旧整理文件: {}", cleaned_files.join(", ")));
            }
            db.append_task_log_entry(
                tid,
                TaskLogEntry {
                    track_id: Some(track.id.clone()),
                    file_name: track.file_name.clone(),
                    status: "succeeded".into(),
                    target_path: Some(target_path_str),
                    organize_mode: Some(mode.clone()),
                    metadata_write_mode: Some(write_mode.to_string()),
                    written_files: Some(written_files),
                    message: if notes.is_empty() {
                        None
                    } else {
                        Some(notes.join(" · "))
                    },
                    ..Default::default()
                },
            );
        }

        Ok(updated)
    }
    .await;

    match outcome {
        Ok(updated) => {
            if let Some(ref st) = single_task {
                let done_msg = format!("单曲整理完成: {}", track.file_name);
                db.finish_task_history(&st.id, "completed", &done_msg, 1, 1, 0);
                events.emit_progress(TaskProgressEvent {
                    task_id: st.id.clone(),
                    task_type: "organize".into(),
                    scope: Some("single".into()),
                    phase: "completed".into(),
                    current: 1,
                    total: 1,
                    message: done_msg,
                    track_id: Some(track.id.clone()),
                    track_ids: None,
                    timestamp: String::new(),
                });
                events.finish_task(&st.id);
            }
            Ok(updated)
        }
        Err(err) => {
            let msg = err.to_string();
            db.update_track_organize_result(
                &track.id,
                "error",
                track.target_path.as_deref(),
                track.organize_mode.as_deref(),
                track.organized_at.as_deref(),
                Some(&msg),
            );
            if let Some(tid) = log_task_id {
                db.append_task_log_entry(
                    tid,
                    TaskLogEntry {
                        track_id: Some(track.id.clone()),
                        file_name: track.file_name.clone(),
                        status: "failed".into(),
                        organize_mode: Some(mode),
                        message: Some(msg.clone()),
                        ..Default::default()
                    },
                );
            }
            if let Some(ref st) = single_task {
                db.finish_task_history(
                    &st.id,
                    "failed",
                    &format!("单曲整理失败: {} - {}", track.file_name, msg),
                    1,
                    0,
                    1,
                );
                events.emit_progress(TaskProgressEvent {
                    task_id: st.id.clone(),
                    task_type: "organize".into(),
                    scope: Some("single".into()),
                    phase: "failed".into(),
                    current: 1,
                    total: 1,
                    message: format!("整理失败: {}", msg),
                    track_id: Some(track.id.clone()),
                    track_ids: None,
                    timestamp: String::new(),
                });
                events.finish_task(&st.id);
            }
            Err(err)
        }
    }
}

pub async fn organize_batch_tracks(
    db: &AppDatabase,
    events: &EventHub,
    track_ids: Option<Vec<String>>,
) -> Result<BatchResult> {
    let raw_targets: Vec<TrackRecord> = match track_ids {
        Some(ids) if !ids.is_empty() => ids
            .iter()
            .filter_map(|id| db.get_track_by_id(id))
            .filter(|t| {
                t.status != "pending_scrape"
                    && (t.scraped_meta.is_some() || t.matched_source.is_some())
            })
            .collect(),
        _ => db.list_tracks(&TrackListFilters {
            status: Some("pending_organize".into()),
            ..Default::default()
        }),
    };

    let targets: Vec<TrackRecord> = raw_targets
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

    let target_ids: Vec<String> = targets.iter().map(|t| t.id.clone()).collect();
    let total = targets.len();
    let task = db.create_task_history("organize", &format!("批量整理 {} 首音乐", total));
    let start_msg = format!("开始批量整理 {} 首音乐", total);

    events.start_task(
        task.id.clone(),
        "organize",
        "batch",
        target_ids.clone(),
        0,
        total,
        start_msg.clone(),
    );
    events.emit_progress(TaskProgressEvent {
        task_id: task.id.clone(),
        task_type: "organize".into(),
        scope: Some("batch".into()),
        phase: "started".into(),
        current: 0,
        total,
        message: start_msg,
        track_id: None,
        track_ids: Some(target_ids),
        timestamp: String::new(),
    });

    let mut succeeded = 0usize;
    let mut failed = 0usize;

    for (i, track) in targets.iter().enumerate() {
        match organize_single_track(db, events, &track.id, true, Some(&task.id)).await {
            Ok(updated) => {
                succeeded += 1;
                let dest_name = updated
                    .target_path
                    .as_deref()
                    .and_then(|p| Path::new(p).file_name())
                    .map(|s| s.to_string_lossy().into_owned())
                    .unwrap_or_default();
                let msg = format!("整理 ({}/{}): {} → {}", i + 1, total, track.file_name, dest_name);
                events.update_task(&task.id, i + 1, total, msg.clone());
                events.emit_progress(TaskProgressEvent {
                    task_id: task.id.clone(),
                    task_type: "organize".into(),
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
                let msg = format!("整理失败 ({}/{}): {} - {}", i + 1, total, track.file_name, err);
                events.update_task(&task.id, i + 1, total, msg.clone());
                events.emit_progress(TaskProgressEvent {
                    task_id: task.id.clone(),
                    task_type: "organize".into(),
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

    let summary = format!(
        "批量整理完成：共 {} 首，成功 {} 首，失败 {} 首",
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
        task_type: "organize".into(),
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

async fn undo_organize_track_internal(
    db: &AppDatabase,
    track: &TrackRecord,
    resolved_target_root: &Path,
    task_id: &str,
) -> Result<(TrackRecord, String)> {
    let target_path = resolve_abs(Path::new(track.target_path.as_deref().unwrap_or("")));
    let mut restored_to_source = false;
    let is_cue = track.original_meta.cue.is_some();
    let is_move = track.organize_mode.as_deref() == Some("move") && !is_cue;

    if is_move && target_path.exists() {
        let src_path = Path::new(&track.source_path);
        if !src_path.exists() {
            if let Some(parent) = src_path.parent() {
                tokio::fs::create_dir_all(parent).await?;
            }
            move_file_smart(&target_path, src_path).await?;
            restored_to_source = true;
        }
    }

    let removed = cleanup_previous_organized_artifacts(
        &target_path,
        resolved_target_root,
        !restored_to_source,
    )
    .await;

    let updated = db
        .update_track_organize_result(&track.id, "pending_organize", None, None, None, None)
        .ok_or_else(|| anyhow!("更新曲目状态失败"))?;

    let summary = if restored_to_source {
        format!("已撤销整理并还原源文件: {}", track.file_name)
    } else {
        format!("已撤销整理文件: {}", track.file_name)
    };

    let detail_msg = if !removed.is_empty() {
        format!(
            "{}清理整理产物: {}",
            if restored_to_source {
                "已移回源目录，并"
            } else {
                "已"
            },
            removed.join(", ")
        )
    } else if restored_to_source {
        "已将音频文件移回源目录".to_string()
    } else {
        "目标文件已不存在，已重置为待整理状态".to_string()
    };

    db.append_task_log_entry(
        task_id,
        TaskLogEntry {
            track_id: Some(track.id.clone()),
            file_name: track.file_name.clone(),
            status: "succeeded".into(),
            target_path: Some(target_path.to_string_lossy().into_owned()),
            organize_mode: track.organize_mode.clone(),
            message: Some(detail_msg),
            ..Default::default()
        },
    );

    Ok((updated, summary))
}

pub async fn undo_organize_track(
    db: &AppDatabase,
    events: &EventHub,
    track_id: &str,
) -> Result<TrackRecord> {
    let track = db
        .get_track_by_id(track_id)
        .ok_or_else(|| anyhow!("未找到音轨: {}", track_id))?;

    if events.is_track_busy(track_id) {
        bail!("该曲目正在刮削或整理中，请稍后再试");
    }

    if track.status != "organized" || track.target_path.is_none() {
        bail!("该曲目尚未整理，无需撤销");
    }

    let settings = db.get_settings();
    let target_path_abs = resolve_abs(Path::new(track.target_path.as_deref().unwrap()));
    let resolved_target_root = if !settings.target_dir.trim().is_empty() {
        resolve_abs(Path::new(&settings.target_dir))
    } else {
        target_path_abs
            .parent()
            .map(Path::to_path_buf)
            .unwrap_or_else(|| PathBuf::from("/"))
    };

    let task = db.create_task_history("organize", &format!("撤销整理: {}", track.file_name));

    match undo_organize_track_internal(db, &track, &resolved_target_root, &task.id).await {
        Ok((updated, summary)) => {
            db.finish_task_history(&task.id, "completed", &summary, 1, 1, 0);
            Ok(updated)
        }
        Err(err) => {
            let msg = err.to_string();
            db.append_task_log_entry(
                &task.id,
                TaskLogEntry {
                    track_id: Some(track.id.clone()),
                    file_name: track.file_name.clone(),
                    status: "failed".into(),
                    target_path: Some(target_path_abs.to_string_lossy().into_owned()),
                    message: Some(msg.clone()),
                    ..Default::default()
                },
            );
            db.finish_task_history(
                &task.id,
                "failed",
                &format!("撤销整理失败: {} - {}", track.file_name, msg),
                1,
                0,
                1,
            );
            Err(err)
        }
    }
}

pub async fn undo_organize_batch_tracks(
    db: &AppDatabase,
    events: &EventHub,
    track_ids: Option<Vec<String>>,
) -> Result<BatchResult> {
    let raw_targets: Vec<TrackRecord> = match track_ids {
        Some(ids) if !ids.is_empty() => ids.iter().filter_map(|id| db.get_track_by_id(id)).collect(),
        _ => db.list_tracks(&TrackListFilters {
            status: Some("organized".into()),
            ..Default::default()
        }),
    };

    let targets: Vec<TrackRecord> = raw_targets
        .into_iter()
        .filter(|t| {
            t.status == "organized" && t.target_path.is_some() && !events.is_track_busy(&t.id)
        })
        .collect();

    if targets.is_empty() {
        return Ok(BatchResult {
            total: 0,
            succeeded: 0,
            failed: 0,
        });
    }

    let total = targets.len();
    let target_ids: Vec<String> = targets.iter().map(|t| t.id.clone()).collect();
    let task = db.create_task_history("organize", &format!("批量撤销整理 {} 首音乐", total));
    let start_msg = format!("开始批量撤销整理 {} 首音乐", total);

    events.start_task(
        task.id.clone(),
        "organize",
        "batch",
        target_ids.clone(),
        0,
        total,
        start_msg.clone(),
    );
    events.emit_progress(TaskProgressEvent {
        task_id: task.id.clone(),
        task_type: "organize".into(),
        scope: Some("batch".into()),
        phase: "started".into(),
        current: 0,
        total,
        message: start_msg,
        track_id: None,
        track_ids: Some(target_ids),
        timestamp: String::new(),
    });

    let settings = db.get_settings();
    let mut succeeded = 0usize;
    let mut failed = 0usize;

    for (i, track) in targets.iter().enumerate() {
        let target_abs = resolve_abs(Path::new(track.target_path.as_deref().unwrap()));
        let root = if !settings.target_dir.trim().is_empty() {
            resolve_abs(Path::new(&settings.target_dir))
        } else {
            target_abs
                .parent()
                .map(Path::to_path_buf)
                .unwrap_or_else(|| PathBuf::from("/"))
        };

        match undo_organize_track_internal(db, track, &root, &task.id).await {
            Ok(_) => {
                succeeded += 1;
                let msg = format!("撤销 ({}/{}): {}", i + 1, total, track.file_name);
                events.update_task(&task.id, i + 1, total, msg.clone());
                events.emit_progress(TaskProgressEvent {
                    task_id: task.id.clone(),
                    task_type: "organize".into(),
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
                let err_msg = err.to_string();
                db.append_task_log_entry(
                    &task.id,
                    TaskLogEntry {
                        track_id: Some(track.id.clone()),
                        file_name: track.file_name.clone(),
                        status: "failed".into(),
                        target_path: track.target_path.clone(),
                        message: Some(err_msg.clone()),
                        ..Default::default()
                    },
                );
                let msg = format!("撤销失败 ({}/{}): {} - {}", i + 1, total, track.file_name, err_msg);
                events.update_task(&task.id, i + 1, total, msg.clone());
                events.emit_progress(TaskProgressEvent {
                    task_id: task.id.clone(),
                    task_type: "organize".into(),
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

    let summary = format!(
        "批量撤销完成：共 {} 首，成功 {} 首，失败 {} 首",
        total, succeeded, failed
    );
    db.finish_task_history(&task.id, "completed", &summary, total, succeeded, failed);
    events.emit_progress(TaskProgressEvent {
        task_id: task.id.clone(),
        task_type: "organize".into(),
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
