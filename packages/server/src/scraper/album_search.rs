use chrono::{DateTime, Datelike};
use once_cell::sync::Lazy;
use regex::Regex;
use serde_json::{json, Value};
use std::collections::{HashMap, HashSet};

use crate::models::{ScrapeCandidate, TrackRecord};
use crate::path_meta::{is_placeholder_title, parse_title_from_file_name};
use crate::scraper::base::{bilingual_similarity, fetch_json, title_similarity};

static YEAR4_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"^(\d{4})").unwrap());

#[derive(Debug, Clone)]
pub struct AlbumTrackEntry {
    pub source_track_id: String,
    pub title: String,
    pub artist: String,
    pub duration: Option<u32>,
    pub track_number: u32,
    pub disc_number: Option<u32>,
}

#[derive(Debug, Clone)]
pub struct AlbumReleaseResult {
    pub source_id: String,
    pub album_id: String,
    pub album_title: String,
    pub album_artist: String,
    pub year: Option<i32>,
    pub genre: Option<String>,
    pub cover_url: Option<String>,
    pub tracks: Vec<AlbumTrackEntry>,
}

pub struct AlignedAlbumMatch {
    pub release: AlbumReleaseResult,
    pub confidence: i32,
    pub matches: HashMap<String, ScrapeCandidate>,
}

fn extract_year_prefix(s: Option<&str>) -> Option<i32> {
    let s = s?;
    YEAR4_RE.captures(s).and_then(|c| c[1].parse().ok())
}

async fn search_netease_albums(keyword: &str) -> Vec<AlbumReleaseResult> {
    let url = format!(
        "https://music.163.com/api/cloudsearch/pc?s={}&type=10&limit=4&offset=0",
        urlencoding::encode(keyword)
    );
    let Ok(data) = fetch_json::<Value>(
        &url,
        reqwest::Method::POST,
        &[
            ("Referer", "https://music.163.com/"),
            ("Content-Type", "application/x-www-form-urlencoded"),
        ],
        None,
        7000,
    )
    .await
    else {
        return Vec::new();
    };

    let albums = data
        .pointer("/result/albums")
        .and_then(|v| v.as_array())
        .cloned()
        .unwrap_or_default();

    let mut results = Vec::new();
    for alb in albums.into_iter().take(3) {
        let Some(alb_id) = alb.get("id").and_then(|v| v.as_i64()) else {
            continue;
        };
        let detail_url = format!("https://music.163.com/api/v1/album/{}", alb_id);
        let Ok(detail) = fetch_json::<Value>(
            &detail_url,
            reqwest::Method::GET,
            &[("Referer", "https://music.163.com/")],
            None,
            7000,
        )
        .await
        else {
            continue;
        };
        let songs = detail
            .get("songs")
            .and_then(|v| v.as_array())
            .cloned()
            .unwrap_or_default();
        if songs.is_empty() {
            continue;
        }
        let info = detail.get("album").unwrap_or(&alb);
        let album_artist = info
            .pointer("/artist/name")
            .and_then(|v| v.as_str())
            .filter(|s| !s.is_empty())
            .map(ToString::to_string)
            .or_else(|| {
                info.get("artists").and_then(|v| v.as_array()).map(|arr| {
                    arr.iter()
                        .filter_map(|a| a.get("name").and_then(|v| v.as_str()))
                        .collect::<Vec<_>>()
                        .join(" / ")
                })
            })
            .filter(|s| !s.is_empty())
            .unwrap_or_else(|| "Unknown Artist".to_string());
        let year = info
            .get("publishTime")
            .and_then(|v| v.as_i64())
            .filter(|&ms| ms > 0)
            .and_then(DateTime::from_timestamp_millis)
            .map(|dt| dt.year());
        let album_title = info
            .get("name")
            .and_then(|v| v.as_str())
            .or_else(|| alb.get("name").and_then(|v| v.as_str()))
            .unwrap_or("")
            .to_string();
        let cover_url = info
            .get("picUrl")
            .and_then(|v| v.as_str())
            .or_else(|| alb.get("picUrl").and_then(|v| v.as_str()))
            .map(ToString::to_string);

        let tracks: Vec<AlbumTrackEntry> = songs
            .into_iter()
            .enumerate()
            .map(|(idx, s)| {
                let s_artist = s
                    .get("ar")
                    .and_then(|v| v.as_array())
                    .map(|arr| {
                        arr.iter()
                            .filter_map(|a| a.get("name").and_then(|v| v.as_str()))
                            .collect::<Vec<_>>()
                            .join(" / ")
                    })
                    .filter(|x| !x.is_empty())
                    .unwrap_or_else(|| album_artist.clone());
                AlbumTrackEntry {
                    source_track_id: s
                        .get("id")
                        .and_then(|v| v.as_i64())
                        .map(|n| n.to_string())
                        .unwrap_or_else(|| idx.to_string()),
                    title: s
                        .get("name")
                        .and_then(|v| v.as_str())
                        .unwrap_or("")
                        .to_string(),
                    artist: s_artist,
                    duration: s
                        .get("dt")
                        .and_then(|v| v.as_u64())
                        .map(|ms| (ms as f64 / 1000.0).round() as u32),
                    track_number: s
                        .get("no")
                        .and_then(|v| v.as_u64())
                        .filter(|&n| n > 0)
                        .map(|n| n as u32)
                        .unwrap_or((idx + 1) as u32),
                    disc_number: Some(
                        s.get("cd")
                            .and_then(|v| v.as_str())
                            .and_then(|c| c.parse::<u32>().ok())
                            .filter(|&d| d > 0)
                            .unwrap_or(1),
                    ),
                }
            })
            .collect();

        results.push(AlbumReleaseResult {
            source_id: "netease".into(),
            album_id: alb_id.to_string(),
            album_title,
            album_artist,
            year,
            genre: None,
            cover_url,
            tracks,
        });
    }

    results
}

async fn search_qq_albums(keyword: &str) -> Vec<AlbumReleaseResult> {
    let payload = json!({
        "comm": { "ct": 19, "cv": 1859, "uin": 0 },
        "req_0": {
            "method": "DoSearchForQQMusicDesktop",
            "module": "music.search.SearchCgiService",
            "param": { "grp": 1, "num_per_page": 4, "page_num": 1, "query": keyword, "search_type": 8 }
        }
    });
    let Ok(search_data) = fetch_json::<Value>(
        "https://u.y.qq.com/cgi-bin/musicu.fcg",
        reqwest::Method::POST,
        &[
            ("Referer", "https://y.qq.com/"),
            ("Content-Type", "application/json"),
        ],
        Some(payload.to_string()),
        7000,
    )
    .await
    else {
        return Vec::new();
    };

    let mut albums: Vec<(String, String, String, Option<String>)> = search_data
        .pointer("/req_0/data/body/album/list")
        .and_then(|v| v.as_array())
        .map(|arr| {
            arr.iter()
                .filter_map(|a| {
                    let mid = a.get("albumMID").and_then(|v| v.as_str())?.trim().to_string();
                    if mid.is_empty() {
                        return None;
                    }
                    Some((
                        mid,
                        a.get("albumName").and_then(|v| v.as_str()).unwrap_or("").to_string(),
                        a.get("singerName")
                            .and_then(|v| v.as_str())
                            .unwrap_or("Unknown Artist")
                            .to_string(),
                        a.get("publicTime").and_then(|v| v.as_str()).map(ToString::to_string),
                    ))
                })
                .collect()
        })
        .unwrap_or_default();

    if albums.is_empty() {
        let song_payload = json!({
            "comm": { "ct": 19, "cv": 1859, "uin": 0 },
            "req_0": {
                "method": "DoSearchForQQMusicDesktop",
                "module": "music.search.SearchCgiService",
                "param": { "grp": 1, "num_per_page": 10, "page_num": 1, "query": keyword, "search_type": 0 }
            }
        });
        if let Ok(song_data) = fetch_json::<Value>(
            "https://u.y.qq.com/cgi-bin/musicu.fcg",
            reqwest::Method::POST,
            &[
                ("Referer", "https://y.qq.com/"),
                ("Content-Type", "application/json"),
            ],
            Some(song_payload.to_string()),
            7000,
        )
        .await
        {
            let mut seen = HashSet::new();
            if let Some(list) = song_data
                .pointer("/req_0/data/body/song/list")
                .and_then(|v| v.as_array())
            {
                for s in list {
                    let Some(mid) = s.pointer("/album/mid").and_then(|v| v.as_str()).map(str::trim)
                    else {
                        continue;
                    };
                    if mid.is_empty() || !seen.insert(mid.to_string()) {
                        continue;
                    }
                    let singer = s
                        .get("singer")
                        .and_then(|v| v.as_array())
                        .map(|arr| {
                            arr.iter()
                                .filter_map(|x| x.get("name").and_then(|v| v.as_str()))
                                .collect::<Vec<_>>()
                                .join(" / ")
                        })
                        .filter(|x| !x.is_empty())
                        .unwrap_or_else(|| "Unknown Artist".to_string());
                    albums.push((
                        mid.to_string(),
                        s.pointer("/album/name")
                            .and_then(|v| v.as_str())
                            .unwrap_or("")
                            .to_string(),
                        singer,
                        s.pointer("/album/time_public")
                            .and_then(|v| v.as_str())
                            .map(ToString::to_string),
                    ));
                }
            }
        }
    }

    let mut results = Vec::new();
    for (mid, album_title, album_artist, pub_time) in albums.into_iter().take(4) {
        let song_payload = json!({
            "comm": { "ct": 24, "cv": 10000 },
            "req_0": {
                "module": "music.musichallAlbum.AlbumSongList",
                "method": "GetAlbumSongList",
                "param": { "albumMid": mid, "begin": 0, "num": 60, "order": 2 }
            }
        });
        let Ok(song_data) = fetch_json::<Value>(
            "https://u.y.qq.com/cgi-bin/musicu.fcg",
            reqwest::Method::POST,
            &[
                ("Referer", "https://y.qq.com/"),
                ("Content-Type", "application/json"),
            ],
            Some(song_payload.to_string()),
            7000,
        )
        .await
        else {
            continue;
        };

        let list = song_data
            .pointer("/req_0/data/songList")
            .and_then(|v| v.as_array())
            .cloned()
            .unwrap_or_default();
        if list.is_empty() {
            continue;
        }
        let year = extract_year_prefix(pub_time.as_deref());
        let tracks: Vec<AlbumTrackEntry> = list
            .into_iter()
            .filter_map(|item| item.get("songInfo").cloned())
            .enumerate()
            .map(|(idx, s)| {
                let s_artist = s
                    .get("singer")
                    .and_then(|v| v.as_array())
                    .map(|arr| {
                        arr.iter()
                            .filter_map(|a| a.get("name").and_then(|v| v.as_str()))
                            .collect::<Vec<_>>()
                            .join(" / ")
                    })
                    .filter(|x| !x.is_empty())
                    .unwrap_or_else(|| album_artist.clone());
                AlbumTrackEntry {
                    source_track_id: s
                        .get("mid")
                        .and_then(|v| v.as_str())
                        .filter(|x| !x.is_empty())
                        .map(ToString::to_string)
                        .or_else(|| s.get("id").and_then(|v| v.as_i64()).map(|n| n.to_string()))
                        .unwrap_or_else(|| idx.to_string()),
                    title: s
                        .get("title")
                        .and_then(|v| v.as_str())
                        .or_else(|| s.get("name").and_then(|v| v.as_str()))
                        .unwrap_or("")
                        .to_string(),
                    artist: s_artist,
                    duration: s
                        .get("interval")
                        .and_then(|v| v.as_u64())
                        .filter(|&d| d > 0)
                        .map(|d| d as u32),
                    track_number: s
                        .get("index_album")
                        .and_then(|v| v.as_u64())
                        .filter(|&n| n > 0)
                        .map(|n| n as u32)
                        .unwrap_or((idx + 1) as u32),
                    disc_number: Some(
                        s.get("index_cd")
                            .and_then(|v| v.as_u64())
                            .filter(|&d| d > 0)
                            .map(|d| d as u32)
                            .unwrap_or(1),
                    ),
                }
            })
            .collect();

        results.push(AlbumReleaseResult {
            source_id: "qq".into(),
            album_id: mid.clone(),
            album_title,
            album_artist,
            year,
            genre: None,
            cover_url: Some(format!(
                "https://y.gtimg.cn/music/photo_new/T002R800x800M000{}.jpg",
                mid
            )),
            tracks,
        });
    }

    results
}

async fn search_itunes_albums(keyword: &str, country: &str) -> Vec<AlbumReleaseResult> {
    let url = format!(
        "https://itunes.apple.com/search?term={}&entity=album&country={}&limit=4",
        urlencoding::encode(keyword),
        country
    );
    let Ok(search_data) = fetch_json::<Value>(&url, reqwest::Method::GET, &[], None, 7000).await
    else {
        return Vec::new();
    };
    let collections: Vec<Value> = search_data
        .get("results")
        .and_then(|v| v.as_array())
        .map(|arr| {
            arr.iter()
                .filter(|r| r.get("collectionId").and_then(|v| v.as_i64()).is_some())
                .cloned()
                .collect()
        })
        .unwrap_or_default();

    let mut results = Vec::new();
    for col in collections.into_iter().take(2) {
        let Some(col_id) = col.get("collectionId").and_then(|v| v.as_i64()) else {
            continue;
        };
        let lookup_url = format!(
            "https://itunes.apple.com/lookup?id={}&entity=song&country={}",
            col_id, country
        );
        let Ok(lookup_data) =
            fetch_json::<Value>(&lookup_url, reqwest::Method::GET, &[], None, 7000).await
        else {
            continue;
        };
        let tracks_raw: Vec<Value> = lookup_data
            .get("results")
            .and_then(|v| v.as_array())
            .map(|arr| {
                arr.iter()
                    .filter(|r| {
                        r.get("wrapperType").and_then(|v| v.as_str()) == Some("track")
                            && r.get("kind").and_then(|v| v.as_str()) == Some("song")
                    })
                    .cloned()
                    .collect()
            })
            .unwrap_or_default();
        if tracks_raw.is_empty() {
            continue;
        }
        let album_artist = col
            .get("artistName")
            .and_then(|v| v.as_str())
            .unwrap_or("Unknown Artist")
            .to_string();
        let year = extract_year_prefix(col.get("releaseDate").and_then(|v| v.as_str()));
        let cover_url = col
            .get("artworkUrl100")
            .and_then(|v| v.as_str())
            .map(|u| u.replace("100x100bb", "800x800bb"));

        let tracks: Vec<AlbumTrackEntry> = tracks_raw
            .into_iter()
            .enumerate()
            .map(|(idx, t)| AlbumTrackEntry {
                source_track_id: t
                    .get("trackId")
                    .and_then(|v| v.as_i64())
                    .map(|n| n.to_string())
                    .unwrap_or_else(|| idx.to_string()),
                title: t
                    .get("trackName")
                    .and_then(|v| v.as_str())
                    .unwrap_or("")
                    .to_string(),
                artist: t
                    .get("artistName")
                    .and_then(|v| v.as_str())
                    .map(ToString::to_string)
                    .unwrap_or_else(|| album_artist.clone()),
                duration: t
                    .get("trackTimeMillis")
                    .and_then(|v| v.as_u64())
                    .map(|ms| (ms as f64 / 1000.0).round() as u32),
                track_number: t
                    .get("trackNumber")
                    .and_then(|v| v.as_u64())
                    .filter(|&n| n > 0)
                    .map(|n| n as u32)
                    .unwrap_or((idx + 1) as u32),
                disc_number: Some(
                    t.get("discNumber")
                        .and_then(|v| v.as_u64())
                        .filter(|&d| d > 0)
                        .map(|d| d as u32)
                        .unwrap_or(1),
                ),
            })
            .collect();

        results.push(AlbumReleaseResult {
            source_id: "itunes".into(),
            album_id: col_id.to_string(),
            album_title: col
                .get("collectionName")
                .and_then(|v| v.as_str())
                .unwrap_or("")
                .to_string(),
            album_artist,
            year,
            genre: col
                .get("primaryGenreName")
                .and_then(|v| v.as_str())
                .map(ToString::to_string),
            cover_url,
            tracks,
        });
    }

    results
}

pub fn align_album_to_local_tracks(
    local_tracks: &[TrackRecord],
    release: &AlbumReleaseResult,
    expected_album: &str,
    expected_artists: &[String],
) -> Option<AlignedAlbumMatch> {
    if local_tracks.is_empty() || release.tracks.is_empty() {
        return None;
    }

    let album_sim = bilingual_similarity(Some(expected_album), Some(&release.album_title));
    let artist_sim = if !expected_artists.is_empty() {
        expected_artists
            .iter()
            .map(|a| bilingual_similarity(Some(a), Some(&release.album_artist)))
            .fold(0.0_f64, f64::max)
    } else {
        0.5
    };

    if album_sim < 0.45 {
        return None;
    }
    if !expected_artists.is_empty() && artist_sim < 0.35 {
        return None;
    }

    let mut ordered_local: Vec<&TrackRecord> = local_tracks.iter().collect();
    ordered_local.sort_by(|a, b| {
        let da = a.original_meta.disc_number.unwrap_or(1);
        let db = b.original_meta.disc_number.unwrap_or(1);
        da.cmp(&db)
            .then_with(|| {
                let ta = a.original_meta.track_number.unwrap_or(999);
                let tb = b.original_meta.track_number.unwrap_or(999);
                ta.cmp(&tb)
            })
            .then_with(|| a.file_name.cmp(&b.file_name))
    });

    let mut candidate_pairs: Vec<(usize, usize, i32)> = Vec::new();
    for (i, local) in ordered_local.iter().enumerate() {
        let local_track_no = local.original_meta.track_number;
        let local_disc_no = local.original_meta.disc_number.unwrap_or(1);
        let local_dur = local.original_meta.duration;
        let effective_local_title = if is_placeholder_title(local.original_meta.title.as_deref()) {
            parse_title_from_file_name(&local.file_name).title
        } else {
            local.original_meta.title.as_deref().unwrap_or("").trim().to_string()
        };
        let has_meaningful_title =
            !effective_local_title.is_empty() && !is_placeholder_title(Some(&effective_local_title));

        for (r, remote) in release.tracks.iter().enumerate() {
            let remote_disc_no = remote.disc_number.unwrap_or(1);
            let title_sim = if !effective_local_title.is_empty() {
                title_similarity(Some(&effective_local_title), Some(&remote.title))
            } else {
                0.0
            };
            let track_no_matches = local_track_no == Some(remote.track_number)
                && local_disc_no == remote_disc_no;

            if has_meaningful_title && title_sim < 0.25 {
                if local_track_no.is_some() && !track_no_matches {
                    continue;
                }
                if local_track_no.is_none() && r != i {
                    continue;
                }
            }

            let mut pair_score: i32 = 0;
            if local_track_no == Some(remote.track_number) {
                pair_score += if local_disc_no == remote_disc_no { 55 } else { 35 };
            } else if local_track_no.is_none()
                && r == i
                && release.tracks.len() == ordered_local.len()
            {
                pair_score += 30;
            }

            if let (Some(ld), Some(rd)) = (local_dur, remote.duration) {
                let diff = (ld as i64 - rd as i64).abs();
                if diff <= 3 {
                    pair_score += 45;
                } else if diff <= 7 {
                    pair_score += 32;
                } else if diff <= 15 {
                    pair_score += 15;
                } else if diff > 30 {
                    pair_score -= 25;
                }
            }

            pair_score += (title_sim * 45.0).round() as i32;
            if pair_score >= 55 {
                candidate_pairs.push((i, r, pair_score));
            }
        }
    }

    candidate_pairs.sort_by(|a, b| b.2.cmp(&a.2));

    let mut matches = HashMap::new();
    let mut used_local = HashSet::new();
    let mut used_remote = HashSet::new();
    let mut total_score = 0.0;
    let mut aligned_count = 0usize;

    for (local_idx, remote_idx, pair_score) in candidate_pairs {
        if used_local.contains(&local_idx) || used_remote.contains(&remote_idx) {
            continue;
        }
        used_local.insert(local_idx);
        used_remote.insert(remote_idx);

        let local = ordered_local[local_idx];
        let remote = &release.tracks[remote_idx];
        aligned_count += 1;

        let cand_score = (album_sim * 30.0
            + artist_sim * 25.0
            + (pair_score as f64 * 0.45).min(45.0))
        .round() as i32;
        let cand_score = cand_score.clamp(70, 100);
        total_score += cand_score as f64;

        matches.insert(
            local.id.clone(),
            ScrapeCandidate {
                id: format!(
                    "{}:album:{}:{}",
                    release.source_id, release.album_id, remote.source_track_id
                ),
                source_id: release.source_id.clone(),
                source_track_id: remote.source_track_id.clone(),
                score: cand_score,
                match_reason: "整张专辑音轨对齐".into(),
                title: remote.title.clone(),
                artist: remote.artist.clone(),
                album_artist: Some(release.album_artist.clone()),
                album: Some(release.album_title.clone()),
                year: release.year,
                track_number: Some(remote.track_number),
                total_tracks: Some(release.tracks.len() as u32),
                disc_number: remote.disc_number,
                genre: release.genre.clone(),
                cover_url: release.cover_url.clone(),
                lyrics: None,
                duration: remote.duration,
            },
        );
    }

    let coverage = aligned_count as f64 / local_tracks.len() as f64;
    if aligned_count < 2 || coverage < 0.55 {
        return None;
    }

    let confidence = (album_sim * 30.0
        + artist_sim * 30.0
        + coverage * 30.0
        + (total_score / aligned_count as f64) * 0.1)
        .round() as i32;

    Some(AlignedAlbumMatch {
        release: release.clone(),
        confidence,
        matches,
    })
}

pub fn pick_best_aligned_album(
    local_tracks: &[TrackRecord],
    releases: &[AlbumReleaseResult],
    expected_album: &str,
    expected_artists: &[String],
    enabled_sources: &[String],
) -> Option<AlignedAlbumMatch> {
    let priority: HashMap<&str, usize> = enabled_sources
        .iter()
        .enumerate()
        .map(|(i, s)| (s.as_str(), i))
        .collect();

    let mut candidates: Vec<AlignedAlbumMatch> = releases
        .iter()
        .filter_map(|rel| align_album_to_local_tracks(local_tracks, rel, expected_album, expected_artists))
        .collect();
    if candidates.is_empty() {
        return None;
    }

    let is_better = |a: &AlignedAlbumMatch, b: &AlignedAlbumMatch| -> bool {
        let a_full = a.matches.len() == local_tracks.len();
        let b_full = b.matches.len() == local_tracks.len();
        if a_full != b_full {
            return a_full;
        }
        if a_full && b_full {
            let pa = priority.get(a.release.source_id.as_str()).copied().unwrap_or(99);
            let pb = priority.get(b.release.source_id.as_str()).copied().unwrap_or(99);
            if pa != pb {
                return pa < pb;
            }
            return a.confidence > b.confidence;
        }
        if a.matches.len() != b.matches.len() {
            return a.matches.len() > b.matches.len();
        }
        let diff = a.confidence - b.confidence;
        if diff.abs() > 2 {
            return diff > 0;
        }
        let pa = priority.get(a.release.source_id.as_str()).copied().unwrap_or(99);
        let pb = priority.get(b.release.source_id.as_str()).copied().unwrap_or(99);
        if pa != pb {
            return pa < pb;
        }
        diff > 0
    };

    let mut best = candidates.remove(0);
    for c in candidates {
        if is_better(&c, &best) {
            best = c;
        }
    }
    Some(best)
}

pub async fn find_best_album_tracklist_match(
    local_tracks: &[TrackRecord],
    expected_album: &str,
    expected_artists: &[String],
    enabled_sources: &[String],
) -> Option<AlignedAlbumMatch> {
    let mut keywords = Vec::new();
    let mut seen = HashSet::new();
    for art in expected_artists {
        let t = art.trim();
        if !t.is_empty() {
            let kw = format!("{} {}", t, expected_album.trim());
            if seen.insert(kw.clone()) {
                keywords.push(kw);
            }
        }
    }
    if keywords.is_empty() {
        keywords.push(expected_album.trim().to_string());
    }
    keywords.truncate(2);

    let mut all_releases = Vec::new();
    for source_id in enabled_sources {
        let mut source_releases = Vec::new();
        for kw in &keywords {
            let batch = match source_id.as_str() {
                "netease" => search_netease_albums(kw).await,
                "qq" => search_qq_albums(kw).await,
                "itunes" => search_itunes_albums(kw, "hk").await,
                _ => continue,
            };
            source_releases.extend(batch);
        }
        if source_releases.is_empty() {
            continue;
        }
        all_releases.extend(source_releases.clone());

        if let Some(best_from_source) = pick_best_aligned_album(
            local_tracks,
            &source_releases,
            expected_album,
            expected_artists,
            enabled_sources,
        ) {
            if best_from_source.matches.len() == local_tracks.len() {
                return Some(best_from_source);
            }
        }
    }

    pick_best_aligned_album(
        local_tracks,
        &all_releases,
        expected_album,
        expected_artists,
        enabled_sources,
    )
}
