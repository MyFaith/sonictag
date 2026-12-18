use once_cell::sync::Lazy;
use regex::Regex;
use std::collections::HashMap;

use crate::models::{RenderedTargetPath, TrackMetadata, DEFAULT_PATH_TEMPLATE};

static ILLEGAL_CHARS_RE: Lazy<Regex> =
    Lazy::new(|| Regex::new(r#"[<>:"/\\|?*\x00-\x1F]"#).unwrap());
static MULTI_SPACE_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"\s+").unwrap());
static VAR_TOKEN_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"\{([a-zA-Z0-9_]+)\}").unwrap());

pub fn sanitize_path_segment(input: &str, fallback: &str) -> String {
    let replaced = ILLEGAL_CHARS_RE.replace_all(input, "_");
    let collapsed = MULTI_SPACE_RE.replace_all(&replaced, " ");
    let trimmed = collapsed
        .trim_start_matches('.')
        .trim_end_matches('.')
        .trim();

    if trimmed.is_empty() || trimmed == "." || trimmed == ".." {
        return fallback.to_string();
    }

    trimmed.chars().take(180).collect()
}

fn build_variable_map(meta: &TrackMetadata, ext: &str) -> HashMap<&'static str, String> {
    let artist = meta
        .artist
        .as_deref()
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .unwrap_or("Unknown Artist")
        .to_string();
    let album_artist = meta
        .album_artist
        .as_deref()
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .map(ToString::to_string)
        .unwrap_or_else(|| artist.clone());
    let album = meta
        .album
        .as_deref()
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .unwrap_or("Unknown Album")
        .to_string();
    let title = meta
        .title
        .as_deref()
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .unwrap_or("Unknown Title")
        .to_string();
    let year = meta
        .year
        .filter(|&y| y != 0)
        .map(|y| y.to_string())
        .unwrap_or_else(|| "0000".to_string());
    let track_num = meta.track_number.filter(|&n| n > 0).unwrap_or(1);
    let disc_num = meta.disc_number.filter(|&n| n > 0).unwrap_or(1);
    let genre = meta
        .genre
        .as_deref()
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .unwrap_or("Unknown Genre")
        .to_string();
    let clean_ext = {
        let s = ext.trim_start_matches('.').to_uppercase();
        if s.is_empty() {
            "AUDIO".to_string()
        } else {
            s
        }
    };

    let is_multi_disc = meta.total_discs.unwrap_or(0) > 1 || disc_num > 1;

    let mut map = HashMap::new();
    map.insert("albumArtist", album_artist);
    map.insert("artist", artist);
    map.insert("album", album);
    map.insert("title", title);
    map.insert("year", year);
    map.insert("track", track_num.to_string());
    map.insert("track2", format!("{:02}", track_num));
    map.insert("disc", disc_num.to_string());
    map.insert(
        "discPrefix",
        if is_multi_disc {
            format!("{}-", disc_num)
        } else {
            String::new()
        },
    );
    map.insert(
        "discDir",
        if is_multi_disc {
            format!("CD{}", disc_num)
        } else {
            String::new()
        },
    );
    map.insert("genre", genre);
    map.insert("format", clean_ext);
    map
}

fn replace_variables(template: &str, vars: &HashMap<&'static str, String>) -> String {
    VAR_TOKEN_RE
        .replace_all(template, |caps: &regex::Captures| {
            let key = &caps[1];
            match vars.get(key) {
                Some(val) if !val.is_empty() => sanitize_path_segment(val, "Unknown"),
                _ => String::new(),
            }
        })
        .into_owned()
}

pub fn render_path_template(
    path_template: &str,
    meta: &TrackMetadata,
    ext: &str,
) -> RenderedTargetPath {
    let vars = build_variable_map(meta, ext);
    let normalized_ext = if ext.starts_with('.') {
        ext.to_lowercase()
    } else {
        format!(".{}", ext.to_lowercase())
    };

    let tpl = if path_template.trim().is_empty() {
        DEFAULT_PATH_TEMPLATE
    } else {
        path_template
    };

    let raw_segments: Vec<&str> = tpl
        .split(|c| c == '/' || c == '\\')
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .collect();

    let effective_segments: Vec<&str> = if raw_segments.is_empty() {
        DEFAULT_PATH_TEMPLATE.split('/').collect()
    } else {
        raw_segments
    };

    let (raw_folder_segments, raw_file_segment) = (
        &effective_segments[..effective_segments.len() - 1],
        effective_segments[effective_segments.len() - 1],
    );

    let folder_segments: Vec<String> = raw_folder_segments
        .iter()
        .filter_map(|seg| {
            let replaced = replace_variables(seg, &vars);
            let trimmed = replaced.trim();
            if trimmed.is_empty() {
                None
            } else {
                Some(sanitize_path_segment(trimmed, "Unknown"))
            }
        })
        .collect();

    let raw_file = replace_variables(raw_file_segment, &vars);
    let title_fallback = sanitize_path_segment(vars.get("title").map(String::as_str).unwrap_or("track"), "track");
    let safe_base = sanitize_path_segment(&raw_file, &title_fallback);
    let file_name = format!("{}{}", safe_base, normalized_ext);

    let mut all_parts = folder_segments.clone();
    all_parts.push(file_name.clone());
    let relative_path = all_parts.join("/");

    RenderedTargetPath {
        folder_segments,
        file_name,
        relative_path,
    }
}
