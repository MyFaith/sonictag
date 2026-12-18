use anyhow::{bail, Result};
use once_cell::sync::Lazy;
use regex::Regex;
use reqwest::header::{HeaderMap, HeaderName, HeaderValue};
use serde::de::DeserializeOwned;
use std::collections::HashSet;
use std::time::Duration;

use crate::chinese::to_simplified_str;

#[derive(Debug, Clone, Default)]
pub struct ScrapeQuery {
    pub title: String,
    pub artist: Option<String>,
    pub artist_aliases: Vec<String>,
    pub album: Option<String>,
    pub duration: Option<u32>,
    pub search_with_album: bool,
}

#[derive(Debug, Clone, Default)]
pub struct ScraperContext {
    pub discogs_token: Option<String>,
}

const DEFAULT_UA: &str = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/133.0.0.0 Safari/537.36";

static HTTP_CLIENT: Lazy<reqwest::Client> = Lazy::new(|| {
    reqwest::Client::builder()
        .pool_max_idle_per_host(8)
        .user_agent(DEFAULT_UA)
        .build()
        .expect("HTTP client")
});

pub async fn fetch_json<T: DeserializeOwned>(
    url: &str,
    method: reqwest::Method,
    extra_headers: &[(&str, &str)],
    body: Option<String>,
    timeout_ms: u64,
) -> Result<T> {
    let text = fetch_text(url, method, extra_headers, body, timeout_ms).await?;
    Ok(serde_json::from_str(&text)?)
}

pub async fn fetch_text(
    url: &str,
    method: reqwest::Method,
    extra_headers: &[(&str, &str)],
    body: Option<String>,
    timeout_ms: u64,
) -> Result<String> {
    let mut headers = HeaderMap::new();
    headers.insert(
        HeaderName::from_static("accept"),
        HeaderValue::from_static("application/json, text/plain, */*"),
    );
    for (k, v) in extra_headers {
        if let (Ok(hn), Ok(hv)) = (
            HeaderName::from_bytes(k.as_bytes()),
            HeaderValue::from_str(v),
        ) {
            headers.insert(hn, hv);
        }
    }

    let mut req = HTTP_CLIENT
        .request(method, url)
        .headers(headers)
        .timeout(Duration::from_millis(timeout_ms));
    if let Some(b) = body {
        req = req.body(b);
    }

    let res = req.send().await?;
    let status = res.status();
    if !status.is_success() {
        bail!("HTTP {} for {}", status.as_u16(), url);
    }
    Ok(res.text().await?)
}

static NORM_PUNCT_RE: Lazy<Regex> =
    Lazy::new(|| Regex::new(r#"[\s\-_.,'"`()\[\]{}【】（）《》·!！?？:：/\\]+"#).unwrap());
static VERSION_TAG_RE: Lazy<Regex> = Lazy::new(|| {
    Regex::new(r"(?i)\b(?:live|remix|remaster(?:ed)?|acoustic|instrumental|inst|karaoke|kala|off\s*vocal|demo|dj|edit|mix|version|ver|ost|cantonese|mandarin|japanese|english|radio)\b|卡拉\s*ok|伴奏|纯音乐|合唱|现场|重制|粤语|国语|日语|版").unwrap()
});
static INSTRUMENTAL_MARKER_RE: Lazy<Regex> = Lazy::new(|| {
    Regex::new(r"(?i)\b(?:original\s+)?(?:karaoke|kala|instrumental|inst\.?|off\s*vocal)\b|卡拉\s*ok|伴奏|纯音乐").unwrap()
});
static YEAR_OR_FORMAT_RE: Lazy<Regex> =
    Lazy::new(|| Regex::new(r"(?i)^(?:\d{4}|flac|wav|mp3|ape|dsd|aac|alac|sacd|hi-res|\d+bit)$").unwrap());
static PAREN_RE: Lazy<Regex> =
    Lazy::new(|| Regex::new(r"[\[(【（]([^\]\)】）]+)[\])】）]").unwrap());
static MULTI_SPACE_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"\s+").unwrap());
static HAN_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"[\u{4e00}-\u{9fff}]").unwrap());
static LATIN_INST_RE: Lazy<Regex> = Lazy::new(|| {
    Regex::new(r"(?i)[\[(【（]?\s*\b(?:original\s+)?(?:karaoke|kala|instrumental|inst\.?|off\s*vocal)\b\s*[\])】）]?").unwrap()
});

pub fn normalize_text(s: Option<&str>) -> String {
    let Some(s) = s else {
        return String::new();
    };
    if s.is_empty() {
        return String::new();
    }
    let simp = to_simplified_str(s).to_lowercase();
    NORM_PUNCT_RE.replace_all(&simp, " ").trim().to_string()
}

pub fn token_similarity(a: Option<&str>, b: Option<&str>) -> f64 {
    let na = normalize_text(a);
    let nb = normalize_text(b);
    if na.is_empty() || nb.is_empty() {
        return 0.0;
    }
    if na == nb {
        return 1.0;
    }
    if na.contains(&nb) || nb.contains(&na) {
        let len_a = na.chars().count() as f64;
        let len_b = nb.chars().count() as f64;
        let ratio = len_a.min(len_b) / len_a.max(len_b);
        return 0.72 + ratio * 0.25;
    }

    let bigrams = |s: &str| -> HashSet<String> {
        let chars: Vec<char> = s.chars().filter(|c| !c.is_whitespace()).collect();
        let mut set = HashSet::new();
        if chars.len() < 2 {
            if !chars.is_empty() {
                set.insert(chars.iter().collect());
            }
            return set;
        }
        for w in chars.windows(2) {
            set.insert(w.iter().collect());
        }
        set
    };

    let sa = bigrams(&na);
    let sb = bigrams(&nb);
    let inter = sa.iter().filter(|x| sb.contains(*x)).count();
    let union = sa.len() + sb.len() - inter;
    if union == 0 {
        0.0
    } else {
        inter as f64 / union as f64
    }
}

pub fn is_instrumental_title(title: Option<&str>) -> bool {
    title
        .map(|t| INSTRUMENTAL_MARKER_RE.is_match(t))
        .unwrap_or(false)
}

fn split_parenthetical_parts(s: &str) -> (String, Vec<String>) {
    let mut inners = Vec::new();
    for caps in PAREN_RE.captures_iter(s) {
        let trimmed = caps[1].trim();
        if !trimmed.is_empty() {
            inners.push(trimmed.to_string());
        }
    }
    let replaced = PAREN_RE.replace_all(s, " ");
    let main = MULTI_SPACE_RE.replace_all(&replaced, " ").trim().to_string();
    (main, inners)
}

pub fn bilingual_similarity(a: Option<&str>, b: Option<&str>) -> f64 {
    let direct = token_similarity(a, b);
    let (Some(a), Some(b)) = (a, b) else {
        return direct;
    };
    if a.is_empty() || b.is_empty() {
        return direct;
    }

    let (main_a, inners_a) = split_parenthetical_parts(a);
    let (main_b, inners_b) = split_parenthetical_parts(b);

    let mut parts_a: Vec<&str> = Vec::new();
    if !main_a.is_empty() {
        parts_a.push(&main_a);
    }
    for s in &inners_a {
        if !YEAR_OR_FORMAT_RE.is_match(s) {
            parts_a.push(s);
        }
    }

    let mut parts_b: Vec<&str> = Vec::new();
    if !main_b.is_empty() {
        parts_b.push(&main_b);
    }
    for s in &inners_b {
        if !YEAR_OR_FORMAT_RE.is_match(s) {
            parts_b.push(s);
        }
    }

    let mut best = direct;
    for sa in &parts_a {
        for sb in &parts_b {
            let sim = token_similarity(Some(sa), Some(sb));
            let adjusted = if sim >= 0.99 { 0.9 } else { sim * 0.88 };
            if adjusted > best {
                best = adjusted;
            }
        }
    }
    best
}

fn extract_version_tags(s: &str) -> HashSet<String> {
    let mut tags = HashSet::new();
    let lower = s.to_lowercase();
    for m in VERSION_TAG_RE.find_iter(&lower) {
        let clean: String = m.as_str().chars().filter(|c| !c.is_whitespace()).collect();
        match clean.as_str() {
            "ver" | "version" | "cantonese" | "mandarin" | "japanese" | "english" => {}
            "karaoke" | "kala" | "instrumental" | "inst" | "offvocal" | "卡拉ok" | "伴奏"
            | "纯音乐" => {
                tags.insert("instrumental".into());
            }
            "现场" => {
                tags.insert("live".into());
            }
            "remastered" | "重制" => {
                tags.insert("remaster".into());
            }
            other => {
                tags.insert(other.to_string());
            }
        }
    }
    tags
}

pub fn title_similarity(query_title: Option<&str>, candidate_title: Option<&str>) -> f64 {
    let direct = token_similarity(query_title, candidate_title);
    let (Some(qt), Some(ct)) = (query_title, candidate_title) else {
        return direct;
    };
    if qt.is_empty() || ct.is_empty() {
        return direct;
    }

    let (main_a, _) = split_parenthetical_parts(qt);
    let (main_b, _) = split_parenthetical_parts(ct);
    let core_a = if main_a.is_empty() { qt } else { &main_a };
    let core_b = if main_b.is_empty() { ct } else { &main_b };
    let core_sim = token_similarity(Some(core_a), Some(core_b));

    if core_sim < 0.6 {
        return direct.max(core_sim);
    }

    let tags_a = extract_version_tags(qt);
    let tags_b = extract_version_tags(ct);

    let version_factor = if !tags_a.is_empty() && !tags_b.is_empty() {
        let shared = tags_a.iter().filter(|t| tags_b.contains(*t)).count();
        if shared > 0 {
            1.0
        } else {
            0.9
        }
    } else if !tags_a.is_empty() || !tags_b.is_empty() {
        0.92
    } else {
        1.0
    };

    direct.max(core_sim * version_factor)
}

pub fn score_candidate(
    query: &ScrapeQuery,
    cand_title: &str,
    cand_artist: &str,
    cand_album: Option<&str>,
    cand_duration: Option<u32>,
) -> (i32, String) {
    let title_sim = title_similarity(Some(&query.title), Some(cand_title));

    let mut artist_terms: Vec<&str> = Vec::new();
    if let Some(ref a) = query.artist {
        if !a.trim().is_empty() {
            artist_terms.push(a.as_str());
        }
    }
    for alias in &query.artist_aliases {
        if !alias.trim().is_empty() {
            artist_terms.push(alias.as_str());
        }
    }

    let artist_sim = if !artist_terms.is_empty() {
        if cand_artist.is_empty() {
            0.0
        } else {
            artist_terms
                .iter()
                .map(|t| bilingual_similarity(Some(t), Some(cand_artist)))
                .fold(0.0_f64, f64::max)
        }
    } else {
        0.6
    };

    let has_query_album = query
        .album
        .as_deref()
        .map(|s| !s.trim().is_empty())
        .unwrap_or(false);
    let has_cand_album = cand_album.map(|s| !s.trim().is_empty()).unwrap_or(false);
    let album_sim = if has_query_album {
        if has_cand_album {
            bilingual_similarity(query.album.as_deref(), cand_album)
        } else {
            0.0
        }
    } else {
        0.5
    };

    let mut duration_bonus = 0.0;
    if let (Some(qd), Some(cd)) = (query.duration, cand_duration) {
        let diff = (qd as i64 - cd as i64).abs();
        if diff <= 3 {
            duration_bonus = 8.0;
        } else if diff <= 8 {
            duration_bonus = 4.0;
        } else if diff > 30 {
            duration_bonus = -12.0;
        }
    }

    let mut raw_score = if has_query_album {
        let mut s = title_sim * 44.0 + artist_sim * 26.0 + album_sim * 22.0 + duration_bonus;
        if !has_cand_album {
            s -= 6.0;
        } else if album_sim < 0.35 {
            s -= 14.0;
        }
        s
    } else {
        title_sim * 52.0 + artist_sim * 28.0 + album_sim * 14.0 + duration_bonus
    };

    if !query.title.trim().is_empty() && title_sim < 0.25 {
        raw_score -= 35.0;
    }
    if !artist_terms.is_empty() && !cand_artist.is_empty() && artist_sim < 0.25 {
        raw_score -= 25.0;
    }
    if !query.title.trim().is_empty()
        && !cand_title.trim().is_empty()
        && is_instrumental_title(Some(&query.title)) != is_instrumental_title(Some(cand_title))
    {
        raw_score -= 22.0;
    }

    let score = (raw_score.round() as i32).clamp(0, 100);

    let mut reasons = Vec::new();
    if title_sim >= 0.9 {
        reasons.push("标题精确");
    } else if title_sim >= 0.6 {
        reasons.push("标题相近");
    }
    if !artist_terms.is_empty() && artist_sim >= 0.8 {
        reasons.push("歌手匹配");
    }
    if has_query_album && has_cand_album && album_sim >= 0.75 {
        reasons.push("专辑一致");
    }
    if duration_bonus >= 4.0 {
        reasons.push("时长吻合");
    }

    let reason = if reasons.is_empty() {
        "模糊匹配".to_string()
    } else {
        reasons.join(" · ")
    };

    (score, reason)
}

pub fn build_search_keyword(query: &ScrapeQuery) -> String {
    let mut title = query.title.trim().to_string();
    if !title.is_empty() && HAN_RE.is_match(&title) && LATIN_INST_RE.is_match(&title) {
        let stripped = LATIN_INST_RE.replace_all(&title, " ");
        let collapsed = MULTI_SPACE_RE.replace_all(&stripped, " ").trim().to_string();
        title = format!("{} 伴奏", to_simplified_str(&collapsed));
    }

    let artist = query
        .artist
        .as_deref()
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .map(to_simplified_str);
    let album = if query.search_with_album {
        query
            .album
            .as_deref()
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .map(to_simplified_str)
    } else {
        query
            .album
            .as_deref()
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .map(to_simplified_str)
    };

    let mut parts = Vec::new();
    if !title.is_empty() {
        parts.push(title);
    }
    if let Some(a) = artist {
        parts.push(a);
    }
    if let Some(alb) = album {
        parts.push(alb);
    }
    parts.join(" ").trim().to_string()
}
