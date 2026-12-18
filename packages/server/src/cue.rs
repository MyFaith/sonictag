use encoding_rs::{GB18030, UTF_16BE, UTF_16LE};
use once_cell::sync::Lazy;
use regex::Regex;
use std::collections::HashSet;
use std::path::{Path, PathBuf};

#[derive(Debug, Clone)]
pub struct ParsedCueTrack {
    pub track_number: u32,
    pub title: Option<String>,
    pub artist: Option<String>,
    pub start_sec: f64,
    pub end_sec: Option<f64>,
}

#[derive(Debug, Clone)]
pub struct ParsedSingleFileCue {
    pub cue_path: String,
    pub audio_path: String,
    pub album_title: Option<String>,
    pub album_artist: Option<String>,
    pub year: Option<i32>,
    pub genre: Option<String>,
    pub tracks: Vec<ParsedCueTrack>,
}

static CUE_TIME_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"^(\d+):(\d{1,2}):(\d{1,2})$").unwrap());
static FILE_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r#"(?i)^FILE\s+(?:"([^"]+)"|(\S+))\s+"#).unwrap());
static TRACK_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"(?i)^TRACK\s+(\d+)\s+AUDIO").unwrap());
static REM_DATE_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"(?i)^REM\s+DATE\s+(.+)$").unwrap());
static YEAR_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"(19|20)\d{2}").unwrap());
static REM_GENRE_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"(?i)^REM\s+GENRE\s+(.+)$").unwrap());
static TITLE_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"(?i)^TITLE\s+(.+)$").unwrap());
static PERFORMER_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"(?i)^PERFORMER\s+(.+)$").unwrap());
static INDEX_RE: Lazy<Regex> =
    Lazy::new(|| Regex::new(r"(?i)^INDEX\s+(\d{2})\s+(\d+:\d{1,2}:\d{1,2})").unwrap());

fn decode_cue_buffer(buf: &[u8]) -> String {
    if buf.len() >= 3 && buf[0] == 0xEF && buf[1] == 0xBB && buf[2] == 0xBF {
        return String::from_utf8_lossy(&buf[3..]).into_owned();
    }
    if buf.len() >= 2 && buf[0] == 0xFF && buf[1] == 0xFE {
        let (cow, _, _) = UTF_16LE.decode(&buf[2..]);
        return cow.into_owned();
    }
    if buf.len() >= 2 && buf[0] == 0xFE && buf[1] == 0xFF {
        let (cow, _, _) = UTF_16BE.decode(&buf[2..]);
        return cow.into_owned();
    }
    match std::str::from_utf8(buf) {
        Ok(s) => s.to_string(),
        Err(_) => {
            let (cow, _, _) = GB18030.decode(buf);
            cow.into_owned()
        }
    }
}

fn unquote(val: &str) -> String {
    let trimmed = val.trim();
    if trimmed.starts_with('"') && trimmed.ends_with('"') && trimmed.len() >= 2 {
        return trimmed[1..trimmed.len() - 1].trim().to_string();
    }
    trimmed.to_string()
}

pub fn parse_cue_time(time_str: &str) -> Option<f64> {
    let caps = CUE_TIME_RE.captures(time_str.trim())?;
    let minutes: f64 = caps[1].parse().ok()?;
    let seconds: f64 = caps[2].parse().ok()?;
    let frames: f64 = caps[3].parse().ok()?;
    Some(minutes * 60.0 + seconds + frames / 75.0)
}

fn resolve_cue_audio_file(cue_path: &Path, referenced_file: &str) -> Option<PathBuf> {
    let dir = cue_path.parent()?;
    let ref_name = Path::new(referenced_file).file_name()?;
    let direct = dir.join(ref_name);
    if direct.exists() {
        return Some(direct);
    }

    let ref_base = Path::new(referenced_file)
        .file_stem()
        .map(|s| s.to_string_lossy().into_owned())
        .unwrap_or_default();
    let cue_base = cue_path
        .file_stem()
        .map(|s| s.to_string_lossy().into_owned())
        .unwrap_or_default();

    let mut seen = HashSet::new();
    let mut bases = Vec::new();
    for b in [ref_base, cue_base] {
        if !b.is_empty() && seen.insert(b.clone()) {
            bases.push(b);
        }
    }

    let exts = [".wav", ".flac", ".ape", ".wv", ".alac", ".aiff", ".m4a"];
    for base in &bases {
        for ext in exts {
            let candidate = dir.join(format!("{}{}", base, ext));
            if candidate.exists() {
                return Some(candidate);
            }
        }
    }
    None
}

struct RawCueTrack {
    track_number: u32,
    title: Option<String>,
    artist: Option<String>,
    index01: Option<f64>,
    index00: Option<f64>,
}

pub async fn parse_single_file_cue(cue_path: &Path) -> Option<ParsedSingleFileCue> {
    let buf = tokio::fs::read(cue_path).await.ok()?;
    let text = decode_cue_buffer(&buf);

    let mut files: Vec<String> = Vec::new();
    let mut album_title: Option<String> = None;
    let mut album_artist: Option<String> = None;
    let mut year: Option<i32> = None;
    let mut genre: Option<String> = None;
    let mut tracks: Vec<RawCueTrack> = Vec::new();

    for raw_line in text.lines() {
        let line = raw_line.trim();
        if line.is_empty() {
            continue;
        }
        if let Some(caps) = FILE_RE.captures(line) {
            let fname = caps
                .get(1)
                .or_else(|| caps.get(2))
                .map(|m| m.as_str().trim().to_string())
                .unwrap_or_default();
            if !fname.is_empty() {
                files.push(fname);
            }
            continue;
        }
        if let Some(caps) = TRACK_RE.captures(line) {
            if let Ok(num) = caps[1].parse::<u32>() {
                tracks.push(RawCueTrack {
                    track_number: num,
                    title: None,
                    artist: None,
                    index01: None,
                    index00: None,
                });
            }
            continue;
        }

        if let Some(cur) = tracks.last_mut() {
            if let Some(caps) = TITLE_RE.captures(line) {
                let v = unquote(&caps[1]);
                if !v.is_empty() {
                    cur.title = Some(v);
                }
            } else if let Some(caps) = PERFORMER_RE.captures(line) {
                let v = unquote(&caps[1]);
                if !v.is_empty() {
                    cur.artist = Some(v);
                }
            } else if let Some(caps) = INDEX_RE.captures(line) {
                let idx_type = &caps[1];
                if let Some(sec) = parse_cue_time(&caps[2]) {
                    if idx_type == "01" {
                        cur.index01 = Some(sec);
                    } else if idx_type == "00" {
                        cur.index00 = Some(sec);
                    }
                }
            }
        } else if let Some(caps) = REM_DATE_RE.captures(line) {
            let unq = unquote(&caps[1]);
            if let Some(ym) = YEAR_RE.find(&unq) {
                year = ym.as_str().parse().ok();
            }
        } else if let Some(caps) = REM_GENRE_RE.captures(line) {
            let v = unquote(&caps[1]);
            if !v.is_empty() {
                genre = Some(v);
            }
        } else if let Some(caps) = TITLE_RE.captures(line) {
            let v = unquote(&caps[1]);
            if !v.is_empty() {
                album_title = Some(v);
            }
        } else if let Some(caps) = PERFORMER_RE.captures(line) {
            let v = unquote(&caps[1]);
            if !v.is_empty() {
                album_artist = Some(v);
            }
        }
    }

    if files.len() != 1 || tracks.len() < 2 {
        return None;
    }

    let audio_path = resolve_cue_audio_file(cue_path, &files[0])?;

    let mut normalized_tracks = Vec::with_capacity(tracks.len());
    for i in 0..tracks.len() {
        let t = &tracks[i];
        let start_sec = t.index01.or(t.index00).unwrap_or(0.0);
        let end_sec = tracks
            .get(i + 1)
            .and_then(|next| next.index01.or(next.index00));
        normalized_tracks.push(ParsedCueTrack {
            track_number: t.track_number,
            title: t.title.clone(),
            artist: t.artist.clone().or_else(|| album_artist.clone()),
            start_sec,
            end_sec,
        });
    }

    Some(ParsedSingleFileCue {
        cue_path: cue_path.to_string_lossy().into_owned(),
        audio_path: audio_path.to_string_lossy().into_owned(),
        album_title,
        album_artist,
        year,
        genre,
        tracks: normalized_tracks,
    })
}
