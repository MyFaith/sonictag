use once_cell::sync::Lazy;
use regex::Regex;
use serde::Deserialize;
use std::collections::{HashMap, HashSet};
use std::sync::Mutex;

use crate::chinese::to_simplified_str;
use crate::scraper::base::{fetch_json, normalize_text};

static CJK_RE: Lazy<Regex> =
    Lazy::new(|| Regex::new(r"[\u{4e00}-\u{9fff}\u{3040}-\u{30ff}\u{ac00}-\u{d7af}]").unwrap());
static HAN_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"[\u{4e00}-\u{9fff}]").unwrap());

static ALIAS_CACHE: Lazy<Mutex<HashMap<String, Vec<String>>>> =
    Lazy::new(|| Mutex::new(HashMap::new()));

#[derive(Deserialize)]
struct MbArtistSearchResponse {
    artists: Option<Vec<MbArtist>>,
}

#[derive(Deserialize)]
struct MbArtist {
    name: String,
    score: Option<i32>,
    aliases: Option<Vec<MbAlias>>,
}

#[derive(Deserialize)]
struct MbAlias {
    name: String,
    locale: Option<String>,
}

pub fn contains_cjk(text: Option<&str>) -> bool {
    text.map(|t| CJK_RE.is_match(t)).unwrap_or(false)
}

pub async fn resolve_dynamic_artist_aliases(artist_name: Option<&str>) -> Vec<String> {
    let Some(clean) = artist_name.map(str::trim).filter(|s| !s.is_empty()) else {
        return Vec::new();
    };
    if contains_cjk(Some(clean)) {
        return Vec::new();
    }

    let cache_key = normalize_text(Some(clean));
    if cache_key.is_empty() {
        return Vec::new();
    }

    if let Ok(cache) = ALIAS_CACHE.lock() {
        if let Some(hit) = cache.get(&cache_key) {
            return hit.clone();
        }
    }

    let url = format!(
        "https://musicbrainz.org/ws/2/artist?query={}&fmt=json&limit=3",
        urlencoding::encode(clean)
    );
    let headers = [(
        "User-Agent",
        "SonicTag/1.0 (https://github.com/MyFaith/sonictag)",
    )];

    let result = match fetch_json::<MbArtistSearchResponse>(
        &url,
        reqwest::Method::GET,
        &headers,
        None,
        5000,
    )
    .await
    {
        Ok(data) => {
            let mut found = Vec::new();
            let mut seen = HashSet::new();
            if let Some(top) = data
                .artists
                .unwrap_or_default()
                .into_iter()
                .find(|a| a.score.unwrap_or(0) >= 85)
            {
                if HAN_RE.is_match(&top.name) {
                    let simp = to_simplified_str(&top.name);
                    if seen.insert(simp.clone()) {
                        found.push(simp);
                    }
                }
                for alias in top.aliases.unwrap_or_default() {
                    if alias.name.is_empty() {
                        continue;
                    }
                    let is_zh = alias
                        .locale
                        .as_deref()
                        .map(|l| l.starts_with("zh"))
                        .unwrap_or(false);
                    if HAN_RE.is_match(&alias.name) || is_zh {
                        let simp = to_simplified_str(&alias.name);
                        if seen.insert(simp.clone()) {
                            found.push(simp);
                        }
                    }
                }
            }
            found.truncate(3);
            found
        }
        Err(_) => Vec::new(),
    };

    if let Ok(mut cache) = ALIAS_CACHE.lock() {
        cache.insert(cache_key, result.clone());
    }
    result
}
