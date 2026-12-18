use once_cell::sync::Lazy;
use regex::Regex;
use std::path::Path;

use crate::models::TrackMetadata;

static DISC_SUBDIR_RE: Lazy<Regex> =
    Lazy::new(|| Regex::new(r"(?i)^(?:cd|disc|disk)\s*0*(\d+)(?:\s*[-–_].*)?$").unwrap());
static TRAILING_FORMAT_RE: Lazy<Regex> = Lazy::new(|| {
    Regex::new(r"(?i)\s+(?:flac|wav|ape|dsd|sacd|alac|aac|ogg|opus|mp3|lossless|hi-res|24bit|16bit|24-\d{2,3}|320k|web|vinyl)+$").unwrap()
});
static BRACKET_TAG_RE: Lazy<Regex> = Lazy::new(|| {
    Regex::new(r"(?i)\s*[\[(【（][^\]\)】）]*(?:flac|wav|mp3|alac|ape|dsd|sacd|aac|ogg|opus|lossless|hi-res|24bit|16bit|web|cd|vinyl|\d{4})[^\]\)】）]*[\])】）]").unwrap()
});
static PLACEHOLDER_TITLE_RE: Lazy<Regex> = Lazy::new(|| {
    Regex::new(r"(?i)^(?:(?:audio\s*)?track\s*0*\d*|音轨\s*0*\d*|曲目\s*0*\d*|第\s*\d+\s*首|未知标题|未知曲目|unknown(?:\s+title)?|untitled|no\s*title)$").unwrap()
});
static PLACEHOLDER_ARTIST_RE: Lazy<Regex> = Lazy::new(|| {
    Regex::new(r"(?i)^(?:未知艺术家|未知歌手|未知艺人|未知|佚名|unknown(?:\s+artist)?|no\s*artist)$").unwrap()
});
static PLACEHOLDER_ALBUM_RE: Lazy<Regex> = Lazy::new(|| {
    Regex::new(r"(?i)^(?:未知标题|未知专辑|未知|unknown(?:\s+album)?|untitled|no\s*album)$").unwrap()
});
static DISC_TRACK_RE: Lazy<Regex> =
    Lazy::new(|| Regex::new(r"^(\d{1,2})[-.](\d{1,2})\s*[-._\s]\s*(.+)$").unwrap());
static TRACK_PREFIX_RE: Lazy<Regex> =
    Lazy::new(|| Regex::new(r"^(\d{1,2})\s*[-._\s]\s*(.+)$").unwrap());
static DASH_SPLIT_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"\s+-\s+").unwrap());
static BRACKET_YEAR_RE: Lazy<Regex> =
    Lazy::new(|| Regex::new(r"[\[(【（](\d{4})[\])】）]").unwrap());

pub fn is_placeholder_title(value: Option<&str>) -> bool {
    let trimmed = value.unwrap_or("").trim();
    trimmed.is_empty() || PLACEHOLDER_TITLE_RE.is_match(trimmed)
}

pub fn is_placeholder_artist(value: Option<&str>) -> bool {
    let trimmed = value.unwrap_or("").trim();
    trimmed.is_empty() || PLACEHOLDER_ARTIST_RE.is_match(trimmed)
}

pub fn is_placeholder_album(value: Option<&str>) -> bool {
    let trimmed = value.unwrap_or("").trim();
    trimmed.is_empty() || PLACEHOLDER_ALBUM_RE.is_match(trimmed) || is_disc_subdir(trimmed)
}

pub fn parse_disc_subdir(name: &str) -> Option<u32> {
    let caps = DISC_SUBDIR_RE.captures(name.trim())?;
    let num: u32 = caps[1].parse().ok()?;
    if num > 0 {
        Some(num)
    } else {
        None
    }
}

pub fn is_disc_subdir(name: &str) -> bool {
    parse_disc_subdir(name).is_some()
}

pub struct ParsedFileName {
    pub title: String,
    pub artist: Option<String>,
    pub track_number: Option<u32>,
    pub disc_number: Option<u32>,
}

pub fn parse_title_from_file_name(file_name: &str) -> ParsedFileName {
    let p = Path::new(file_name);
    let base_name = p
        .file_stem()
        .map(|s| s.to_string_lossy().trim().to_string())
        .unwrap_or_else(|| file_name.trim().to_string());

    let mut disc_number: Option<u32> = None;
    let mut track_number: Option<u32> = None;
    let mut cleaned = base_name.clone();

    if let Some(caps) = DISC_TRACK_RE.captures(&cleaned) {
        disc_number = caps[1].parse().ok();
        track_number = caps[2].parse().ok();
        cleaned = caps[3].trim().to_string();
    } else if let Some(caps) = TRACK_PREFIX_RE.captures(&cleaned) {
        track_number = caps[1].parse().ok();
        cleaned = caps[2].trim().to_string();
    }

    let mut artist: Option<String> = None;
    let mut title = cleaned.clone();
    let parts: Vec<&str> = DASH_SPLIT_RE.split(&cleaned).collect();
    if parts.len() >= 2 {
        let a = parts[0].trim();
        if !a.is_empty() {
            artist = Some(a.to_string());
        }
        title = parts[1..].join(" - ").trim().to_string();
    }

    ParsedFileName {
        title: if title.is_empty() { base_name } else { title },
        artist,
        track_number,
        disc_number,
    }
}

pub struct EffectiveQueryMeta {
    pub title: String,
    pub artist: Option<String>,
    pub album: Option<String>,
}

pub fn resolve_effective_query_meta(
    relative_path: &str,
    file_name: &str,
    original_meta: &TrackMetadata,
) -> EffectiveQueryMeta {
    let from_file = parse_title_from_file_name(file_name);
    let title = if !is_placeholder_title(original_meta.title.as_deref()) {
        original_meta.title.as_deref().unwrap().trim().to_string()
    } else {
        from_file.title
    };
    let artist = if !is_placeholder_artist(original_meta.artist.as_deref()) {
        Some(original_meta.artist.as_deref().unwrap().trim().to_string())
    } else {
        from_file
            .artist
            .or_else(|| infer_artist_from_relative_path(relative_path))
    };
    let album = if !is_placeholder_album(original_meta.album.as_deref()) {
        Some(original_meta.album.as_deref().unwrap().trim().to_string())
    } else {
        infer_album_from_relative_path(relative_path)
    };

    EffectiveQueryMeta {
        title,
        artist,
        album,
    }
}

fn clean_folder_name(folder: &str) -> (String, Option<i32>) {
    let mut year = None;
    if let Some(caps) = BRACKET_YEAR_RE.captures(folder) {
        if let Ok(y) = caps[1].parse::<i32>() {
            if (1900..=2099).contains(&y) {
                year = Some(y);
            }
        }
    }

    let mut cleaned = BRACKET_TAG_RE.replace_all(folder, "").trim().to_string();
    loop {
        let next = TRAILING_FORMAT_RE.replace(&cleaned, "").trim().to_string();
        if next == cleaned {
            break;
        }
        cleaned = next;
    }

    (cleaned, year)
}

fn split_artist_album_folder(folder: &str) -> (Option<String>, Option<String>, Option<i32>) {
    let (cleaned, year) = clean_folder_name(folder);
    if let Some(dash_idx) = cleaned.find(" - ") {
        if dash_idx > 0 && dash_idx < cleaned.len() - 3 {
            let a = cleaned[..dash_idx].trim();
            let alb = cleaned[dash_idx + 3..].trim();
            return (
                if a.is_empty() { None } else { Some(a.to_string()) },
                if alb.is_empty() { None } else { Some(alb.to_string()) },
                year,
            );
        }
    }
    (
        None,
        if cleaned.is_empty() { None } else { Some(cleaned) },
        year,
    )
}

pub fn posix_dirname(rel: &str) -> String {
    let normalized = rel.replace('\\', "/");
    match normalized.rfind('/') {
        Some(0) => "/".to_string(),
        Some(idx) => normalized[..idx].to_string(),
        None => ".".to_string(),
    }
}

pub fn infer_album_from_relative_path(relative_path: &str) -> Option<String> {
    let dir = posix_dirname(relative_path);
    if dir.is_empty() || dir == "." {
        return None;
    }
    let segments: Vec<&str> = dir.split('/').filter(|s| !s.is_empty()).collect();
    if segments.is_empty() {
        return None;
    }
    let mut folder = segments[segments.len() - 1];
    if is_disc_subdir(folder) {
        if segments.len() < 2 {
            return None;
        }
        folder = segments[segments.len() - 2];
    }
    split_artist_album_folder(folder).1
}

pub fn infer_artist_from_relative_path(relative_path: &str) -> Option<String> {
    let dir = posix_dirname(relative_path);
    if dir.is_empty() || dir == "." {
        return None;
    }
    let segments: Vec<&str> = dir.split('/').filter(|s| !s.is_empty()).collect();
    if segments.is_empty() {
        return None;
    }
    let mut album_idx = segments.len() - 1;
    if is_disc_subdir(segments[album_idx]) {
        if album_idx < 1 {
            return None;
        }
        album_idx -= 1;
    }
    if let Some(a) = split_artist_album_folder(segments[album_idx]).0 {
        return Some(a);
    }
    if album_idx >= 1 {
        let (parent, _) = clean_folder_name(segments[album_idx - 1]);
        if !parent.is_empty() && !is_disc_subdir(&parent) {
            return Some(parent);
        }
    }
    None
}

pub fn parse_metadata_from_path(file_path: &Path, source_dir: &Path) -> TrackMetadata {
    let file_name = file_path
        .file_name()
        .map(|s| s.to_string_lossy().into_owned())
        .unwrap_or_default();
    let parsed_fn = parse_title_from_file_name(&file_name);

    let rel_path = file_path
        .strip_prefix(source_dir)
        .unwrap_or(file_path)
        .to_string_lossy()
        .replace('\\', "/");
    let rel_dir = posix_dirname(&rel_path);
    let dir_parts: Vec<&str> = if rel_dir == "." {
        Vec::new()
    } else {
        rel_dir.split('/').filter(|s| !s.is_empty()).collect()
    };

    let mut disc_number = parsed_fn.disc_number;
    let mut artist = parsed_fn.artist;

    let mut album_idx: isize = dir_parts.len() as isize - 1;
    if album_idx >= 0 {
        if let Some(dir_disc) = parse_disc_subdir(dir_parts[album_idx as usize]) {
            if disc_number.is_none() {
                disc_number = Some(dir_disc);
            }
            album_idx -= 1;
        }
    }

    let mut album = None;
    let mut year = None;
    if album_idx >= 0 {
        let idx = album_idx as usize;
        let (folder_artist, folder_album, folder_year) = split_artist_album_folder(dir_parts[idx]);
        album = folder_album;
        year = folder_year;
        if artist.is_none() {
            artist = folder_artist;
        }
        if artist.is_none() && idx >= 1 {
            let (parent_artist, _) = clean_folder_name(dir_parts[idx - 1]);
            if !parent_artist.is_empty() && !is_disc_subdir(&parent_artist) {
                artist = Some(parent_artist);
            }
        }
    }

    TrackMetadata {
        title: Some(parsed_fn.title),
        artist,
        album,
        year,
        track_number: parsed_fn.track_number,
        disc_number,
        ..Default::default()
    }
}
