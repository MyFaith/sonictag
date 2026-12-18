use anyhow::Result;
use lofty::config::WriteOptions;
use lofty::file::{AudioFile, TaggedFileExt};
use lofty::picture::{MimeType, Picture, PictureType};
use lofty::tag::{Accessor, ItemKey, Tag};
use once_cell::sync::Lazy;
use regex::Regex;
use std::collections::HashMap;
use std::path::Path;
use std::sync::Mutex;
use tokio::process::Command;

use crate::models::TrackMetadata;

static COVER_CACHE: Lazy<Mutex<HashMap<String, Vec<u8>>>> =
    Lazy::new(|| Mutex::new(HashMap::new()));
static DISC_DIR_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"(?i)^(?:cd|disc|disk)\s*\d+$").unwrap());

pub async fn download_cover_buffer(url: Option<&str>) -> Option<Vec<u8>> {
    let url = url?.trim();
    if url.is_empty() {
        return None;
    }

    if let Ok(cache) = COVER_CACHE.lock() {
        if let Some(bytes) = cache.get(url) {
            return Some(bytes.clone());
        }
    }

    let client = reqwest::Client::builder()
        .timeout(std::time::Duration::from_secs(8))
        .user_agent("SonicTag/1.0.0")
        .build()
        .ok()?;

    let res = client.get(url).send().await.ok()?;
    if !res.status().is_success() {
        return None;
    }
    let bytes = res.bytes().await.ok()?.to_vec();
    if bytes.len() < 256 {
        return None;
    }

    if let Ok(mut cache) = COVER_CACHE.lock() {
        if cache.len() > 60 {
            if let Some(first_key) = cache.keys().next().cloned() {
                cache.remove(&first_key);
            }
        }
        cache.insert(url.to_string(), bytes.clone());
    }

    Some(bytes)
}

pub struct EmbedTagResult {
    pub embedded: bool,
    pub note: Option<String>,
}

fn write_tags_with_lofty(
    file_path: &Path,
    meta: &TrackMetadata,
    cover_buffer: Option<&[u8]>,
) -> Result<()> {
    let mut tagged_file = lofty::read_from_path(file_path)?;
    let tag_type = tagged_file.primary_tag_type();
    if tagged_file.tag(tag_type).is_none() {
        tagged_file.insert_tag(Tag::new(tag_type));
    }
    let tag = tagged_file
        .tag_mut(tag_type)
        .ok_or_else(|| anyhow::anyhow!("Unable to create tag"))?;

    if let Some(ref title) = meta.title {
        tag.set_title(title.clone());
    }
    if let Some(ref artist) = meta.artist {
        tag.set_artist(artist.clone());
    }
    if let Some(album_artist) = meta.album_artist.as_deref().or(meta.artist.as_deref()) {
        tag.insert_text(ItemKey::AlbumArtist, album_artist.to_string());
    }
    if let Some(ref album) = meta.album {
        tag.set_album(album.clone());
    }
    if let Some(year) = meta.year {
        if year > 0 {
            tag.set_year(year as u32);
        }
    }
    if let Some(track) = meta.track_number {
        tag.set_track(track);
    }
    if let Some(total) = meta.total_tracks {
        tag.set_track_total(total);
    }
    if let Some(disc) = meta.disc_number {
        tag.set_disk(disc);
    }
    if let Some(ref genre) = meta.genre {
        tag.set_genre(genre.clone());
    }
    if let Some(ref lyrics) = meta.lyrics {
        let trimmed = lyrics.trim();
        if !trimmed.is_empty() {
            tag.insert_text(ItemKey::Lyrics, trimmed.to_string());
        }
    }
    if let Some(buf) = cover_buffer {
        let mime = if buf.starts_with(b"\x89PNG") {
            MimeType::Png
        } else {
            MimeType::Jpeg
        };
        let pic = Picture::new_unchecked(PictureType::CoverFront, Some(mime), None, buf.to_vec());
        tag.remove_picture_type(PictureType::CoverFront);
        tag.push_picture(pic);
    }

    tagged_file.save_to_path(file_path, WriteOptions::default())?;
    Ok(())
}

async fn write_tags_with_ffmpeg(
    file_path: &Path,
    ext: &str,
    meta: &TrackMetadata,
    cover_buffer: Option<&[u8]>,
) -> EmbedTagResult {
    let fp_str = file_path.to_string_lossy().into_owned();
    let tmp_out = format!("{}.sonictag.tmp{}", fp_str, ext);
    let can_embed_cover = cover_buffer.is_some() && matches!(ext, ".flac" | ".m4a");
    let tmp_cover = if can_embed_cover {
        Some(format!("{}.sonictag.cover.jpg", fp_str))
    } else {
        None
    };

    if let (Some(ref cover_path), Some(buf)) = (&tmp_cover, cover_buffer) {
        let _ = tokio::fs::write(cover_path, buf).await;
    }

    let build_args = |with_cover: bool| -> Vec<String> {
        let mut args = vec!["-y".into(), "-i".into(), fp_str.clone()];
        if with_cover {
            if let Some(ref cp) = tmp_cover {
                args.push("-i".into());
                args.push(cp.clone());
            }
        }
        args.push("-map".into());
        args.push("0:a".into());
        if with_cover && tmp_cover.is_some() {
            args.extend([
                "-map".into(),
                "1:v".into(),
                "-disposition:v:0".into(),
                "attached_pic".into(),
                "-metadata:s:v".into(),
                "title=Album cover".into(),
                "-metadata:s:v".into(),
                "comment=Cover (front)".into(),
            ]);
        }
        if let Some(ref v) = meta.title {
            args.push("-metadata".into());
            args.push(format!("title={}", v));
        }
        if let Some(ref v) = meta.artist {
            args.push("-metadata".into());
            args.push(format!("artist={}", v));
        }
        if let Some(v) = meta.album_artist.as_deref().or(meta.artist.as_deref()) {
            args.push("-metadata".into());
            args.push(format!("album_artist={}", v));
        }
        if let Some(ref v) = meta.album {
            args.push("-metadata".into());
            args.push(format!("album={}", v));
        }
        if let Some(v) = meta.year {
            args.push("-metadata".into());
            args.push(format!("date={}", v));
        }
        if let Some(v) = meta.track_number {
            args.push("-metadata".into());
            args.push(format!("track={}", v));
        }
        if let Some(v) = meta.disc_number {
            args.push("-metadata".into());
            args.push(format!("disc={}", v));
        }
        if let Some(ref v) = meta.genre {
            args.push("-metadata".into());
            args.push(format!("genre={}", v));
        }
        if let Some(ref v) = meta.lyrics {
            let trimmed = v.trim();
            if !trimmed.is_empty() {
                args.push("-metadata".into());
                args.push(format!("lyrics={}", trimmed));
            }
        }
        args.push("-c".into());
        args.push("copy".into());
        args.push(tmp_out.clone());
        args
    };

    let mut ok = false;
    let first_args = build_args(tmp_cover.is_some());
    if let Ok(Ok(out)) = tokio::time::timeout(
        std::time::Duration::from_secs(25),
        Command::new("ffmpeg").args(&first_args).output(),
    )
    .await
    {
        ok = out.status.success();
    }

    if !ok && tmp_cover.is_some() {
        let _ = tokio::fs::remove_file(&tmp_out).await;
        let fallback_args = build_args(false);
        if let Ok(Ok(out)) = tokio::time::timeout(
            std::time::Duration::from_secs(20),
            Command::new("ffmpeg").args(&fallback_args).output(),
        )
        .await
        {
            ok = out.status.success();
        }
    }

    if let Some(ref cp) = tmp_cover {
        let _ = tokio::fs::remove_file(cp).await;
    }

    if ok {
        if tokio::fs::rename(&tmp_out, file_path).await.is_ok() {
            return EmbedTagResult {
                embedded: true,
                note: None,
            };
        }
    }

    let _ = tokio::fs::remove_file(&tmp_out).await;
    EmbedTagResult {
        embedded: false,
        note: Some("音频内嵌标签写入未成功，已保留原音频流".into()),
    }
}

pub async fn write_embedded_tags(
    file_path: &Path,
    meta: &TrackMetadata,
    cover_buffer: Option<&[u8]>,
) -> EmbedTagResult {
    let ext = file_path
        .extension()
        .and_then(|s| s.to_str())
        .map(|s| format!(".{}", s.to_lowercase()))
        .unwrap_or_default();

    // First try native Rust lofty (fast, zero-process, supports mp3/flac/m4a/ogg/opus/wav/aiff/ape/wv)
    let p_clone = file_path.to_path_buf();
    let meta_clone = meta.clone();
    let cover_clone = cover_buffer.map(|b| b.to_vec());
    let lofty_res = tokio::task::spawn_blocking(move || {
        write_tags_with_lofty(&p_clone, &meta_clone, cover_clone.as_deref())
    })
    .await;

    if let Ok(Ok(())) = lofty_res {
        return EmbedTagResult {
            embedded: true,
            note: None,
        };
    }

    // Fallback to ffmpeg for edge container formats
    if matches!(
        ext.as_str(),
        ".flac" | ".m4a" | ".ogg" | ".opus" | ".aac" | ".wav"
    ) {
        return write_tags_with_ffmpeg(file_path, &ext, meta, cover_buffer).await;
    }

    EmbedTagResult {
        embedded: false,
        note: Some(format!("{} 格式暂不支持内嵌写入", ext.to_uppercase())),
    }
}

fn escape_xml(value: &str) -> String {
    value
        .replace('&', "&amp;")
        .replace('<', "&lt;")
        .replace('>', "&gt;")
        .replace('"', "&quot;")
        .replace('\'', "&apos;")
}

pub struct SidecarOptions<'a> {
    pub write_lyrics: bool,
    pub write_cover: bool,
    pub write_nfo: bool,
    pub target_root: Option<&'a Path>,
}

pub async fn write_sidecar_files(
    target_audio_path: &Path,
    meta: &TrackMetadata,
    cover_buffer: Option<&[u8]>,
    options: SidecarOptions<'_>,
) -> Result<()> {
    let Some(dir) = target_audio_path.parent() else {
        return Ok(());
    };
    let base_name = target_audio_path
        .file_stem()
        .map(|s| s.to_string_lossy().into_owned())
        .unwrap_or_else(|| "track".to_string());

    if options.write_lyrics {
        if let Some(ref lyrics) = meta.lyrics {
            let trimmed = lyrics.trim();
            if !trimmed.is_empty() {
                let lrc_path = dir.join(format!("{}.lrc", base_name));
                tokio::fs::write(&lrc_path, format!("{}\n", trimmed)).await?;
            }
        }
    }

    if options.write_cover {
        if let Some(buf) = cover_buffer {
            let cover_path = dir.join("cover.jpg");
            if !cover_path.exists() {
                tokio::fs::write(&cover_path, buf).await?;
            }
        }
    }

    if options.write_nfo {
        let nfo_path = dir.join(format!("{}.nfo", base_name));
        let mut lines = vec![
            "<?xml version=\"1.0\" encoding=\"UTF-8\" standalone=\"yes\"?>".to_string(),
            "<song>".to_string(),
        ];
        if let Some(ref v) = meta.title {
            lines.push(format!("  <title>{}</title>", escape_xml(v)));
        }
        if let Some(ref v) = meta.artist {
            lines.push(format!("  <artist>{}</artist>", escape_xml(v)));
        }
        if let Some(ref v) = meta.album_artist {
            lines.push(format!("  <albumartist>{}</albumartist>", escape_xml(v)));
        }
        if let Some(ref v) = meta.album {
            lines.push(format!("  <album>{}</album>", escape_xml(v)));
        }
        if let Some(v) = meta.year {
            lines.push(format!("  <year>{}</year>", v));
        }
        if let Some(v) = meta.track_number {
            lines.push(format!("  <track>{}</track>", v));
        }
        if let Some(v) = meta.disc_number {
            lines.push(format!("  <disc>{}</disc>", v));
        }
        if let Some(ref v) = meta.genre {
            lines.push(format!("  <genre>{}</genre>", escape_xml(v)));
        }
        lines.push("</song>".to_string());
        tokio::fs::write(&nfo_path, format!("{}\n", lines.join("\n"))).await?;

        let resolved_root = options
            .target_root
            .map(|r| std::fs::canonicalize(r).unwrap_or_else(|_| r.to_path_buf()));
        let resolved_dir = std::fs::canonicalize(dir).unwrap_or_else(|_| dir.to_path_buf());
        let dir_name = resolved_dir
            .file_name()
            .map(|s| s.to_string_lossy().into_owned())
            .unwrap_or_default();
        let album_dir = if DISC_DIR_RE.is_match(&dir_name) {
            resolved_dir
                .parent()
                .map(Path::to_path_buf)
                .unwrap_or_else(|| resolved_dir.clone())
        } else {
            resolved_dir.clone()
        };
        let artist_dir = album_dir.parent().map(Path::to_path_buf);

        let is_inside_subdir = |candidate: &Path| -> bool {
            match &resolved_root {
                None => true,
                Some(root) => candidate != root && candidate.starts_with(root),
            }
        };

        if let Some(ref album) = meta.album {
            if is_inside_subdir(&album_dir) {
                let album_nfo_path = album_dir.join("album.nfo");
                let album_artist = meta.album_artist.as_deref().or(meta.artist.as_deref());
                let mut album_lines = vec![
                    "<?xml version=\"1.0\" encoding=\"UTF-8\" standalone=\"yes\"?>".to_string(),
                    "<album>".to_string(),
                    format!("  <title>{}</title>", escape_xml(album)),
                ];
                if let Some(v) = meta.year {
                    album_lines.push(format!("  <year>{}</year>", v));
                }
                if let Some(ref v) = meta.genre {
                    album_lines.push(format!("  <genre>{}</genre>", escape_xml(v)));
                }
                if let Some(v) = album_artist {
                    album_lines.push(format!("  <albumartist>{}</albumartist>", escape_xml(v)));
                }
                if let Some(ref v) = meta.artist {
                    album_lines.push(format!("  <artist>{}</artist>", escape_xml(v)));
                }
                album_lines.push("  <lockdata>false</lockdata>".to_string());
                album_lines.push("</album>".to_string());
                let _ = tokio::fs::write(&album_nfo_path, format!("{}\n", album_lines.join("\n"))).await;
            }
        }

        if let (Some(artist_name), Some(ref art_dir)) = (
            meta.album_artist.as_deref().or(meta.artist.as_deref()),
            artist_dir,
        ) {
            if is_inside_subdir(art_dir) {
                let artist_nfo_path = art_dir.join("artist.nfo");
                let mut artist_lines = vec![
                    "<?xml version=\"1.0\" encoding=\"UTF-8\" standalone=\"yes\"?>".to_string(),
                    "<artist>".to_string(),
                    format!("  <name>{}</name>", escape_xml(artist_name)),
                    format!("  <sortname>{}</sortname>", escape_xml(artist_name)),
                ];
                if let Some(ref v) = meta.genre {
                    artist_lines.push(format!("  <genre>{}</genre>", escape_xml(v)));
                }
                artist_lines.push("  <lockdata>false</lockdata>".to_string());
                artist_lines.push("</artist>".to_string());
                let _ = tokio::fs::write(&artist_nfo_path, format!("{}\n", artist_lines.join("\n"))).await;
            }
        }
    }

    Ok(())
}
