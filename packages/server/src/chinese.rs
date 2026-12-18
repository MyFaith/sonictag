use zhconv::{zhconv, Variant};

use crate::models::{ScrapeCandidate, TrackMetadata};

pub fn to_simplified_str(text: &str) -> String {
    if text.is_empty() {
        return String::new();
    }
    zhconv(text, Variant::ZhCN)
}

pub fn to_simplified_opt(text: Option<&str>) -> Option<String> {
    text.map(|s| {
        if s.is_empty() {
            String::new()
        } else {
            to_simplified_str(s)
        }
    })
}

pub fn convert_candidate_to_simplified(candidate: &ScrapeCandidate) -> ScrapeCandidate {
    let mut out = candidate.clone();
    out.title = to_simplified_str(&out.title);
    out.artist = to_simplified_str(&out.artist);
    out.album_artist = out.album_artist.as_deref().map(to_simplified_str);
    out.album = out.album.as_deref().map(to_simplified_str);
    out.genre = out.genre.as_deref().map(to_simplified_str);
    out.lyrics = out.lyrics.as_deref().map(to_simplified_str);
    out
}

pub fn convert_metadata_to_simplified(meta: &TrackMetadata) -> TrackMetadata {
    let mut out = meta.clone();
    out.title = out.title.as_deref().map(to_simplified_str);
    out.artist = out.artist.as_deref().map(to_simplified_str);
    out.album_artist = out.album_artist.as_deref().map(to_simplified_str);
    out.album = out.album.as_deref().map(to_simplified_str);
    out.genre = out.genre.as_deref().map(to_simplified_str);
    out.lyrics = out.lyrics.as_deref().map(to_simplified_str);
    out
}
