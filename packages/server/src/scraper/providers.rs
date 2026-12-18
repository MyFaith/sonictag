use anyhow::Result;
use chrono::{DateTime, Datelike};
use once_cell::sync::Lazy;
use regex::Regex;
use serde::Deserialize;
use serde_json::{json, Value};

use crate::models::ScrapeCandidate;
use crate::scraper::base::{
    build_search_keyword, fetch_json, fetch_text, score_candidate, ScrapeQuery, ScraperContext,
};

static YEAR4_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"^(\d{4})").unwrap());
static DASH_SPLIT_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"\s+-\s+").unwrap());

fn extract_year_prefix(s: Option<&str>) -> Option<i32> {
    let s = s?;
    YEAR4_RE.captures(s).and_then(|c| c[1].parse().ok())
}

// ---- 1. NetEase Cloud Music ----

#[derive(Deserialize)]
struct NeteaseSearchResp {
    result: Option<NeteaseSearchResult>,
}

#[derive(Deserialize)]
struct NeteaseSearchResult {
    songs: Option<Vec<NeteaseSong>>,
}

#[derive(Deserialize)]
struct NeteaseSong {
    id: i64,
    name: String,
    dt: Option<i64>,
    no: Option<u32>,
    cd: Option<String>,
    ar: Option<Vec<NameOnly>>,
    al: Option<NeteaseAlbum>,
    #[serde(rename = "publishTime")]
    publish_time: Option<i64>,
}

#[derive(Deserialize)]
struct NameOnly {
    name: String,
}

#[derive(Deserialize)]
struct NeteaseAlbum {
    name: Option<String>,
    #[serde(rename = "picUrl")]
    pic_url: Option<String>,
}

#[derive(Deserialize)]
struct NeteaseLyricResp {
    lrc: Option<NeteaseLrcBody>,
}

#[derive(Deserialize)]
struct NeteaseLrcBody {
    lyric: Option<String>,
}

pub async fn fetch_netease_lyric_raw(song_id: &str) -> Option<String> {
    let url = format!(
        "https://music.163.com/api/song/lyric?id={}&lv=1&kv=1&tv=-1",
        urlencoding::encode(song_id)
    );
    let data = fetch_json::<NeteaseLyricResp>(
        &url,
        reqwest::Method::GET,
        &[("Referer", "https://music.163.com/")],
        None,
        4500,
    )
    .await
    .ok()?;
    data.lrc
        .and_then(|l| l.lyric)
        .map(|s| s.trim().to_string())
        .filter(|s| !s.is_empty())
}

async fn search_netease(query: &ScrapeQuery) -> Result<Vec<ScrapeCandidate>> {
    let keyword = build_search_keyword(query);
    if keyword.is_empty() {
        return Ok(Vec::new());
    }

    let url = format!(
        "https://music.163.com/api/cloudsearch/pc?s={}&type=1&limit=8&offset=0",
        urlencoding::encode(&keyword)
    );
    let data: NeteaseSearchResp = fetch_json(
        &url,
        reqwest::Method::POST,
        &[
            ("Referer", "https://music.163.com/"),
            ("Content-Type", "application/x-www-form-urlencoded"),
        ],
        None,
        7000,
    )
    .await?;

    let songs = data.result.and_then(|r| r.songs).unwrap_or_default();
    let mut results = Vec::new();

    for (i, song) in songs.into_iter().enumerate() {
        let artists: Vec<String> = song
            .ar
            .unwrap_or_default()
            .into_iter()
            .map(|a| a.name)
            .collect();
        let artist = if artists.is_empty() {
            "Unknown Artist".to_string()
        } else {
            artists.join(" / ")
        };
        let album_artist = artists.first().cloned().unwrap_or_else(|| artist.clone());
        let album = song.al.as_ref().and_then(|a| a.name.clone());
        let cover_url = song
            .al
            .as_ref()
            .and_then(|a| a.pic_url.as_deref())
            .filter(|s| !s.is_empty())
            .map(|u| format!("{}?param=800y800", u));
        let duration = song.dt.map(|d| (d as f64 / 1000.0).round() as u32);
        let year = song
            .publish_time
            .filter(|&ms| ms > 0)
            .and_then(DateTime::from_timestamp_millis)
            .map(|dt| dt.year());
        let disc_number = song
            .cd
            .as_deref()
            .and_then(|s| s.parse::<u32>().ok())
            .filter(|&d| d > 0)
            .unwrap_or(1);

        let (score, reason) =
            score_candidate(query, &song.name, &artist, album.as_deref(), duration);
        let lyrics = if i == 0 {
            fetch_netease_lyric_raw(&song.id.to_string()).await
        } else {
            None
        };

        results.push(ScrapeCandidate {
            id: format!("netease:{}", song.id),
            source_id: "netease".into(),
            source_track_id: song.id.to_string(),
            score,
            match_reason: reason,
            title: song.name,
            artist,
            album_artist: Some(album_artist),
            album,
            year,
            track_number: song.no.filter(|&n| n > 0),
            total_tracks: None,
            disc_number: Some(disc_number),
            genre: None,
            cover_url,
            lyrics,
            duration,
        });
    }

    results.sort_by(|a, b| b.score.cmp(&a.score));
    Ok(results)
}

// ---- 2. QQ Music ----

pub async fn search_qq(query: &ScrapeQuery) -> Result<Vec<ScrapeCandidate>> {
    let keyword = build_search_keyword(query);
    if keyword.is_empty() {
        return Ok(Vec::new());
    }

    let payload = json!({
        "comm": { "ct": 19, "cv": 1859, "uin": 0 },
        "req_0": {
            "method": "DoSearchForQQMusicDesktop",
            "module": "music.search.SearchCgiService",
            "param": {
                "grp": 1,
                "num_per_page": 8,
                "page_num": 1,
                "query": keyword,
                "search_type": 0,
            }
        }
    });

    let data: Value = fetch_json(
        "https://u.y.qq.com/cgi-bin/musicu.fcg",
        reqwest::Method::POST,
        &[
            ("Referer", "https://y.qq.com/"),
            ("Content-Type", "application/json"),
        ],
        Some(payload.to_string()),
        7000,
    )
    .await?;

    let list = data
        .pointer("/req_0/data/body/song/list")
        .and_then(|v| v.as_array())
        .cloned()
        .unwrap_or_default();

    let mut results = Vec::new();
    for (idx, song) in list.into_iter().enumerate() {
        let title = song
            .get("title")
            .and_then(|v| v.as_str())
            .or_else(|| song.get("name").and_then(|v| v.as_str()))
            .unwrap_or("")
            .to_string();
        if title.is_empty() {
            continue;
        }
        let singers: Vec<String> = song
            .get("singer")
            .and_then(|v| v.as_array())
            .map(|arr| {
                arr.iter()
                    .filter_map(|s| s.get("name").and_then(|v| v.as_str()).map(ToString::to_string))
                    .collect()
            })
            .unwrap_or_default();
        let artist = if singers.is_empty() {
            "Unknown Artist".to_string()
        } else {
            singers.join(" / ")
        };
        let album_artist = singers.first().cloned().unwrap_or_else(|| artist.clone());
        let album_obj = song.get("album");
        let album = album_obj
            .and_then(|a| a.get("name"))
            .and_then(|v| v.as_str())
            .filter(|s| !s.is_empty())
            .map(ToString::to_string);
        let pub_date = song
            .get("time_public")
            .and_then(|v| v.as_str())
            .filter(|s| !s.is_empty())
            .or_else(|| {
                album_obj
                    .and_then(|a| a.get("time_public"))
                    .and_then(|v| v.as_str())
            });
        let year = extract_year_prefix(pub_date);
        let cover_url = album_obj
            .and_then(|a| a.get("mid"))
            .and_then(|v| v.as_str())
            .filter(|s| !s.is_empty())
            .map(|mid| format!("https://y.gtimg.cn/music/photo_new/T002R800x800M000{}.jpg", mid));
        let duration = song
            .get("interval")
            .and_then(|v| v.as_u64())
            .filter(|&d| d > 0)
            .map(|d| d as u32);
        let track_number = song
            .get("index_album")
            .and_then(|v| v.as_u64())
            .filter(|&n| n > 0)
            .map(|n| n as u32);
        let disc_number = song
            .get("index_cd")
            .and_then(|v| v.as_u64())
            .map(|n| if n > 0 { (n + 1) as u32 } else { 1 })
            .unwrap_or(1);

        let (score, reason) = score_candidate(query, &title, &artist, album.as_deref(), duration);
        let track_id = song
            .get("mid")
            .and_then(|v| v.as_str())
            .filter(|s| !s.is_empty())
            .map(ToString::to_string)
            .or_else(|| song.get("id").and_then(|v| v.as_i64()).map(|n| n.to_string()))
            .unwrap_or_else(|| format!("idx-{}", idx));

        results.push(ScrapeCandidate {
            id: format!("qq:{}", track_id),
            source_id: "qq".into(),
            source_track_id: track_id,
            score,
            match_reason: reason,
            title,
            artist,
            album_artist: Some(album_artist),
            album,
            year,
            track_number,
            total_tracks: None,
            disc_number: Some(disc_number),
            genre: None,
            cover_url,
            lyrics: None,
            duration,
        });
    }

    results.sort_by(|a, b| b.score.cmp(&a.score));
    Ok(results)
}

// ---- 3. Kugou ----

async fn search_kugou(query: &ScrapeQuery) -> Result<Vec<ScrapeCandidate>> {
    let keyword = build_search_keyword(query);
    if keyword.is_empty() {
        return Ok(Vec::new());
    }

    let url = format!(
        "http://mobilecdn.kugou.com/api/v3/search/song?format=json&keyword={}&page=1&pagesize=5&showtype=1",
        urlencoding::encode(&keyword)
    );
    let data: Value = fetch_json(&url, reqwest::Method::GET, &[], None, 7000).await?;
    let items = data
        .pointer("/data/info")
        .and_then(|v| v.as_array())
        .cloned()
        .unwrap_or_default();

    let mut results = Vec::new();
    for item in items {
        let title = item
            .get("songname")
            .and_then(|v| v.as_str())
            .unwrap_or("")
            .to_string();
        if title.is_empty() {
            continue;
        }
        let artist = item
            .get("singername")
            .and_then(|v| v.as_str())
            .filter(|s| !s.is_empty())
            .unwrap_or("Unknown Artist")
            .to_string();
        let album = item
            .get("album_name")
            .and_then(|v| v.as_str())
            .filter(|s| !s.is_empty())
            .map(ToString::to_string);
        let duration = item
            .get("duration")
            .and_then(|v| v.as_u64())
            .filter(|&d| d > 0)
            .map(|d| d as u32);
        let cover_url = item
            .pointer("/trans_param/union_cover")
            .and_then(|v| v.as_str())
            .filter(|s| !s.is_empty())
            .map(|u| u.replace("{size}", "400"));
        let album_artist = artist
            .split(|c| c == '、' || c == '/' || c == ',')
            .next()
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .unwrap_or(&artist)
            .to_string();

        let (score, reason) = score_candidate(query, &title, &artist, album.as_deref(), duration);
        let id = item
            .get("hash")
            .and_then(|v| v.as_str())
            .filter(|s| !s.is_empty())
            .map(ToString::to_string)
            .unwrap_or_else(|| format!("{}-{}", title, artist));

        results.push(ScrapeCandidate {
            id: format!("kugou:{}", id),
            source_id: "kugou".into(),
            source_track_id: id,
            score,
            match_reason: reason,
            title,
            artist,
            album_artist: Some(album_artist),
            album,
            year: None,
            track_number: None,
            total_tracks: None,
            disc_number: None,
            genre: None,
            cover_url,
            lyrics: None,
            duration,
        });
    }

    results.sort_by(|a, b| b.score.cmp(&a.score));
    Ok(results)
}

// ---- 4. Kuwo ----

async fn search_kuwo(query: &ScrapeQuery) -> Result<Vec<ScrapeCandidate>> {
    let keyword = build_search_keyword(query);
    if keyword.is_empty() {
        return Ok(Vec::new());
    }

    let url = format!(
        "http://search.kuwo.cn/r.s?all={}&ft=music&itemset=web_2013&client=kt&pn=0&rn=5&rformat=json&encoding=utf8",
        urlencoding::encode(&keyword)
    );
    let raw_text = fetch_text(
        &url,
        reqwest::Method::GET,
        &[("Referer", "http://www.kuwo.cn/")],
        None,
        7000,
    )
    .await?;
    let normalized = raw_text.replace('\'', "\"");
    let Ok(parsed) = serde_json::from_str::<Value>(&normalized) else {
        return Ok(Vec::new());
    };

    let list = parsed
        .get("abslist")
        .and_then(|v| v.as_array())
        .cloned()
        .unwrap_or_default();

    let mut results = Vec::new();
    for item in list {
        let title = item
            .get("SONGNAME")
            .and_then(|v| v.as_str())
            .filter(|s| !s.is_empty())
            .or_else(|| item.get("NAME").and_then(|v| v.as_str()))
            .unwrap_or("")
            .to_string();
        if title.is_empty() {
            continue;
        }
        let artist = item
            .get("ARTIST")
            .and_then(|v| v.as_str())
            .filter(|s| !s.is_empty())
            .unwrap_or("Unknown Artist")
            .replace('&', " / ");
        let album = item
            .get("ALBUM")
            .and_then(|v| v.as_str())
            .filter(|s| !s.is_empty())
            .map(ToString::to_string);
        let duration = item
            .get("DURATION")
            .and_then(|v| v.as_str())
            .and_then(|s| s.parse::<u32>().ok())
            .filter(|&d| d > 0);
        let cover_url = item
            .get("web_albumpic_short")
            .and_then(|v| v.as_str())
            .filter(|s| !s.is_empty())
            .map(|p| {
                let p = p.strip_prefix("120/").map(|r| format!("500/{}", r)).unwrap_or_else(|| p.to_string());
                format!("https://img4.kuwo.cn/star/albumcover/{}", p)
            });

        let (score, reason) = score_candidate(query, &title, &artist, album.as_deref(), duration);
        let rid = item
            .get("MUSICRID")
            .and_then(|v| v.as_str())
            .map(|s| s.trim_start_matches("MUSIC_"))
            .filter(|s| !s.is_empty())
            .map(ToString::to_string)
            .unwrap_or_else(|| format!("{}-{}", title, artist));
        let album_artist = artist
            .split(" / ")
            .next()
            .filter(|s| !s.is_empty())
            .unwrap_or(&artist)
            .to_string();

        results.push(ScrapeCandidate {
            id: format!("kuwo:{}", rid),
            source_id: "kuwo".into(),
            source_track_id: rid,
            score,
            match_reason: reason,
            title,
            artist,
            album_artist: Some(album_artist),
            album,
            year: None,
            track_number: None,
            total_tracks: None,
            disc_number: None,
            genre: None,
            cover_url,
            lyrics: None,
            duration,
        });
    }

    results.sort_by(|a, b| b.score.cmp(&a.score));
    Ok(results)
}

// ---- 5. Migu ----

async fn search_migu(query: &ScrapeQuery) -> Result<Vec<ScrapeCandidate>> {
    let keyword = build_search_keyword(query);
    if keyword.is_empty() {
        return Ok(Vec::new());
    }

    let url = format!(
        "https://pd.musicapp.migu.cn/MIGUM3.0/v1.0/content/search_all.do?text={}&pageNo=1&pageSize=5&searchSwitch=%7B%22song%22%3A1%7D",
        urlencoding::encode(&keyword)
    );
    let data: Value = fetch_json(
        &url,
        reqwest::Method::GET,
        &[("Referer", "https://music.migu.cn/"), ("channel", "0146951")],
        None,
        7000,
    )
    .await?;

    let items = data
        .pointer("/songResultData/result")
        .and_then(|v| v.as_array())
        .cloned()
        .unwrap_or_default();

    let mut results = Vec::new();
    for item in items {
        let title = item
            .get("name")
            .and_then(|v| v.as_str())
            .unwrap_or("")
            .to_string();
        if title.is_empty() {
            continue;
        }
        let singers: Vec<String> = item
            .get("singers")
            .and_then(|v| v.as_array())
            .map(|arr| {
                arr.iter()
                    .filter_map(|s| s.get("name").and_then(|v| v.as_str()).map(ToString::to_string))
                    .collect()
            })
            .unwrap_or_default();
        let artist = if singers.is_empty() {
            "Unknown Artist".to_string()
        } else {
            singers.join(" / ")
        };
        let album_artist = singers.first().cloned().unwrap_or_else(|| artist.clone());
        let album = item
            .get("albums")
            .and_then(|v| v.as_array())
            .and_then(|a| a.first())
            .and_then(|a| a.get("name"))
            .and_then(|v| v.as_str())
            .filter(|s| !s.is_empty())
            .map(ToString::to_string);
        let cover_url = item
            .get("imgItems")
            .and_then(|v| v.as_array())
            .and_then(|a| a.last())
            .and_then(|i| i.get("img"))
            .and_then(|v| v.as_str())
            .filter(|s| !s.is_empty())
            .map(ToString::to_string);

        let (score, reason) = score_candidate(query, &title, &artist, album.as_deref(), None);
        let id = item
            .get("copyrightId")
            .and_then(|v| v.as_str())
            .filter(|s| !s.is_empty())
            .or_else(|| item.get("id").and_then(|v| v.as_str()).filter(|s| !s.is_empty()))
            .map(ToString::to_string)
            .unwrap_or_else(|| format!("{}-{}", title, artist));

        results.push(ScrapeCandidate {
            id: format!("migu:{}", id),
            source_id: "migu".into(),
            source_track_id: id,
            score,
            match_reason: reason,
            title,
            artist,
            album_artist: Some(album_artist),
            album,
            year: None,
            track_number: None,
            total_tracks: None,
            disc_number: None,
            genre: None,
            cover_url,
            lyrics: None,
            duration: None,
        });
    }

    results.sort_by(|a, b| b.score.cmp(&a.score));
    Ok(results)
}

// ---- 6. iTunes / Apple Music ----

async fn search_itunes(query: &ScrapeQuery) -> Result<Vec<ScrapeCandidate>> {
    let keyword = build_search_keyword(query);
    if keyword.is_empty() {
        return Ok(Vec::new());
    }

    let url = format!(
        "https://itunes.apple.com/search?term={}&media=music&entity=song&limit=5",
        urlencoding::encode(&keyword)
    );
    let data: Value = fetch_json(&url, reqwest::Method::GET, &[], None, 7000).await?;
    let items = data
        .get("results")
        .and_then(|v| v.as_array())
        .cloned()
        .unwrap_or_default();

    let mut results = Vec::new();
    for item in items {
        let title = item
            .get("trackName")
            .and_then(|v| v.as_str())
            .unwrap_or("")
            .to_string();
        if title.is_empty() {
            continue;
        }
        let artist = item
            .get("artistName")
            .and_then(|v| v.as_str())
            .filter(|s| !s.is_empty())
            .unwrap_or("Unknown Artist")
            .to_string();
        let album = item
            .get("collectionName")
            .and_then(|v| v.as_str())
            .filter(|s| !s.is_empty())
            .map(ToString::to_string);
        let year = extract_year_prefix(item.get("releaseDate").and_then(|v| v.as_str()));
        let duration = item
            .get("trackTimeMillis")
            .and_then(|v| v.as_u64())
            .map(|ms| (ms as f64 / 1000.0).round() as u32);
        let cover_url = item
            .get("artworkUrl100")
            .and_then(|v| v.as_str())
            .filter(|s| !s.is_empty())
            .map(|u| u.replace("100x100bb", "800x800bb"));

        let (score, reason) = score_candidate(query, &title, &artist, album.as_deref(), duration);
        let id = item
            .get("trackId")
            .and_then(|v| v.as_i64())
            .map(|n| n.to_string())
            .unwrap_or_else(|| format!("{}-{}", title, artist));

        results.push(ScrapeCandidate {
            id: format!("itunes:{}", id),
            source_id: "itunes".into(),
            source_track_id: id,
            score,
            match_reason: reason,
            title,
            artist: artist.clone(),
            album_artist: Some(artist),
            album,
            year,
            track_number: item.get("trackNumber").and_then(|v| v.as_u64()).map(|n| n as u32),
            total_tracks: item.get("trackCount").and_then(|v| v.as_u64()).map(|n| n as u32),
            disc_number: Some(
                item.get("discNumber")
                    .and_then(|v| v.as_u64())
                    .map(|n| n as u32)
                    .filter(|&d| d > 0)
                    .unwrap_or(1),
            ),
            genre: item
                .get("primaryGenreName")
                .and_then(|v| v.as_str())
                .map(ToString::to_string),
            cover_url,
            lyrics: None,
            duration,
        });
    }

    results.sort_by(|a, b| b.score.cmp(&a.score));
    Ok(results)
}

// ---- 7. MusicBrainz ----

async fn search_musicbrainz(query: &ScrapeQuery) -> Result<Vec<ScrapeCandidate>> {
    let mut parts = Vec::new();
    if !query.title.trim().is_empty() {
        parts.push(format!("recording:\"{}\"", query.title.replace('"', "")));
    }
    if let Some(ref a) = query.artist {
        if !a.trim().is_empty() {
            parts.push(format!("artist:\"{}\"", a.replace('"', "")));
        }
    }
    if let Some(ref alb) = query.album {
        if !alb.trim().is_empty() {
            parts.push(format!("release:\"{}\"", alb.replace('"', "")));
        }
    }
    if parts.is_empty() {
        return Ok(Vec::new());
    }

    let joined = parts.join(" AND ");
    let q = urlencoding::encode(&joined);
    let url = format!("https://musicbrainz.org/ws/2/recording/?query={}&fmt=json&limit=5", q);
    let data: Value = fetch_json(
        &url,
        reqwest::Method::GET,
        &[("User-Agent", "SonicTag/1.0.0 (https://github.com/sonictag/sonictag)")],
        None,
        7000,
    )
    .await?;

    let recordings = data
        .get("recordings")
        .and_then(|v| v.as_array())
        .cloned()
        .unwrap_or_default();

    let mut results = Vec::new();
    for rec in recordings {
        let id = rec
            .get("id")
            .and_then(|v| v.as_str())
            .unwrap_or("")
            .to_string();
        let title = rec
            .get("title")
            .and_then(|v| v.as_str())
            .unwrap_or("")
            .to_string();
        if id.is_empty() || title.is_empty() {
            continue;
        }
        let artists: Vec<String> = rec
            .get("artist-credit")
            .and_then(|v| v.as_array())
            .map(|arr| {
                arr.iter()
                    .filter_map(|ac| {
                        ac.get("name")
                            .and_then(|v| v.as_str())
                            .or_else(|| ac.pointer("/artist/name").and_then(|v| v.as_str()))
                            .map(ToString::to_string)
                    })
                    .collect()
            })
            .unwrap_or_default();
        let artist = if artists.is_empty() {
            "Unknown Artist".to_string()
        } else {
            artists.join(" / ")
        };
        let album_artist = artists.first().cloned().unwrap_or_else(|| artist.clone());
        let release = rec
            .get("releases")
            .and_then(|v| v.as_array())
            .and_then(|a| a.first());
        let album = release
            .and_then(|r| r.get("title"))
            .and_then(|v| v.as_str())
            .map(ToString::to_string);
        let year = extract_year_prefix(release.and_then(|r| r.get("date")).and_then(|v| v.as_str()));
        let duration = rec
            .get("length")
            .and_then(|v| v.as_u64())
            .map(|ms| (ms as f64 / 1000.0).round() as u32);
        let track_number = release
            .and_then(|r| r.pointer("/media/0/track/0/number"))
            .and_then(|v| v.as_str())
            .and_then(|s| s.parse::<u32>().ok());
        let disc_number = release
            .and_then(|r| r.pointer("/media/0/position"))
            .and_then(|v| v.as_u64())
            .map(|n| n as u32)
            .unwrap_or(1);
        let total_tracks = release
            .and_then(|r| r.get("track-count"))
            .and_then(|v| v.as_u64())
            .map(|n| n as u32);
        let genre = rec
            .get("tags")
            .and_then(|v| v.as_array())
            .and_then(|tags| {
                tags.iter()
                    .max_by_key(|t| t.get("count").and_then(|v| v.as_i64()).unwrap_or(0))
                    .and_then(|t| t.get("name"))
                    .and_then(|v| v.as_str())
                    .map(ToString::to_string)
            });
        let cover_url = release
            .and_then(|r| r.get("id"))
            .and_then(|v| v.as_str())
            .map(|rid| format!("https://coverartarchive.org/release/{}/front-500", rid));

        let (score, reason) = score_candidate(query, &title, &artist, album.as_deref(), duration);

        results.push(ScrapeCandidate {
            id: format!("musicbrainz:{}", id),
            source_id: "musicbrainz".into(),
            source_track_id: id,
            score,
            match_reason: reason,
            title,
            artist,
            album_artist: Some(album_artist),
            album,
            year,
            track_number,
            total_tracks,
            disc_number: Some(disc_number),
            genre,
            cover_url,
            lyrics: None,
            duration,
        });
    }

    results.sort_by(|a, b| b.score.cmp(&a.score));
    Ok(results)
}

// ---- 8. Deezer ----

async fn search_deezer(query: &ScrapeQuery) -> Result<Vec<ScrapeCandidate>> {
    let keyword = build_search_keyword(query);
    if keyword.is_empty() {
        return Ok(Vec::new());
    }

    let url = format!(
        "https://api.deezer.com/search?q={}&limit=5",
        urlencoding::encode(&keyword)
    );
    let data: Value = fetch_json(&url, reqwest::Method::GET, &[], None, 7000).await?;
    let items = data
        .get("data")
        .and_then(|v| v.as_array())
        .cloned()
        .unwrap_or_default();

    let mut results = Vec::new();
    for item in items {
        let id = item.get("id").and_then(|v| v.as_i64()).unwrap_or(0);
        let title = item
            .get("title")
            .and_then(|v| v.as_str())
            .unwrap_or("")
            .to_string();
        if title.is_empty() {
            continue;
        }
        let artist = item
            .pointer("/artist/name")
            .and_then(|v| v.as_str())
            .unwrap_or("Unknown Artist")
            .to_string();
        let album = item
            .pointer("/album/title")
            .and_then(|v| v.as_str())
            .map(ToString::to_string);
        let duration = item
            .get("duration")
            .and_then(|v| v.as_u64())
            .filter(|&d| d > 0)
            .map(|d| d as u32);
        let cover_url = item
            .pointer("/album/cover_xl")
            .and_then(|v| v.as_str())
            .or_else(|| item.pointer("/album/cover_big").and_then(|v| v.as_str()))
            .map(ToString::to_string);

        let (score, reason) = score_candidate(query, &title, &artist, album.as_deref(), duration);

        results.push(ScrapeCandidate {
            id: format!("deezer:{}", id),
            source_id: "deezer".into(),
            source_track_id: id.to_string(),
            score,
            match_reason: reason,
            title,
            artist: artist.clone(),
            album_artist: Some(artist),
            album,
            year: None,
            track_number: item
                .get("track_position")
                .and_then(|v| v.as_u64())
                .filter(|&n| n > 0)
                .map(|n| n as u32),
            total_tracks: None,
            disc_number: Some(
                item.get("disk_number")
                    .and_then(|v| v.as_u64())
                    .filter(|&d| d > 0)
                    .map(|d| d as u32)
                    .unwrap_or(1),
            ),
            genre: None,
            cover_url,
            lyrics: None,
            duration,
        });
    }

    results.sort_by(|a, b| b.score.cmp(&a.score));
    Ok(results)
}

// ---- 9. Discogs ----

async fn search_discogs(query: &ScrapeQuery, ctx: &ScraperContext) -> Result<Vec<ScrapeCandidate>> {
    let keyword = build_search_keyword(query);
    if keyword.is_empty() {
        return Ok(Vec::new());
    }

    let url = format!(
        "https://api.discogs.com/database/search?q={}&type=release&per_page=5",
        urlencoding::encode(&keyword)
    );
    let mut headers_owned: Vec<(&str, String)> = vec![("User-Agent", "SonicTag/1.0.0".into())];
    if let Some(ref token) = ctx.discogs_token {
        let trimmed = token.trim();
        if !trimmed.is_empty() {
            headers_owned.push(("Authorization", format!("Discogs token={}", trimmed)));
        }
    }
    let headers_ref: Vec<(&str, &str)> = headers_owned
        .iter()
        .map(|(k, v)| (*k, v.as_str()))
        .collect();

    let data: Value = fetch_json(&url, reqwest::Method::GET, &headers_ref, None, 7000).await?;
    let items = data
        .get("results")
        .and_then(|v| v.as_array())
        .cloned()
        .unwrap_or_default();

    let mut results = Vec::new();
    for item in items {
        let id = item.get("id").and_then(|v| v.as_i64()).unwrap_or(0);
        let raw_title = item.get("title").and_then(|v| v.as_str()).unwrap_or("");
        let parts: Vec<&str> = DASH_SPLIT_RE.split(raw_title).collect();
        let artist = if parts.len() >= 2 {
            parts[0].trim().to_string()
        } else {
            query
                .artist
                .clone()
                .unwrap_or_else(|| "Unknown Artist".to_string())
        };
        let album = if parts.len() >= 2 {
            parts[1..].join(" - ").trim().to_string()
        } else {
            raw_title.to_string()
        };
        let title = if query.title.trim().is_empty() {
            album.clone()
        } else {
            query.title.clone()
        };
        let year = item
            .get("year")
            .and_then(|v| {
                v.as_i64()
                    .map(|n| n as i32)
                    .or_else(|| v.as_str().and_then(|s| s.parse::<i32>().ok()))
            })
            .filter(|&y| y > 0);
        let genre = item
            .get("genre")
            .and_then(|v| v.as_array())
            .and_then(|a| a.first())
            .and_then(|v| v.as_str())
            .map(ToString::to_string);
        let cover_url = item
            .get("cover_image")
            .and_then(|v| v.as_str())
            .filter(|s| !s.is_empty() && !s.ends_with("spacer.gif"))
            .map(ToString::to_string);

        let (score, reason) = score_candidate(query, &title, &artist, Some(&album), None);

        results.push(ScrapeCandidate {
            id: format!("discogs:{}", id),
            source_id: "discogs".into(),
            source_track_id: id.to_string(),
            score,
            match_reason: reason,
            title,
            artist: artist.clone(),
            album_artist: Some(artist),
            album: Some(album),
            year,
            track_number: None,
            total_tracks: None,
            disc_number: None,
            genre,
            cover_url,
            lyrics: None,
            duration: None,
        });
    }

    results.sort_by(|a, b| b.score.cmp(&a.score));
    Ok(results)
}

pub fn is_valid_provider(source_id: &str) -> bool {
    matches!(
        source_id,
        "netease"
            | "qq"
            | "kugou"
            | "kuwo"
            | "migu"
            | "itunes"
            | "musicbrainz"
            | "deezer"
            | "discogs"
    )
}

pub async fn search_provider(
    source_id: &str,
    query: &ScrapeQuery,
    ctx: &ScraperContext,
) -> Result<Vec<ScrapeCandidate>> {
    match source_id {
        "netease" => search_netease(query).await,
        "qq" => search_qq(query).await,
        "kugou" => search_kugou(query).await,
        "kuwo" => search_kuwo(query).await,
        "migu" => search_migu(query).await,
        "itunes" => search_itunes(query).await,
        "musicbrainz" => search_musicbrainz(query).await,
        "deezer" => search_deezer(query).await,
        "discogs" => search_discogs(query, ctx).await,
        _ => Ok(Vec::new()),
    }
}
