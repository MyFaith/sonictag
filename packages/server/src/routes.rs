use axum::extract::{Path as AxumPath, Query, Request, State};
use axum::http::{header, HeaderMap, StatusCode};
use axum::middleware::{self, Next};
use axum::response::sse::{Event as SseEvent, KeepAlive, Sse};
use axum::response::{IntoResponse, Response};
use axum::routing::{get, patch, post};
use axum::{Json, Router};
use chrono::Utc;
use futures::stream::{self, Stream};
use serde::Deserialize;
use serde_json::{json, Value};
use std::convert::Infallible;
use std::path::PathBuf;
use std::time::Duration;
use tokio_stream::wrappers::BroadcastStream;
use tokio_stream::StreamExt;
use tower_http::cors::CorsLayer;
use tower_http::services::{ServeDir, ServeFile};

use crate::ai::test_ai_connection;
use crate::ai_audit::{
    audit_batch_tracks, audit_single_track, compute_changed_tag_fields,
    compute_track_audit_snapshot_hash, resolve_target_display_path,
};
use crate::auth::{
    check_login_rate_limit, clear_login_failures, clear_session_cookie, get_auth_status,
    hash_password, is_request_authenticated, issue_session_cookie, record_login_failure,
    validate_password_strength, verify_password,
};
use crate::automation::AutomationManager;
use crate::db::{AppDatabase, TrackListFilters};
use crate::env_check::run_environment_checks;
use crate::events::{EventHub, SseMessage};
use crate::models::{
    AiSettings, AuditTrackItem, DirectoryEntry, StoredAuthConfig, TrackMetadata,
};
use crate::organizer::{
    organize_batch_tracks, organize_single_track, undo_organize_batch_tracks, undo_organize_track,
};
use crate::scanner::run_incremental_scan;
use crate::scraper::manager::{
    apply_track_candidate, scrape_batch_tracks, scrape_single_track, update_track_metadata_manual,
    QueryOverride, ScrapeTrackOptions,
};
use crate::template::render_path_template;
use crate::version::get_current_version;

#[derive(Clone)]
pub struct AppState {
    pub db: AppDatabase,
    pub events: EventHub,
    pub automation: AutomationManager,
    pub disable_auth: bool,
}

const PUBLIC_API_PATHS: &[&str] = &[
    "/api/health",
    "/api/version",
    "/api/auth/status",
    "/api/auth/setup",
    "/api/auth/login",
    "/api/auth/logout",
];

fn extract_client_ip(headers: &HeaderMap) -> String {
    if let Some(xff) = headers.get("x-forwarded-for").and_then(|v| v.to_str().ok()) {
        if let Some(first) = xff.split(',').next().map(str::trim) {
            if !first.is_empty() {
                return first.to_string();
            }
        }
    }
    if let Some(xri) = headers.get("x-real-ip").and_then(|v| v.to_str().ok()) {
        if !xri.trim().is_empty() {
            return xri.trim().to_string();
        }
    }
    "127.0.0.1".to_string()
}

async fn auth_middleware(State(state): State<AppState>, req: Request, next: Next) -> Response {
    if state.disable_auth {
        return next.run(req).await;
    }

    let path = req.uri().path();
    if !path.starts_with("/api/") || PUBLIC_API_PATHS.contains(&path) {
        return next.run(req).await;
    }

    if state.db.get_auth_config().is_none() {
        return (
            StatusCode::FORBIDDEN,
            Json(json!({
                "error": "尚未设置访问密码，请先设置密码",
                "code": "PASSWORD_SETUP_REQUIRED",
            })),
        )
            .into_response();
    }

    if !is_request_authenticated(&state.db, req.headers()) {
        return (
            StatusCode::UNAUTHORIZED,
            Json(json!({
                "error": "请先登录",
                "code": "UNAUTHORIZED",
            })),
        )
            .into_response();
    }

    next.run(req).await
}

fn find_web_dist() -> Option<PathBuf> {
    let candidates = [
        PathBuf::from("packages/web/dist"),
        PathBuf::from("../web/dist"),
        PathBuf::from("/app/packages/web/dist"),
    ];
    for c in candidates {
        if c.join("index.html").exists() {
            return Some(c);
        }
    }
    None
}

pub fn build_router(state: AppState) -> Router {
    let api = Router::new()
        // Health & Version & Env
        .route("/api/health", get(health_handler))
        .route("/api/version", get(version_handler))
        .route("/api/environment", get(environment_handler))
        // Auth
        .route("/api/auth/status", get(auth_status_handler))
        .route("/api/auth/setup", post(auth_setup_handler))
        .route("/api/auth/login", post(auth_login_handler))
        .route("/api/auth/logout", post(auth_logout_handler))
        .route("/api/auth/change-password", post(auth_change_password_handler))
        // Settings & FS & Tasks & Automation
        .route("/api/settings", get(get_settings_handler).put(put_settings_handler))
        .route("/api/settings/ai/test", post(test_ai_handler))
        .route("/api/settings/preview-template", post(preview_template_handler))
        .route("/api/automation/status", get(automation_status_handler))
        .route("/api/automation/run-now", post(automation_run_now_handler))
        .route("/api/fs/browse", get(fs_browse_handler))
        .route("/api/tasks", get(list_tasks_handler).delete(clear_tasks_handler))
        .route("/api/tasks/active", get(active_tasks_handler))
        // SSE
        .route("/api/events", get(sse_events_handler))
        // Tracks & Audit
        .route("/api/tracks", get(list_tracks_handler))
        .route("/api/tracks/scan", post(scan_tracks_handler))
        .route("/api/tracks/scrape-all", post(scrape_all_handler))
        .route("/api/tracks/organize-all", post(organize_all_handler))
        .route("/api/tracks/undo-organize-all", post(undo_organize_all_handler))
        .route("/api/tracks/{id}", get(get_track_handler))
        .route("/api/tracks/{id}/scrape", post(scrape_single_handler))
        .route("/api/tracks/{id}/apply-candidate", post(apply_candidate_handler))
        .route("/api/tracks/{id}/metadata", patch(patch_metadata_handler))
        .route("/api/tracks/{id}/organize", post(organize_single_handler))
        .route("/api/tracks/{id}/undo-organize", post(undo_organize_single_handler))
        .route("/api/tracks/{id}/audit", post(audit_single_handler))
        .route("/api/audit/tracks", get(list_audit_tracks_handler))
        .route("/api/audit/check", post(audit_batch_handler))
        .layer(middleware::from_fn_with_state(state.clone(), auth_middleware))
        .with_state(state);

    let mut router = api;
    if let Some(web_dist) = find_web_dist() {
        let index_file = web_dist.join("index.html");
        let serve_dir = ServeDir::new(web_dist).not_found_service(ServeFile::new(index_file));
        router = router.fallback_service(serve_dir);
    }

    router.layer(CorsLayer::very_permissive())
}

// ---- Handlers ----

async fn health_handler() -> Json<Value> {
    Json(json!({
        "status": "ok",
        "service": "sonictag",
        "timestamp": Utc::now().to_rfc3339(),
    }))
}

async fn version_handler() -> Json<Value> {
    Json(json!({ "version": get_current_version() }))
}

async fn environment_handler() -> Json<Value> {
    let environment = run_environment_checks().await;
    Json(json!({ "environment": environment }))
}

// ---- Auth Handlers ----

async fn auth_status_handler(State(state): State<AppState>, headers: HeaderMap) -> Json<Value> {
    let status = get_auth_status(&state.db, &headers);
    Json(serde_json::to_value(status).unwrap())
}

#[derive(Deserialize)]
struct PasswordBody {
    password: Option<String>,
}

async fn auth_setup_handler(
    State(state): State<AppState>,
    headers: HeaderMap,
    Json(body): Json<PasswordBody>,
) -> Response {
    if state.db.get_auth_config().is_some() {
        return (
            StatusCode::BAD_REQUEST,
            Json(json!({ "error": "访问密码已设置，请使用登录或修改密码功能" })),
        )
            .into_response();
    }

    let password = body.password.unwrap_or_default();
    if let Some(err) = validate_password_strength(&password) {
        return (StatusCode::BAD_REQUEST, Json(json!({ "error": err }))).into_response();
    }

    let (hash, salt) = hash_password(&password, None);
    let updated_at = Utc::now().to_rfc3339();
    state.db.save_auth_config(&StoredAuthConfig {
        password_hash: hash,
        password_salt: salt,
        updated_at: updated_at.clone(),
    });
    state.db.clear_all_auth_sessions();
    let cookie = issue_session_cookie(&state.db, &headers);

    let mut resp = Json(json!({
        "needsPasswordSetup": false,
        "authenticated": true,
        "passwordUpdatedAt": updated_at,
    }))
    .into_response();
    resp.headers_mut().insert(header::SET_COOKIE, cookie);
    resp
}

async fn auth_login_handler(
    State(state): State<AppState>,
    headers: HeaderMap,
    Json(body): Json<PasswordBody>,
) -> Response {
    let Some(cfg) = state.db.get_auth_config() else {
        return (
            StatusCode::FORBIDDEN,
            Json(json!({
                "error": "尚未设置访问密码，请先设置密码",
                "code": "PASSWORD_SETUP_REQUIRED",
            })),
        )
            .into_response();
    };

    let ip = extract_client_ip(&headers);
    if let Err(retry_secs) = check_login_rate_limit(&ip) {
        let mins = (retry_secs + 59) / 60;
        return (
            StatusCode::TOO_MANY_REQUESTS,
            Json(json!({
                "error": format!("登录失败次数过多，请在 {} 分钟后重试", mins.max(1)),
            })),
        )
            .into_response();
    }

    let password = body.password.unwrap_or_default();
    if password.is_empty() || !verify_password(&password, &cfg.password_hash, &cfg.password_salt) {
        record_login_failure(&ip);
        return (
            StatusCode::UNAUTHORIZED,
            Json(json!({ "error": "密码不正确，请重新输入" })),
        )
            .into_response();
    }

    clear_login_failures(&ip);
    let cookie = issue_session_cookie(&state.db, &headers);

    let mut resp = Json(json!({
        "needsPasswordSetup": false,
        "authenticated": true,
        "passwordUpdatedAt": cfg.updated_at,
    }))
    .into_response();
    resp.headers_mut().insert(header::SET_COOKIE, cookie);
    resp
}

async fn auth_logout_handler(State(state): State<AppState>, headers: HeaderMap) -> Response {
    let cookie = clear_session_cookie(&state.db, &headers);
    let cfg = state.db.get_auth_config();
    let mut resp = Json(json!({
        "needsPasswordSetup": cfg.is_none(),
        "authenticated": false,
        "passwordUpdatedAt": cfg.map(|c| c.updated_at),
    }))
    .into_response();
    resp.headers_mut().insert(header::SET_COOKIE, cookie);
    resp
}

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct ChangePasswordBody {
    current_password: Option<String>,
    new_password: Option<String>,
}

async fn auth_change_password_handler(
    State(state): State<AppState>,
    headers: HeaderMap,
    Json(body): Json<ChangePasswordBody>,
) -> Response {
    let Some(cfg) = state.db.get_auth_config() else {
        return (
            StatusCode::FORBIDDEN,
            Json(json!({
                "error": "尚未设置访问密码，请先完成首次密码设置",
                "code": "PASSWORD_SETUP_REQUIRED",
            })),
        )
            .into_response();
    };

    if !state.disable_auth && !is_request_authenticated(&state.db, &headers) {
        return (
            StatusCode::UNAUTHORIZED,
            Json(json!({
                "error": "登录状态已失效，请重新登录",
                "code": "UNAUTHORIZED",
            })),
        )
            .into_response();
    }

    let current = body.current_password.unwrap_or_default();
    let new_pw = body.new_password.unwrap_or_default();

    if current.is_empty() || !verify_password(&current, &cfg.password_hash, &cfg.password_salt) {
        return (
            StatusCode::BAD_REQUEST,
            Json(json!({ "error": "当前密码不正确" })),
        )
            .into_response();
    }
    if let Some(err) = validate_password_strength(&new_pw) {
        return (StatusCode::BAD_REQUEST, Json(json!({ "error": err }))).into_response();
    }
    if current == new_pw {
        return (
            StatusCode::BAD_REQUEST,
            Json(json!({ "error": "新密码不能与当前密码相同" })),
        )
            .into_response();
    }

    let (hash, salt) = hash_password(&new_pw, None);
    let updated_at = Utc::now().to_rfc3339();
    state.db.save_auth_config(&StoredAuthConfig {
        password_hash: hash,
        password_salt: salt,
        updated_at: updated_at.clone(),
    });
    state.db.clear_all_auth_sessions();
    let cookie = issue_session_cookie(&state.db, &headers);

    let mut resp = Json(json!({
        "needsPasswordSetup": false,
        "authenticated": true,
        "passwordUpdatedAt": updated_at,
    }))
    .into_response();
    resp.headers_mut().insert(header::SET_COOKIE, cookie);
    resp
}

// ---- Settings / Automation / FS / Tasks ----

async fn get_settings_handler(State(state): State<AppState>) -> Json<Value> {
    Json(json!({ "settings": state.db.get_settings() }))
}

async fn put_settings_handler(
    State(state): State<AppState>,
    Json(body): Json<Value>,
) -> Json<Value> {
    let updated = state.db.save_settings(&body);
    state.automation.reload();
    Json(json!({
        "settings": updated,
        "automationStatus": state.automation.get_status(),
    }))
}

async fn test_ai_handler(State(state): State<AppState>, Json(body): Json<Value>) -> Response {
    let current = state.db.get_settings().ai;
    let mut merged = serde_json::to_value(&current).unwrap_or_else(|_| json!({}));
    if let (Some(base_obj), Some(patch_obj)) = (merged.as_object_mut(), body.as_object()) {
        for (k, v) in patch_obj {
            base_obj.insert(k.clone(), v.clone());
        }
        base_obj.insert("enabled".into(), Value::Bool(true));
    }
    let ai_cfg: AiSettings = serde_json::from_value(merged).unwrap_or(current);
    match test_ai_connection(&ai_cfg).await {
        Ok((endpoint, reply)) => Json(json!({
            "ok": true,
            "endpoint": endpoint,
            "reply": reply,
        }))
        .into_response(),
        Err(err) => (
            StatusCode::BAD_REQUEST,
            Json(json!({
                "ok": false,
                "error": err.to_string(),
            })),
        )
            .into_response(),
    }
}

async fn automation_status_handler(State(state): State<AppState>) -> Json<Value> {
    Json(json!({ "status": state.automation.get_status() }))
}

async fn automation_run_now_handler(State(state): State<AppState>) -> Response {
    let settings = state.db.get_settings();
    if !settings.automation.enabled {
        return (
            StatusCode::BAD_REQUEST,
            Json(json!({ "error": "请先开启并保存自动化总开关" })),
        )
            .into_response();
    }
    let status = state.automation.run_now().await;
    Json(json!({
        "status": status,
        "stats": state.db.get_library_stats(),
    }))
    .into_response()
}

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct PreviewTemplateBody {
    path_template: Option<String>,
    folder_template: Option<String>,
    file_template: Option<String>,
    sample_meta: Option<TrackMetadata>,
    ext: Option<String>,
}

async fn preview_template_handler(
    State(state): State<AppState>,
    Json(body): Json<PreviewTemplateBody>,
) -> Json<Value> {
    let current = state.db.get_settings();
    let template = body.path_template.unwrap_or_else(|| {
        let parts: Vec<&str> = [
            body.folder_template.as_deref().unwrap_or(""),
            body.file_template.as_deref().unwrap_or(""),
        ]
        .into_iter()
        .filter(|s| !s.is_empty())
        .collect();
        if parts.is_empty() {
            current.path_template
        } else {
            parts.join("/")
        }
    });
    let sample = body.sample_meta.unwrap_or_else(|| TrackMetadata {
        title: Some("爱在西元前".into()),
        artist: Some("周杰伦".into()),
        album_artist: Some("周杰伦".into()),
        album: Some("范特西".into()),
        year: Some(2001),
        track_number: Some(1),
        total_tracks: Some(10),
        disc_number: Some(1),
        genre: Some("Pop".into()),
        ..Default::default()
    });
    let ext = body.ext.unwrap_or_else(|| ".flac".into());
    let rendered = render_path_template(&template, &sample, &ext);
    Json(json!({ "preview": rendered }))
}

#[derive(Deserialize)]
struct FsBrowseQuery {
    dir: Option<String>,
}

async fn fs_browse_handler(Query(q): Query<FsBrowseQuery>) -> Response {
    let requested = q
        .dir
        .as_deref()
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .map(PathBuf::from)
        .unwrap_or_else(|| dirs::home_dir().unwrap_or_else(|| PathBuf::from("/")));

    let resolved = std::fs::canonicalize(&requested).unwrap_or(requested);
    match tokio::fs::metadata(&resolved).await {
        Ok(meta) if meta.is_dir() => {}
        Ok(_) => {
            return (
                StatusCode::BAD_REQUEST,
                Json(json!({ "error": "不是有效的目录路径" })),
            )
                .into_response();
        }
        Err(e) => {
            return (
                StatusCode::BAD_REQUEST,
                Json(json!({ "error": e.to_string() })),
            )
                .into_response();
        }
    }

    let mut entries: Vec<DirectoryEntry> = Vec::new();
    match tokio::fs::read_dir(&resolved).await {
        Ok(mut rd) => {
            while let Ok(Some(entry)) = rd.next_entry().await {
                let name = entry.file_name().to_string_lossy().into_owned();
                if name.starts_with('.') {
                    continue;
                }
                if let Ok(ft) = entry.file_type().await {
                    if ft.is_dir() {
                        entries.push(DirectoryEntry {
                            name,
                            path: entry.path().to_string_lossy().into_owned(),
                            is_directory: true,
                        });
                    }
                }
            }
        }
        Err(e) => {
            return (
                StatusCode::BAD_REQUEST,
                Json(json!({ "error": e.to_string() })),
            )
                .into_response();
        }
    }

    entries.sort_by(|a, b| a.name.to_lowercase().cmp(&b.name.to_lowercase()));
    let parent = resolved
        .parent()
        .filter(|p| *p != resolved.as_path())
        .map(|p| p.to_string_lossy().into_owned());

    Json(json!({
        "current": resolved.to_string_lossy(),
        "parent": parent,
        "entries": entries,
    }))
    .into_response()
}

async fn list_tasks_handler(State(state): State<AppState>) -> Json<Value> {
    Json(json!({ "tasks": state.db.list_task_history(50) }))
}

async fn clear_tasks_handler(State(state): State<AppState>) -> Json<Value> {
    let cleared = state.db.clear_task_history();
    Json(json!({
        "cleared": cleared,
        "tasks": state.db.list_task_history(50),
    }))
}

async fn active_tasks_handler(State(state): State<AppState>) -> Json<Value> {
    Json(json!({ "activeTasks": state.events.list_active_tasks() }))
}

// ---- SSE Events ----

async fn sse_events_handler(
    State(state): State<AppState>,
) -> Sse<impl Stream<Item = Result<SseEvent, Infallible>>> {
    let initial_connected = SseEvent::default()
        .event("connected")
        .data(json!({ "ok": true }).to_string());
    let initial_tasks = SseEvent::default().event("active-tasks").data(
        serde_json::to_string(&state.events.list_active_tasks()).unwrap_or_else(|_| "[]".into()),
    );

    let initial = stream::iter(vec![Ok(initial_connected), Ok(initial_tasks)]);
    let rx = state.events.subscribe();
    let updates = BroadcastStream::new(rx).filter_map(|msg| match msg {
        Ok(SseMessage::Progress(evt)) => {
            let data = serde_json::to_string(&evt).unwrap_or_else(|_| "{}".into());
            Some(Ok(SseEvent::default().event("progress").data(data)))
        }
        Ok(SseMessage::ActiveTasks(list)) => {
            let data = serde_json::to_string(&list).unwrap_or_else(|_| "[]".into());
            Some(Ok(SseEvent::default().event("active-tasks").data(data)))
        }
        Err(_) => None,
    });

    Sse::new(initial.chain(updates))
        .keep_alive(KeepAlive::new().interval(Duration::from_secs(20)).text("keepalive"))
}

// ---- Track & Audit Handlers ----

#[derive(Deserialize)]
struct ListTracksQuery {
    status: Option<String>,
    search: Option<String>,
    source: Option<String>,
}

async fn list_tracks_handler(
    State(state): State<AppState>,
    Query(q): Query<ListTracksQuery>,
) -> Json<Value> {
    let tracks = state.db.list_tracks(&TrackListFilters {
        status: q.status,
        search: q.search,
        source: q.source,
    });
    let stats = state.db.get_library_stats();
    Json(json!({ "tracks": tracks, "stats": stats }))
}

async fn get_track_handler(
    State(state): State<AppState>,
    AxumPath(id): AxumPath<String>,
) -> Response {
    match state.db.get_track_by_id(&id) {
        Some(track) => Json(json!({ "track": track })).into_response(),
        None => (
            StatusCode::NOT_FOUND,
            Json(json!({ "error": "Track not found" })),
        )
            .into_response(),
    }
}

async fn scan_tracks_handler(State(state): State<AppState>) -> Response {
    match run_incremental_scan(&state.db, &state.events).await {
        Ok(result) => Json(json!({
            "result": result,
            "stats": state.db.get_library_stats(),
        }))
        .into_response(),
        Err(err) => (
            StatusCode::BAD_REQUEST,
            Json(json!({ "error": err.to_string() })),
        )
            .into_response(),
    }
}

#[derive(Deserialize, Default)]
#[serde(rename_all = "camelCase")]
struct ScrapeSingleBody {
    preferred_source: Option<String>,
    query_override: Option<QueryOverrideBody>,
    collect_all_candidates: Option<bool>,
}

#[derive(Deserialize)]
struct QueryOverrideBody {
    title: Option<String>,
    artist: Option<String>,
    album: Option<String>,
}

async fn scrape_single_handler(
    State(state): State<AppState>,
    AxumPath(id): AxumPath<String>,
    body: Option<Json<ScrapeSingleBody>>,
) -> Response {
    let payload = body.map(|b| b.0).unwrap_or_default();
    let opts = ScrapeTrackOptions {
        preferred_source: payload.preferred_source,
        query_override: payload.query_override.map(|o| QueryOverride {
            title: o.title,
            artist: o.artist,
            album: o.album,
        }),
        collect_all_candidates: payload.collect_all_candidates.unwrap_or(true),
        ..Default::default()
    };

    match scrape_single_track(&state.db, &state.events, &id, opts).await {
        Ok(track) => Json(json!({
            "track": track,
            "stats": state.db.get_library_stats(),
        }))
        .into_response(),
        Err(err) => (
            StatusCode::BAD_REQUEST,
            Json(json!({ "error": err.to_string() })),
        )
            .into_response(),
    }
}

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct ApplyCandidateBody {
    candidate_id: String,
}

async fn apply_candidate_handler(
    State(state): State<AppState>,
    AxumPath(id): AxumPath<String>,
    Json(body): Json<ApplyCandidateBody>,
) -> Response {
    match apply_track_candidate(&state.db, &id, &body.candidate_id).await {
        Ok(track) => Json(json!({
            "track": track,
            "stats": state.db.get_library_stats(),
        }))
        .into_response(),
        Err(err) => (
            StatusCode::BAD_REQUEST,
            Json(json!({ "error": err.to_string() })),
        )
            .into_response(),
    }
}

async fn patch_metadata_handler(
    State(state): State<AppState>,
    AxumPath(id): AxumPath<String>,
    Json(body): Json<TrackMetadata>,
) -> Response {
    match update_track_metadata_manual(&state.db, &id, body) {
        Ok(track) => Json(json!({
            "track": track,
            "stats": state.db.get_library_stats(),
        }))
        .into_response(),
        Err(err) => (
            StatusCode::BAD_REQUEST,
            Json(json!({ "error": err.to_string() })),
        )
            .into_response(),
    }
}

#[derive(Deserialize, Default)]
#[serde(rename_all = "camelCase")]
struct TrackIdsBody {
    track_ids: Option<Vec<String>>,
}

async fn scrape_all_handler(
    State(state): State<AppState>,
    body: Option<Json<TrackIdsBody>>,
) -> Json<Value> {
    let ids = body.and_then(|b| b.0.track_ids);
    let db = state.db.clone();
    let events = state.events.clone();
    tokio::spawn(async move {
        if let Err(err) = scrape_batch_tracks(&db, &events, ids).await {
            eprintln!("[SonicTag] Background scrapeBatchTracks failed: {}", err);
        }
    });
    Json(json!({
        "queued": true,
        "stats": state.db.get_library_stats(),
    }))
}

async fn organize_single_handler(
    State(state): State<AppState>,
    AxumPath(id): AxumPath<String>,
) -> Response {
    match organize_single_track(&state.db, &state.events, &id, false, None).await {
        Ok(track) => Json(json!({
            "track": track,
            "stats": state.db.get_library_stats(),
        }))
        .into_response(),
        Err(err) => (
            StatusCode::BAD_REQUEST,
            Json(json!({ "error": err.to_string() })),
        )
            .into_response(),
    }
}

async fn undo_organize_single_handler(
    State(state): State<AppState>,
    AxumPath(id): AxumPath<String>,
) -> Response {
    match undo_organize_track(&state.db, &state.events, &id).await {
        Ok(track) => Json(json!({
            "track": track,
            "stats": state.db.get_library_stats(),
        }))
        .into_response(),
        Err(err) => (
            StatusCode::BAD_REQUEST,
            Json(json!({ "error": err.to_string() })),
        )
            .into_response(),
    }
}

async fn organize_all_handler(
    State(state): State<AppState>,
    body: Option<Json<TrackIdsBody>>,
) -> Json<Value> {
    let ids = body.and_then(|b| b.0.track_ids);
    let db = state.db.clone();
    let events = state.events.clone();
    tokio::spawn(async move {
        if let Err(err) = organize_batch_tracks(&db, &events, ids).await {
            eprintln!("[SonicTag] Background organizeBatchTracks failed: {}", err);
        }
    });
    Json(json!({
        "queued": true,
        "stats": state.db.get_library_stats(),
    }))
}

async fn undo_organize_all_handler(
    State(state): State<AppState>,
    body: Option<Json<TrackIdsBody>>,
) -> Json<Value> {
    let ids = body.and_then(|b| b.0.track_ids);
    let db = state.db.clone();
    let events = state.events.clone();
    tokio::spawn(async move {
        if let Err(err) = undo_organize_batch_tracks(&db, &events, ids).await {
            eprintln!("[SonicTag] Background undoOrganizeBatchTracks failed: {}", err);
        }
    });
    Json(json!({
        "queued": true,
        "stats": state.db.get_library_stats(),
    }))
}

#[derive(Deserialize)]
struct AuditSearchQuery {
    search: Option<String>,
}

async fn list_audit_tracks_handler(
    State(state): State<AppState>,
    Query(q): Query<AuditSearchQuery>,
) -> Json<Value> {
    let settings = state.db.get_settings();
    let tracks = state.db.list_tracks(&TrackListFilters {
        search: q.search,
        ..Default::default()
    });
    let items: Vec<AuditTrackItem> = tracks
        .into_iter()
        .map(|t| {
            let target_relative_path = resolve_target_display_path(&t, &settings);
            let current_snapshot_hash = compute_track_audit_snapshot_hash(&t, &settings);
            let is_audit_stale = t
                .ai_audit
                .as_ref()
                .map(|a| a.snapshot_hash != current_snapshot_hash)
                .unwrap_or(false);
            let changed_tag_fields = compute_changed_tag_fields(&t, &settings);
            AuditTrackItem {
                track: t,
                target_relative_path,
                current_snapshot_hash,
                is_audit_stale,
                changed_tag_fields,
            }
        })
        .collect();
    Json(json!({
        "tracks": items,
        "stats": state.db.get_library_stats(),
    }))
}

async fn audit_single_handler(
    State(state): State<AppState>,
    AxumPath(id): AxumPath<String>,
) -> Response {
    match audit_single_track(&state.db, &id).await {
        Ok(track) => {
            let settings = state.db.get_settings();
            let target_relative_path = resolve_target_display_path(&track, &settings);
            let current_snapshot_hash = compute_track_audit_snapshot_hash(&track, &settings);
            let changed_tag_fields = compute_changed_tag_fields(&track, &settings);
            let item = AuditTrackItem {
                track,
                target_relative_path,
                current_snapshot_hash,
                is_audit_stale: false,
                changed_tag_fields,
            };
            Json(json!({
                "track": item,
                "stats": state.db.get_library_stats(),
            }))
            .into_response()
        }
        Err(err) => (
            StatusCode::BAD_REQUEST,
            Json(json!({ "error": err.to_string() })),
        )
            .into_response(),
    }
}

async fn audit_batch_handler(
    State(state): State<AppState>,
    body: Option<Json<TrackIdsBody>>,
) -> Response {
    let track_ids = body.and_then(|b| b.0.track_ids).unwrap_or_default();
    if track_ids.is_empty() {
        return (
            StatusCode::BAD_REQUEST,
            Json(json!({
                "error": "请至少选择一首曲目再进行 AI 核对（不支持无限制全库自动消耗 Token）",
            })),
        )
            .into_response();
    }
    let settings = state.db.get_settings();
    if !settings.ai.enabled
        || settings.ai.api_key.trim().is_empty()
        || settings.ai.model.trim().is_empty()
    {
        return (
            StatusCode::BAD_REQUEST,
            Json(json!({
                "error": "请先在系统设置 → AI 配置中启用并填写完整的 AI 接口配置",
            })),
        )
            .into_response();
    }

    let count = track_ids.len();
    let db = state.db.clone();
    let events = state.events.clone();
    tokio::spawn(async move {
        if let Err(err) = audit_batch_tracks(&db, &events, track_ids).await {
            eprintln!("[SonicTag] Background auditBatchTracks failed: {}", err);
        }
    });

    Json(json!({ "queued": true, "count": count })).into_response()
}
