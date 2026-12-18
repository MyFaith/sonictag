use axum::body::Body;
use axum::http::{header, Request, StatusCode};
use http_body_util::BodyExt;
use serde_json::{json, Value};
use sha2::{Digest, Sha256};
use sonictag_server::ai::resolve_ai_endpoint;
use sonictag_server::ai_audit::extract_lyrics_snippet;
use sonictag_server::chinese::convert_metadata_to_simplified;
use sonictag_server::create_app;
use sonictag_server::cue::{parse_cue_time, parse_single_file_cue};
use sonictag_server::models::{TrackMetadata, TrackRecord};
use sonictag_server::path_meta::{
    infer_album_from_relative_path, infer_artist_from_relative_path, parse_metadata_from_path,
    resolve_effective_query_meta,
};
use sonictag_server::scraper::album_search::{
    align_album_to_local_tracks, AlbumReleaseResult, AlbumTrackEntry,
};
use sonictag_server::scraper::base::{build_search_keyword, score_candidate, ScrapeQuery};
use sonictag_server::scraper::manager::is_mixed_or_compilation_folder;
use sonictag_server::template::render_path_template;
use std::path::Path;
use tower::ServiceExt;

fn sha256_hex(bytes: &[u8]) -> String {
    let mut h = Sha256::new();
    h.update(bytes);
    hex::encode(h.finalize())
}

async fn json_body(res: axum::response::Response) -> Value {
    let bytes = res.into_body().collect().await.unwrap().to_bytes();
    serde_json::from_slice(&bytes).unwrap_or(Value::Null)
}

#[test]
fn test_convert_metadata_to_simplified() {
    let res = convert_metadata_to_simplified(&TrackMetadata {
        title: Some("斷了的弦".into()),
        artist: Some("周杰倫".into()),
        album: Some("葉惠美".into()),
        genre: Some("華語流行音樂".into()),
        lyrics: Some("[00:01.00] 尋找周杰倫的軌跡".into()),
        ..Default::default()
    });
    assert_eq!(res.title.as_deref(), Some("断了的弦"));
    assert_eq!(res.artist.as_deref(), Some("周杰伦"));
    assert_eq!(res.album.as_deref(), Some("叶惠美"));
    assert_eq!(res.genre.as_deref(), Some("华语流行音乐"));
    assert_eq!(res.lyrics.as_deref(), Some("[00:01.00] 寻找周杰伦的轨迹"));
}

#[test]
fn test_render_path_template() {
    let nested = render_path_template(
        "{albumArtist}/{album} ({year})/{track2} - {title}",
        &TrackMetadata {
            album_artist: Some("周杰伦".into()),
            album: Some("范特西: 特别版/Live".into()),
            year: Some(2001),
            track_number: Some(3),
            title: Some("双截棍?*".into()),
            ..Default::default()
        },
        ".flac",
    );
    assert_eq!(
        nested.relative_path,
        "周杰伦/范特西_ 特别版_Live (2001)/03 - 双截棍__.flac"
    );

    let flat = render_path_template(
        "{artist} - {title}",
        &TrackMetadata {
            artist: Some("周杰伦".into()),
            title: Some("晴天".into()),
            ..Default::default()
        },
        ".mp3",
    );
    assert!(flat.folder_segments.is_empty());
    assert_eq!(flat.relative_path, "周杰伦 - 晴天.mp3");

    let single_prefix = render_path_template(
        "{albumArtist}/{album} ({year})/{discPrefix}{track2} - {title}",
        &TrackMetadata {
            album_artist: Some("周杰伦".into()),
            album: Some("范特西".into()),
            year: Some(2001),
            track_number: Some(1),
            disc_number: Some(1),
            total_discs: Some(1),
            title: Some("爱在西元前".into()),
            ..Default::default()
        },
        ".flac",
    );
    assert_eq!(
        single_prefix.relative_path,
        "周杰伦/范特西 (2001)/01 - 爱在西元前.flac"
    );

    let multi_prefix = render_path_template(
        "{albumArtist}/{album} ({year})/{discPrefix}{track2} - {title}",
        &TrackMetadata {
            album_artist: Some("陶喆".into()),
            album: Some("黑色柳丁".into()),
            year: Some(2002),
            track_number: Some(1),
            disc_number: Some(2),
            total_discs: Some(2),
            title: Some("讨厌红楼梦".into()),
            ..Default::default()
        },
        ".flac",
    );
    assert_eq!(
        multi_prefix.relative_path,
        "陶喆/黑色柳丁 (2002)/2-01 - 讨厌红楼梦.flac"
    );

    let multi_dir = render_path_template(
        "{albumArtist}/{album} ({year})/{discDir}/{track2} - {title}",
        &TrackMetadata {
            album_artist: Some("陶喆".into()),
            album: Some("黑色柳丁".into()),
            year: Some(2002),
            track_number: Some(1),
            disc_number: Some(2),
            total_discs: Some(2),
            title: Some("讨厌红楼梦".into()),
            ..Default::default()
        },
        ".flac",
    );
    assert_eq!(
        multi_dir.relative_path,
        "陶喆/黑色柳丁 (2002)/CD2/01 - 讨厌红楼梦.flac"
    );
}

#[test]
fn test_path_meta_and_ai_and_scoring() {
    let parsed = parse_metadata_from_path(
        Path::new("/music/周杰伦 - 范特西 (2001) [FLAC]/CD2/03 - 晴天.flac"),
        Path::new("/music"),
    );
    assert_eq!(parsed.title.as_deref(), Some("晴天"));
    assert_eq!(parsed.artist.as_deref(), Some("周杰伦"));
    assert_eq!(parsed.album.as_deref(), Some("范特西"));
    assert_eq!(parsed.year, Some(2001));
    assert_eq!(parsed.track_number, Some(3));
    assert_eq!(parsed.disc_number, Some(2));

    assert_eq!(
        infer_album_from_relative_path("周杰伦 - 范特西 (2001)/CD1/01.flac").as_deref(),
        Some("范特西")
    );
    assert_eq!(
        infer_artist_from_relative_path("周杰伦 - 范特西 (2001)/CD1/01.flac").as_deref(),
        Some("周杰伦")
    );

    let eff = resolve_effective_query_meta(
        "周杰伦 - 范特西/01 - 爱在西元前.flac",
        "01 - 爱在西元前.flac",
        &TrackMetadata {
            title: Some("Track 01".into()),
            artist: Some("未知艺术家".into()),
            album: Some("CD1".into()),
            ..Default::default()
        },
    );
    assert_eq!(eff.title, "爱在西元前");
    assert_eq!(eff.artist.as_deref(), Some("周杰伦"));
    assert_eq!(eff.album.as_deref(), Some("范特西"));

    assert_eq!(
        resolve_ai_endpoint("https://api.openai.com/v1", "openai").unwrap(),
        "https://api.openai.com/v1/chat/completions"
    );
    assert_eq!(
        resolve_ai_endpoint("https://api.anthropic.com", "anthropic").unwrap(),
        "https://api.anthropic.com/v1/messages"
    );
    assert_eq!(
        resolve_ai_endpoint("https://api.openai.com/v1", "openai-responses").unwrap(),
        "https://api.openai.com/v1/responses"
    );

    let snippet = extract_lyrics_snippet(
        Some("[ti:爱在西元前]\n[00:01.00] 古巴比伦王\n[00:05.00] 颁布了汉摩拉比法典"),
        6,
        220,
    );
    assert_eq!(snippet, "古巴比伦王 / 颁布了汉摩拉比法典");

    let q = ScrapeQuery {
        title: "爱在西元前".into(),
        artist: Some("周杰伦".into()),
        album: Some("范特西".into()),
        duration: Some(230),
        ..Default::default()
    };
    let (score, _) = score_candidate(&q, "愛在西元前", "周杰倫", Some("范特西"), Some(231));
    assert!(score >= 95, "expected high score, got {}", score);

    let kw = build_search_keyword(&ScrapeQuery {
        title: "晴天 (Karaoke)".into(),
        artist: Some("周杰倫".into()),
        ..Default::default()
    });
    assert!(kw.contains("伴奏"));
    assert!(kw.contains("周杰伦"));
}

#[tokio::test]
async fn test_cue_parsing() {
    assert!((parse_cue_time("03:45:37").unwrap() - (225.0 + 37.0 / 75.0)).abs() < 1e-6);

    let tmp = tempfile::tempdir().unwrap();
    let wav_path = tmp.path().join("Album.wav");
    let cue_path = tmp.path().join("Album.cue");
    tokio::fs::write(&wav_path, b"RIFF-mock").await.unwrap();
    let cue_content = r#"REM GENRE Pop
REM DATE 2001
PERFORMER "周杰伦"
TITLE "范特西"
FILE "Album.wav" WAVE
  TRACK 01 AUDIO
    TITLE "爱在西元前"
    PERFORMER "周杰伦"
    INDEX 01 00:00:00
  TRACK 02 AUDIO
    TITLE "爸我回来了"
    PERFORMER "周杰伦"
    INDEX 01 03:54:00
"#;
    tokio::fs::write(&cue_path, cue_content).await.unwrap();

    let parsed = parse_single_file_cue(&cue_path).await.unwrap();
    assert_eq!(parsed.album_title.as_deref(), Some("范特西"));
    assert_eq!(parsed.album_artist.as_deref(), Some("周杰伦"));
    assert_eq!(parsed.year, Some(2001));
    assert_eq!(parsed.tracks.len(), 2);
    assert_eq!(parsed.tracks[0].end_sec, Some(234.0));
}

#[test]
fn test_album_alignment_and_mixed_folder() {
    let mk_track = |id: &str, rel: &str, name: &str, trk: u32, dur: u32| TrackRecord {
        id: id.into(),
        source_path: format!("/src/{}", rel),
        relative_path: rel.into(),
        file_name: name.into(),
        ext: ".flac".into(),
        file_size: 1000,
        mtime_ms: 0.0,
        status: "pending_scrape".into(),
        original_meta: TrackMetadata {
            title: Some(format!("Track {:02}", trk)),
            track_number: Some(trk),
            disc_number: Some(1),
            duration: Some(dur),
            ..Default::default()
        },
        scraped_meta: None,
        matched_source: None,
        album_group_key: "dir::fantasy".into(),
        target_path: None,
        organized_at: None,
        organize_mode: None,
        last_error: None,
        candidates: vec![],
        ai_audit: None,
        created_at: String::new(),
        updated_at: String::new(),
    };

    let tracks = vec![
        mk_track("1", "Fantasy/01.flac", "01.flac", 1, 234),
        mk_track("2", "Fantasy/02.flac", "02.flac", 2, 235),
    ];
    assert!(!is_mixed_or_compilation_folder(&tracks));

    let mixed = vec![
        mk_track("1", "车载热歌合集/01.flac", "01.flac", 1, 200),
        mk_track("2", "车载热歌合集/02.flac", "02.flac", 2, 210),
    ];
    assert!(is_mixed_or_compilation_folder(&mixed));

    let release = AlbumReleaseResult {
        source_id: "netease".into(),
        album_id: "100".into(),
        album_title: "范特西".into(),
        album_artist: "周杰伦".into(),
        year: Some(2001),
        genre: Some("Pop".into()),
        cover_url: Some("https://example.com/c.jpg".into()),
        tracks: vec![
            AlbumTrackEntry {
                source_track_id: "s1".into(),
                title: "爱在西元前".into(),
                artist: "周杰伦".into(),
                duration: Some(234),
                track_number: 1,
                disc_number: Some(1),
            },
            AlbumTrackEntry {
                source_track_id: "s2".into(),
                title: "爸我回来了".into(),
                artist: "周杰伦".into(),
                duration: Some(235),
                track_number: 2,
                disc_number: Some(1),
            },
        ],
    };

    let aligned =
        align_album_to_local_tracks(&tracks, &release, "范特西", &["周杰伦".into()]).unwrap();
    assert_eq!(aligned.matches.len(), 2);
    assert_eq!(aligned.matches["1"].title, "爱在西元前");
    assert_eq!(aligned.matches["2"].title, "爸我回来了");
}

#[tokio::test]
async fn test_auth_lifecycle() {
    let (app, _) = create_app(Some(":memory:"), false).unwrap();

    // 1. Initial status: needs password setup
    let res = app
        .clone()
        .oneshot(Request::builder().uri("/api/auth/status").body(Body::empty()).unwrap())
        .await
        .unwrap();
    assert_eq!(res.status(), StatusCode::OK);
    let body = json_body(res).await;
    assert_eq!(body["needsPasswordSetup"], true);
    assert_eq!(body["authenticated"], false);

    // 2. Protected route returns 403 before setup
    let res = app
        .clone()
        .oneshot(Request::builder().uri("/api/settings").body(Body::empty()).unwrap())
        .await
        .unwrap();
    assert_eq!(res.status(), StatusCode::FORBIDDEN);

    // 3. Setup password
    let res = app
        .clone()
        .oneshot(
            Request::builder()
                .method("POST")
                .uri("/api/auth/setup")
                .header(header::CONTENT_TYPE, "application/json")
                .body(Body::from(json!({ "password": "secret123" }).to_string()))
                .unwrap(),
        )
        .await
        .unwrap();
    assert_eq!(res.status(), StatusCode::OK);
    let cookie = res
        .headers()
        .get(header::SET_COOKIE)
        .unwrap()
        .to_str()
        .unwrap()
        .split(';')
        .next()
        .unwrap()
        .to_string();

    // 4. Protected route works with cookie
    let res = app
        .clone()
        .oneshot(
            Request::builder()
                .uri("/api/settings")
                .header(header::COOKIE, &cookie)
                .body(Body::empty())
                .unwrap(),
        )
        .await
        .unwrap();
    assert_eq!(res.status(), StatusCode::OK);

    // 5. Protected route returns 401 without cookie
    let res = app
        .clone()
        .oneshot(Request::builder().uri("/api/settings").body(Body::empty()).unwrap())
        .await
        .unwrap();
    assert_eq!(res.status(), StatusCode::UNAUTHORIZED);

    // 6. Logout invalidates cookie
    let res = app
        .clone()
        .oneshot(
            Request::builder()
                .method("POST")
                .uri("/api/auth/logout")
                .header(header::COOKIE, &cookie)
                .body(Body::empty())
                .unwrap(),
        )
        .await
        .unwrap();
    assert_eq!(res.status(), StatusCode::OK);

    let res = app
        .clone()
        .oneshot(
            Request::builder()
                .uri("/api/settings")
                .header(header::COOKIE, &cookie)
                .body(Body::empty())
                .unwrap(),
        )
        .await
        .unwrap();
    assert_eq!(res.status(), StatusCode::UNAUTHORIZED);

    // 7. Login succeeds with correct password
    let res = app
        .clone()
        .oneshot(
            Request::builder()
                .method("POST")
                .uri("/api/auth/login")
                .header(header::CONTENT_TYPE, "application/json")
                .body(Body::from(json!({ "password": "secret123" }).to_string()))
                .unwrap(),
        )
        .await
        .unwrap();
    assert_eq!(res.status(), StatusCode::OK);
}

#[tokio::test]
async fn test_scan_metadata_hardlink_reorganize_and_undo_workflow() {
    let tmp = tempfile::tempdir().unwrap();
    let source_dir = tmp.path().join("source");
    let target_dir = tmp.path().join("target");
    tokio::fs::create_dir_all(source_dir.join("Fantasy")).await.unwrap();
    tokio::fs::create_dir_all(&target_dir).await.unwrap();

    let file1 = source_dir.join("Fantasy").join("01 - 爱在西元前.flac");
    let file1_bytes = b"fLaC-mock-audio-content-track-1-for-pt-seeding-check";
    tokio::fs::write(&file1, file1_bytes).await.unwrap();
    let original_hash = sha256_hex(file1_bytes);

    let (app, _) = create_app(Some(":memory:"), true).unwrap();

    // 1. Save settings
    let res = app
        .clone()
        .oneshot(
            Request::builder()
                .method("PUT")
                .uri("/api/settings")
                .header(header::CONTENT_TYPE, "application/json")
                .body(Body::from(
                    json!({
                        "sourceDir": source_dir.to_string_lossy(),
                        "targetDir": target_dir.to_string_lossy(),
                        "organizeMode": "hardlink",
                        "metadataWriteMode": "sidecar",
                        "hardlinkPtSafe": true,
                        "hardlinkWriteSidecar": true,
                        "pathTemplate": "{albumArtist}/{album} ({year})/{track2} - {title}",
                    })
                    .to_string(),
                ))
                .unwrap(),
        )
        .await
        .unwrap();
    assert_eq!(res.status(), StatusCode::OK);

    // 2. First incremental scan
    let res = app
        .clone()
        .oneshot(
            Request::builder()
                .method("POST")
                .uri("/api/tracks/scan")
                .body(Body::empty())
                .unwrap(),
        )
        .await
        .unwrap();
    assert_eq!(res.status(), StatusCode::OK);
    let body = json_body(res).await;
    assert_eq!(body["result"]["totalFound"], 1);
    assert_eq!(body["result"]["addedOrUpdated"], 1);
    assert_eq!(body["stats"]["pendingScrape"], 1);

    // 3. Second scan skips unchanged
    let res = app
        .clone()
        .oneshot(
            Request::builder()
                .method("POST")
                .uri("/api/tracks/scan")
                .body(Body::empty())
                .unwrap(),
        )
        .await
        .unwrap();
    let body = json_body(res).await;
    assert_eq!(body["result"]["skippedUnchanged"], 1);
    assert_eq!(body["result"]["addedOrUpdated"], 0);

    // 4. List tracks & verify unscraped cannot be organized
    let res = app
        .clone()
        .oneshot(Request::builder().uri("/api/tracks").body(Body::empty()).unwrap())
        .await
        .unwrap();
    let body = json_body(res).await;
    let track_id = body["tracks"][0]["id"].as_str().unwrap().to_string();

    let res = app
        .clone()
        .oneshot(
            Request::builder()
                .method("POST")
                .uri(format!("/api/tracks/{}/organize", track_id))
                .body(Body::empty())
                .unwrap(),
        )
        .await
        .unwrap();
    assert_eq!(res.status(), StatusCode::BAD_REQUEST);

    // 5. Patch metadata
    let res = app
        .clone()
        .oneshot(
            Request::builder()
                .method("PATCH")
                .uri(format!("/api/tracks/{}/metadata", track_id))
                .header(header::CONTENT_TYPE, "application/json")
                .body(Body::from(
                    json!({
                        "title": "爱在西元前",
                        "artist": "周杰伦",
                        "albumArtist": "周杰伦",
                        "album": "范特西",
                        "year": 2001,
                        "trackNumber": 1,
                        "lyrics": "[00:00.00] 古巴比伦王颁布了汉摩拉比法典",
                    })
                    .to_string(),
                ))
                .unwrap(),
        )
        .await
        .unwrap();
    assert_eq!(res.status(), StatusCode::OK);
    let body = json_body(res).await;
    assert_eq!(body["track"]["status"], "pending_organize");

    // 6. Organize in hardlink PT-safe mode
    let res = app
        .clone()
        .oneshot(
            Request::builder()
                .method("POST")
                .uri(format!("/api/tracks/{}/organize", track_id))
                .body(Body::empty())
                .unwrap(),
        )
        .await
        .unwrap();
    assert_eq!(res.status(), StatusCode::OK);
    let body = json_body(res).await;
    assert_eq!(body["track"]["status"], "organized");
    let target_path = body["track"]["targetPath"].as_str().unwrap().to_string();
    assert!(target_path.ends_with("周杰伦/范特西 (2001)/01 - 爱在西元前.flac"));

    // Verify source file bytes untouched
    let after_bytes = tokio::fs::read(&file1).await.unwrap();
    assert_eq!(sha256_hex(&after_bytes), original_hash);

    // Verify sidecars
    let track_dir = Path::new(&target_path).parent().unwrap();
    let lrc = tokio::fs::read_to_string(track_dir.join("01 - 爱在西元前.lrc"))
        .await
        .unwrap();
    assert!(lrc.contains("汉摩拉比法典"));
    let nfo = tokio::fs::read_to_string(track_dir.join("01 - 爱在西元前.nfo"))
        .await
        .unwrap();
    assert!(nfo.contains("<album>范特西</album>"));

    // 7. Re-organize after metadata change cleans old target
    let res = app
        .clone()
        .oneshot(
            Request::builder()
                .method("PATCH")
                .uri(format!("/api/tracks/{}/metadata", track_id))
                .header(header::CONTENT_TYPE, "application/json")
                .body(Body::from(
                    json!({ "title": "双截棍", "album": "范特西重制版" }).to_string(),
                ))
                .unwrap(),
        )
        .await
        .unwrap();
    assert_eq!(res.status(), StatusCode::OK);

    let res = app
        .clone()
        .oneshot(
            Request::builder()
                .method("POST")
                .uri(format!("/api/tracks/{}/organize", track_id))
                .body(Body::empty())
                .unwrap(),
        )
        .await
        .unwrap();
    assert_eq!(res.status(), StatusCode::OK);
    let body = json_body(res).await;
    let new_target = body["track"]["targetPath"].as_str().unwrap().to_string();
    assert_ne!(new_target, target_path);
    assert!(!Path::new(&target_path).exists());
    assert!(Path::new(&new_target).exists());

    // 8. Undo organize
    let res = app
        .clone()
        .oneshot(
            Request::builder()
                .method("POST")
                .uri(format!("/api/tracks/{}/undo-organize", track_id))
                .body(Body::empty())
                .unwrap(),
        )
        .await
        .unwrap();
    assert_eq!(res.status(), StatusCode::OK);
    let body = json_body(res).await;
    assert_eq!(body["track"]["status"], "pending_organize");
    assert!(body["track"]["targetPath"].is_null());
    assert!(!Path::new(&new_target).exists());
    assert!(file1.exists());
}
