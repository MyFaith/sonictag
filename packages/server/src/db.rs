use anyhow::{Context, Result};
use chrono::Utc;
use rusqlite::{params, Connection, OptionalExtension};
use serde_json::Value;
use std::collections::{HashMap, HashSet};
use std::path::PathBuf;
use std::sync::{Arc, Mutex};
use uuid::Uuid;

use crate::models::{
    default_enabled_sources, default_source_priority, AiAuditResult, AiSettings, AppSettings,
    AutomationSettings, LibraryStats, ScrapeCandidate, StoredAuthConfig, TaskHistoryItem,
    TaskLogEntry, TrackMetadata, TrackRecord, DEFAULT_PATH_TEMPLATE,
};

#[derive(Clone)]
pub struct AppDatabase {
    conn: Arc<Mutex<Connection>>,
}

pub struct UpsertScannedTrackInput {
    pub source_path: String,
    pub relative_path: String,
    pub file_name: String,
    pub ext: String,
    pub file_size: i64,
    pub mtime_ms: f64,
    pub status: String,
    pub original_meta: TrackMetadata,
    pub album_group_key: String,
}

#[derive(Default)]
pub struct TrackListFilters {
    pub status: Option<String>,
    pub search: Option<String>,
    pub source: Option<String>,
}

fn normalize_ai_settings(base: &AiSettings, patch: Option<&Value>) -> AiSettings {
    let mut out = base.clone();
    if let Some(obj) = patch.and_then(|v| v.as_object()) {
        if let Some(v) = obj.get("enabled").and_then(|v| v.as_bool()) {
            out.enabled = v;
        }
        if let Some(v) = obj.get("apiType").and_then(|v| v.as_str()) {
            if matches!(v, "anthropic" | "openai-responses" | "openai") {
                out.api_type = v.to_string();
            }
        }
        if let Some(v) = obj.get("baseUrl").and_then(|v| v.as_str()) {
            out.base_url = v.trim().to_string();
        }
        if let Some(v) = obj.get("apiKey").and_then(|v| v.as_str()) {
            out.api_key = v.trim().to_string();
        }
        if let Some(v) = obj.get("model").and_then(|v| v.as_str()) {
            out.model = v.trim().to_string();
        }
        if let Some(v) = obj.get("mode").and_then(|v| v.as_str()) {
            if matches!(v, "always" | "fallback") {
                out.mode = v.to_string();
            }
        }
    }
    out
}

fn safe_i64(val: Option<&Value>, fallback: i64) -> i64 {
    match val {
        Some(Value::Number(n)) => n
            .as_i64()
            .or_else(|| n.as_f64().filter(|f| f.is_finite()).map(|f| f.round() as i64))
            .unwrap_or(fallback),
        Some(Value::String(s)) => s
            .trim()
            .parse::<f64>()
            .ok()
            .filter(|f| f.is_finite())
            .map(|f| f.round() as i64)
            .unwrap_or(fallback),
        _ => fallback,
    }
}

fn normalize_automation_settings(
    base: &AutomationSettings,
    patch: Option<&Value>,
) -> AutomationSettings {
    let mut out = base.clone();
    if let Some(obj) = patch.and_then(|v| v.as_object()) {
        if let Some(v) = obj.get("enabled").and_then(|v| v.as_bool()) {
            out.enabled = v;
        }
        if let Some(scan) = obj.get("autoScan").and_then(|v| v.as_object()) {
            if let Some(v) = scan.get("enabled").and_then(|v| v.as_bool()) {
                out.auto_scan.enabled = v;
            }
            if let Some(v) = scan.get("mode").and_then(|v| v.as_str()) {
                out.auto_scan.mode = if matches!(v, "watch" | "poll" | "both") {
                    v.to_string()
                } else {
                    "both".to_string()
                };
            }
            if scan.contains_key("intervalMinutes") {
                out.auto_scan.interval_minutes =
                    safe_i64(scan.get("intervalMinutes"), 10).clamp(1, 1440);
            }
            if scan.contains_key("settleDelaySeconds") {
                out.auto_scan.settle_delay_seconds =
                    safe_i64(scan.get("settleDelaySeconds"), 15).clamp(3, 300);
            }
            if let Some(v) = scan.get("runOnStartup").and_then(|v| v.as_bool()) {
                out.auto_scan.run_on_startup = v;
            }
        }
        if let Some(scrape) = obj.get("autoScrape").and_then(|v| v.as_object()) {
            if let Some(v) = scrape.get("enabled").and_then(|v| v.as_bool()) {
                out.auto_scrape.enabled = v;
            }
            if let Some(v) = scrape.get("scope").and_then(|v| v.as_str()) {
                out.auto_scrape.scope = if v == "all_pending" {
                    "all_pending".to_string()
                } else {
                    "new_only".to_string()
                };
            }
            if scrape.contains_key("maxPerRun") {
                out.auto_scrape.max_per_run = safe_i64(scrape.get("maxPerRun"), 0).clamp(0, 5000);
            }
            if let Some(v) = scrape.get("skipFailed").and_then(|v| v.as_bool()) {
                out.auto_scrape.skip_failed = v;
            }
        }
        if let Some(org) = obj.get("autoOrganize").and_then(|v| v.as_object()) {
            if let Some(v) = org.get("enabled").and_then(|v| v.as_bool()) {
                out.auto_organize.enabled = v;
            }
            if let Some(v) = org.get("scope").and_then(|v| v.as_str()) {
                out.auto_organize.scope = if v == "all_pending" {
                    "all_pending".to_string()
                } else {
                    "new_only".to_string()
                };
            }
            if org.contains_key("minMatchScore") {
                out.auto_organize.min_match_score =
                    safe_i64(org.get("minMatchScore"), 0).clamp(0, 100);
            }
            if let Some(v) = org.get("requireCover").and_then(|v| v.as_bool()) {
                out.auto_organize.require_cover = v;
            }
            if let Some(v) = org.get("requireLyrics").and_then(|v| v.as_bool()) {
                out.auto_organize.require_lyrics = v;
            }
            if org.contains_key("maxPerRun") {
                out.auto_organize.max_per_run = safe_i64(org.get("maxPerRun"), 0).clamp(0, 5000);
            }
        }
    }
    out
}

fn merge_settings_value(base: &AppSettings, patch: &Value) -> AppSettings {
    let mut base_val = serde_json::to_value(base).unwrap_or(Value::Object(Default::default()));
    if let (Some(base_obj), Some(patch_obj)) = (base_val.as_object_mut(), patch.as_object()) {
        for (k, v) in patch_obj {
            if k == "scrapeFields" {
                if let (Some(sf_base), Some(sf_patch)) = (
                    base_obj.get_mut("scrapeFields").and_then(|x| x.as_object_mut()),
                    v.as_object(),
                ) {
                    for (sk, sv) in sf_patch {
                        sf_base.insert(sk.clone(), sv.clone());
                    }
                    continue;
                }
            }
            if k == "ai" || k == "automation" {
                continue;
            }
            base_obj.insert(k.clone(), v.clone());
        }
    }

    let mut merged: AppSettings = serde_json::from_value(base_val).unwrap_or_else(|_| base.clone());
    merged.ai = normalize_ai_settings(&base.ai, patch.get("ai"));
    merged.automation = normalize_automation_settings(&base.automation, patch.get("automation"));

    if merged.path_template.trim().is_empty() {
        let folder = merged.folder_template.as_deref().map(str::trim).unwrap_or("");
        let file = merged.file_template.as_deref().map(str::trim).unwrap_or("");
        let combined: Vec<&str> = [folder, file].into_iter().filter(|s| !s.is_empty()).collect();
        merged.path_template = if combined.is_empty() {
            DEFAULT_PATH_TEMPLATE.to_string()
        } else {
            combined.join("/")
        };
    }

    if merged.source_priority.is_empty() {
        merged.source_priority = default_source_priority();
    }
    if merged.enabled_sources.is_empty() {
        merged.enabled_sources = default_enabled_sources();
    }
    if merged.organize_mode == "hardlink" {
        merged.metadata_write_mode = "sidecar".to_string();
        merged.hardlink_pt_safe = true;
    }

    merged
}

fn map_track_row(row: &rusqlite::Row<'_>) -> rusqlite::Result<TrackRecord> {
    let original_meta_str: String = row.get("original_meta")?;
    let scraped_meta_str: Option<String> = row.get("scraped_meta")?;
    let candidates_str: String = row.get("candidates")?;
    let ai_audit_str: Option<String> = row.get("ai_audit")?;

    let original_meta: TrackMetadata = serde_json::from_str(&original_meta_str).unwrap_or_default();
    let scraped_meta: Option<TrackMetadata> = scraped_meta_str
        .as_deref()
        .and_then(|s| serde_json::from_str(s).ok());
    let candidates: Vec<ScrapeCandidate> = serde_json::from_str(&candidates_str).unwrap_or_default();
    let ai_audit: Option<AiAuditResult> = ai_audit_str
        .as_deref()
        .and_then(|s| serde_json::from_str(s).ok());

    Ok(TrackRecord {
        id: row.get("id")?,
        source_path: row.get("source_path")?,
        relative_path: row.get("relative_path")?,
        file_name: row.get("file_name")?,
        ext: row.get("ext")?,
        file_size: row.get("file_size")?,
        mtime_ms: row.get("mtime_ms")?,
        status: row.get("status")?,
        original_meta,
        scraped_meta,
        matched_source: row.get("matched_source")?,
        album_group_key: row.get("album_group_key")?,
        target_path: row.get("target_path")?,
        organized_at: row.get("organized_at")?,
        organize_mode: row.get("organize_mode")?,
        last_error: row.get("last_error")?,
        candidates,
        ai_audit,
        created_at: row.get("created_at")?,
        updated_at: row.get("updated_at")?,
    })
}

impl AppDatabase {
    pub fn open(db_path: Option<&str>) -> Result<Self> {
        let resolved = if let Some(p) = db_path {
            p.to_string()
        } else if let Ok(env_p) = std::env::var("SONICTAG_DB_PATH") {
            if !env_p.trim().is_empty() {
                env_p
            } else {
                Self::default_db_path()
            }
        } else {
            Self::default_db_path()
        };

        let conn = if resolved == ":memory:" {
            Connection::open_in_memory().context("Failed to open in-memory SQLite database")?
        } else {
            let pb = PathBuf::from(&resolved);
            if let Some(parent) = pb.parent() {
                if !parent.as_os_str().is_empty() {
                    std::fs::create_dir_all(parent)
                        .with_context(|| format!("Failed to create DB directory {:?}", parent))?;
                }
            }
            Connection::open(&pb)
                .with_context(|| format!("Failed to open SQLite database {:?}", pb))?
        };

        let db = Self {
            conn: Arc::new(Mutex::new(conn)),
        };
        db.init_schema()?;
        Ok(db)
    }

    fn default_db_path() -> String {
        std::env::current_dir()
            .unwrap_or_else(|_| PathBuf::from("."))
            .join("data")
            .join("sonictag.db")
            .to_string_lossy()
            .into_owned()
    }

    fn init_schema(&self) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        conn.execute_batch(
            r#"
            PRAGMA journal_mode = WAL;
            PRAGMA synchronous = NORMAL;

            CREATE TABLE IF NOT EXISTS settings (
              key TEXT PRIMARY KEY,
              value TEXT NOT NULL
            );

            CREATE TABLE IF NOT EXISTS auth_sessions (
              token_hash TEXT PRIMARY KEY,
              created_at TEXT NOT NULL,
              expires_at TEXT NOT NULL
            );

            CREATE TABLE IF NOT EXISTS tracks (
              id TEXT PRIMARY KEY,
              source_path TEXT NOT NULL UNIQUE,
              relative_path TEXT NOT NULL,
              file_name TEXT NOT NULL,
              ext TEXT NOT NULL,
              file_size INTEGER NOT NULL,
              mtime_ms REAL NOT NULL,
              status TEXT NOT NULL,
              original_meta TEXT NOT NULL,
              scraped_meta TEXT,
              matched_source TEXT,
              album_group_key TEXT NOT NULL,
              target_path TEXT,
              organized_at TEXT,
              organize_mode TEXT,
              last_error TEXT,
              candidates TEXT NOT NULL DEFAULT '[]',
              ai_audit TEXT,
              created_at TEXT NOT NULL,
              updated_at TEXT NOT NULL
            );

            CREATE INDEX IF NOT EXISTS idx_tracks_status ON tracks(status);
            CREATE INDEX IF NOT EXISTS idx_tracks_album_group ON tracks(album_group_key);

            CREATE TABLE IF NOT EXISTS album_sources (
              album_group_key TEXT PRIMARY KEY,
              preferred_source TEXT NOT NULL,
              updated_at TEXT NOT NULL
            );

            CREATE TABLE IF NOT EXISTS task_history (
              id TEXT PRIMARY KEY,
              type TEXT NOT NULL,
              status TEXT NOT NULL,
              summary TEXT NOT NULL,
              processed INTEGER NOT NULL DEFAULT 0,
              succeeded INTEGER NOT NULL DEFAULT 0,
              failed INTEGER NOT NULL DEFAULT 0,
              started_at TEXT NOT NULL,
              finished_at TEXT,
              details TEXT NOT NULL DEFAULT '[]'
            );

            UPDATE tracks
            SET status = 'pending_scrape'
            WHERE status = 'pending_organize'
              AND scraped_meta IS NULL
              AND matched_source IS NULL;
            "#,
        )?;

        let has_ai_audit: bool = {
            let mut stmt = conn.prepare("PRAGMA table_info(tracks)")?;
            let cols: Vec<String> = stmt
                .query_map([], |r| r.get::<_, String>(1))?
                .filter_map(|r| r.ok())
                .collect();
            cols.iter().any(|c| c == "ai_audit")
        };
        if !has_ai_audit {
            conn.execute("ALTER TABLE tracks ADD COLUMN ai_audit TEXT", [])?;
        }

        let has_details: bool = {
            let mut stmt = conn.prepare("PRAGMA table_info(task_history)")?;
            let cols: Vec<String> = stmt
                .query_map([], |r| r.get::<_, String>(1))?
                .filter_map(|r| r.ok())
                .collect();
            cols.iter().any(|c| c == "details")
        };
        if !has_details {
            conn.execute(
                "ALTER TABLE task_history ADD COLUMN details TEXT NOT NULL DEFAULT '[]'",
                [],
            )?;
        }

        let now = Utc::now().to_rfc3339();
        conn.execute(
            r#"UPDATE task_history
               SET status = 'failed',
                   finished_at = COALESCE(finished_at, ?1),
                   summary = CASE
                     WHEN summary LIKE '%服务重启%' THEN summary
                     ELSE summary || '（服务重启，任务已中断）'
                   END
               WHERE status = 'running'"#,
            params![now],
        )?;

        Ok(())
    }

    pub fn get_settings(&self) -> AppSettings {
        let conn = self.conn.lock().unwrap();
        let raw: Option<String> = conn
            .query_row(
                "SELECT value FROM settings WHERE key = 'app_settings'",
                [],
                |r| r.get(0),
            )
            .optional()
            .ok()
            .flatten();

        let defaults = AppSettings::default();
        match raw {
            Some(s) => match serde_json::from_str::<Value>(&s) {
                Ok(val) => merge_settings_value(&defaults, &val),
                Err(_) => defaults,
            },
            None => defaults,
        }
    }

    pub fn save_settings(&self, patch: &Value) -> AppSettings {
        let current = self.get_settings();
        let merged = merge_settings_value(&current, patch);
        let serialized = serde_json::to_string(&merged).unwrap_or_else(|_| "{}".to_string());
        let conn = self.conn.lock().unwrap();
        let _ = conn.execute(
            "INSERT INTO settings (key, value) VALUES ('app_settings', ?1)
             ON CONFLICT(key) DO UPDATE SET value = excluded.value",
            params![serialized],
        );
        merged
    }

    pub fn list_tracks(&self, filters: &TrackListFilters) -> Vec<TrackRecord> {
        let mut clauses: Vec<String> = Vec::new();
        let mut bind_params: Vec<String> = Vec::new();

        if let Some(status) = filters.status.as_deref() {
            if !status.is_empty() && status != "all" {
                clauses.push("status = ?".to_string());
                bind_params.push(status.to_string());
            }
        }
        if let Some(source) = filters.source.as_deref() {
            if !source.is_empty() && source != "all" {
                clauses.push("matched_source = ?".to_string());
                bind_params.push(source.to_string());
            }
        }
        if let Some(search) = filters.search.as_deref() {
            let trimmed = search.trim();
            if !trimmed.is_empty() {
                let q = format!("%{}%", trimmed.to_lowercase());
                clauses.push(
                    "(LOWER(file_name) LIKE ? OR LOWER(relative_path) LIKE ? OR LOWER(original_meta) LIKE ? OR LOWER(COALESCE(scraped_meta, '')) LIKE ?)"
                        .to_string(),
                );
                bind_params.push(q.clone());
                bind_params.push(q.clone());
                bind_params.push(q.clone());
                bind_params.push(q);
            }
        }

        let where_sql = if clauses.is_empty() {
            String::new()
        } else {
            format!("WHERE {}", clauses.join(" AND "))
        };

        let sql = format!(
            r#"SELECT * FROM tracks {where_sql}
               ORDER BY
                 CASE status
                   WHEN 'pending_scrape' THEN 1
                   WHEN 'pending_organize' THEN 2
                   WHEN 'error' THEN 3
                   WHEN 'organized' THEN 4
                   ELSE 5
                 END ASC,
                 created_at DESC,
                 album_group_key ASC,
                 file_name ASC"#
        );

        let conn = self.conn.lock().unwrap();
        let mut stmt = match conn.prepare(&sql) {
            Ok(s) => s,
            Err(_) => return Vec::new(),
        };
        let params_refs: Vec<&dyn rusqlite::ToSql> =
            bind_params.iter().map(|s| s as &dyn rusqlite::ToSql).collect();
        stmt.query_map(params_refs.as_slice(), map_track_row)
            .map(|iter| iter.filter_map(|r| r.ok()).collect())
            .unwrap_or_default()
    }

    pub fn get_track_by_id(&self, id: &str) -> Option<TrackRecord> {
        let conn = self.conn.lock().unwrap();
        conn.query_row(
            "SELECT * FROM tracks WHERE id = ?1",
            params![id],
            map_track_row,
        )
        .optional()
        .ok()
        .flatten()
    }

    pub fn get_track_by_source_path(&self, source_path: &str) -> Option<TrackRecord> {
        let conn = self.conn.lock().unwrap();
        conn.query_row(
            "SELECT * FROM tracks WHERE source_path = ?1",
            params![source_path],
            map_track_row,
        )
        .optional()
        .ok()
        .flatten()
    }

    pub fn upsert_scanned_track(&self, input: UpsertScannedTrackInput) -> TrackRecord {
        let now = Utc::now().to_rfc3339();
        let meta_json =
            serde_json::to_string(&input.original_meta).unwrap_or_else(|_| "{}".to_string());

        if let Some(existing) = self.get_track_by_source_path(&input.source_path) {
            {
                let conn = self.conn.lock().unwrap();
                let _ = conn.execute(
                    r#"UPDATE tracks SET
                         relative_path = ?1,
                         file_name = ?2,
                         ext = ?3,
                         file_size = ?4,
                         mtime_ms = ?5,
                         original_meta = ?6,
                         album_group_key = ?7,
                         status = CASE WHEN status = 'organized' THEN status ELSE ?8 END,
                         updated_at = ?9
                       WHERE id = ?10"#,
                    params![
                        input.relative_path,
                        input.file_name,
                        input.ext,
                        input.file_size,
                        input.mtime_ms,
                        meta_json,
                        input.album_group_key,
                        input.status,
                        now,
                        existing.id
                    ],
                );
            }
            return self.get_track_by_id(&existing.id).unwrap();
        }

        let id = Uuid::new_v4().to_string();
        {
            let conn = self.conn.lock().unwrap();
            let _ = conn.execute(
                r#"INSERT INTO tracks (
                     id, source_path, relative_path, file_name, ext, file_size, mtime_ms,
                     status, original_meta, scraped_meta, matched_source, album_group_key,
                     target_path, organized_at, organize_mode, last_error, candidates,
                     created_at, updated_at
                   ) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, NULL, NULL, ?10, NULL, NULL, NULL, NULL, '[]', ?11, ?12)"#,
                params![
                    id,
                    input.source_path,
                    input.relative_path,
                    input.file_name,
                    input.ext,
                    input.file_size,
                    input.mtime_ms,
                    input.status,
                    meta_json,
                    input.album_group_key,
                    now,
                    now
                ],
            );
        }
        self.get_track_by_id(&id).unwrap()
    }

    pub fn update_track_scrape_result(
        &self,
        id: &str,
        status: &str,
        scraped_meta: Option<&TrackMetadata>,
        matched_source: Option<&str>,
        candidates: &[ScrapeCandidate],
        last_error: Option<&str>,
    ) -> Option<TrackRecord> {
        let now = Utc::now().to_rfc3339();
        let scraped_json = scraped_meta.and_then(|m| serde_json::to_string(m).ok());
        let candidates_json =
            serde_json::to_string(candidates).unwrap_or_else(|_| "[]".to_string());
        {
            let conn = self.conn.lock().unwrap();
            let _ = conn.execute(
                r#"UPDATE tracks SET
                     status = ?1,
                     scraped_meta = ?2,
                     matched_source = ?3,
                     candidates = ?4,
                     last_error = ?5,
                     updated_at = ?6
                   WHERE id = ?7"#,
                params![
                    status,
                    scraped_json,
                    matched_source,
                    candidates_json,
                    last_error,
                    now,
                    id
                ],
            );
        }
        self.get_track_by_id(id)
    }

    pub fn update_track_organize_result(
        &self,
        id: &str,
        status: &str,
        target_path: Option<&str>,
        organize_mode: Option<&str>,
        organized_at: Option<&str>,
        last_error: Option<&str>,
    ) -> Option<TrackRecord> {
        let now = Utc::now().to_rfc3339();
        {
            let conn = self.conn.lock().unwrap();
            let _ = conn.execute(
                r#"UPDATE tracks SET
                     status = ?1,
                     target_path = ?2,
                     organize_mode = ?3,
                     organized_at = ?4,
                     last_error = ?5,
                     updated_at = ?6
                   WHERE id = ?7"#,
                params![
                    status,
                    target_path,
                    organize_mode,
                    organized_at,
                    last_error,
                    now,
                    id
                ],
            );
        }
        self.get_track_by_id(id)
    }

    pub fn update_track_ai_audit(
        &self,
        id: &str,
        audit: Option<&AiAuditResult>,
    ) -> Option<TrackRecord> {
        let now = Utc::now().to_rfc3339();
        let audit_json = audit.and_then(|a| serde_json::to_string(a).ok());
        {
            let conn = self.conn.lock().unwrap();
            let _ = conn.execute(
                "UPDATE tracks SET ai_audit = ?1, updated_at = ?2 WHERE id = ?3",
                params![audit_json, now, id],
            );
        }
        self.get_track_by_id(id)
    }

    pub fn delete_missing_source_paths(&self, existing_paths: &HashSet<String>) -> usize {
        let conn = self.conn.lock().unwrap();
        let rows: Vec<(String, String, String, Option<String>)> = {
            let mut stmt = match conn.prepare("SELECT id, source_path, status, organize_mode FROM tracks") {
                Ok(s) => s,
                Err(_) => return 0,
            };
            stmt.query_map([], |r| Ok((r.get(0)?, r.get(1)?, r.get(2)?, r.get(3)?)))
                .map(|it| it.filter_map(|r| r.ok()).collect())
                .unwrap_or_default()
        };

        let mut removed = 0;
        for (id, source_path, status, organize_mode) in rows {
            if status == "organized" && organize_mode.as_deref() == Some("move") {
                continue;
            }
            if !existing_paths.contains(&source_path) {
                if conn.execute("DELETE FROM tracks WHERE id = ?1", params![id]).is_ok() {
                    removed += 1;
                }
            }
        }
        removed
    }

    pub fn get_library_stats(&self) -> LibraryStats {
        let conn = self.conn.lock().unwrap();
        let mut stats = LibraryStats::default();
        if let Ok(mut stmt) = conn.prepare("SELECT status, COUNT(*) as cnt FROM tracks GROUP BY status") {
            if let Ok(rows) = stmt.query_map([], |r| Ok((r.get::<_, String>(0)?, r.get::<_, i64>(1)?))) {
                for (status, cnt) in rows.flatten() {
                    stats.total += cnt;
                    match status.as_str() {
                        "pending_scrape" => stats.pending_scrape = cnt,
                        "pending_organize" => stats.pending_organize = cnt,
                        "organized" => stats.organized = cnt,
                        "error" => stats.error = cnt,
                        _ => {}
                    }
                }
            }
        }
        stats
    }

    pub fn get_album_preferred_source(&self, album_group_key: &str) -> Option<String> {
        let conn = self.conn.lock().unwrap();
        conn.query_row(
            "SELECT preferred_source FROM album_sources WHERE album_group_key = ?1",
            params![album_group_key],
            |r| r.get(0),
        )
        .optional()
        .ok()
        .flatten()
    }

    pub fn set_album_preferred_source(&self, album_group_key: &str, source_id: &str) {
        let now = Utc::now().to_rfc3339();
        let conn = self.conn.lock().unwrap();
        let _ = conn.execute(
            r#"INSERT INTO album_sources (album_group_key, preferred_source, updated_at)
               VALUES (?1, ?2, ?3)
               ON CONFLICT(album_group_key) DO UPDATE SET
                 preferred_source = excluded.preferred_source,
                 updated_at = excluded.updated_at"#,
            params![album_group_key, source_id, now],
        );
    }

    pub fn get_max_disc_for_album_group(&self, album_group_key: &str) -> u32 {
        let conn = self.conn.lock().unwrap();
        let mut max_disc = 1u32;
        if let Ok(mut stmt) = conn.prepare(
            "SELECT original_meta, scraped_meta FROM tracks WHERE album_group_key = ?1",
        ) {
            if let Ok(rows) = stmt.query_map(params![album_group_key], |r| {
                Ok((r.get::<_, String>(0)?, r.get::<_, Option<String>>(1)?))
            }) {
                for (orig_str, scr_str) in rows.flatten() {
                    let orig: TrackMetadata = serde_json::from_str(&orig_str).unwrap_or_default();
                    let scr: Option<TrackMetadata> = scr_str
                        .as_deref()
                        .and_then(|s| serde_json::from_str(s).ok());
                    let d = scr
                        .and_then(|m| m.disc_number)
                        .or(orig.disc_number)
                        .unwrap_or(1);
                    if d > max_disc {
                        max_disc = d;
                    }
                }
            }
        }
        max_disc
    }

    pub fn get_majority_cover_url_for_album_group(&self, album_group_key: &str) -> Option<String> {
        let conn = self.conn.lock().unwrap();
        let mut counts: HashMap<String, usize> = HashMap::new();
        if let Ok(mut stmt) = conn.prepare(
            "SELECT original_meta, scraped_meta FROM tracks WHERE album_group_key = ?1",
        ) {
            if let Ok(rows) = stmt.query_map(params![album_group_key], |r| {
                Ok((r.get::<_, String>(0)?, r.get::<_, Option<String>>(1)?))
            }) {
                for (orig_str, scr_str) in rows.flatten() {
                    let orig: TrackMetadata = serde_json::from_str(&orig_str).unwrap_or_default();
                    let scr: Option<TrackMetadata> = scr_str
                        .as_deref()
                        .and_then(|s| serde_json::from_str(s).ok());
                    let url = scr
                        .and_then(|m| m.cover_url)
                        .or(orig.cover_url)
                        .unwrap_or_default();
                    let trimmed = url.trim();
                    if !trimmed.is_empty() {
                        *counts.entry(trimmed.to_string()).or_insert(0) += 1;
                    }
                }
            }
        }

        let mut entries: Vec<(String, usize)> = counts.into_iter().collect();
        entries.sort_by(|a, b| {
            b.1.cmp(&a.1).then_with(|| {
                let a_arch = usize::from(a.0.contains("coverartarchive.org"));
                let b_arch = usize::from(b.0.contains("coverartarchive.org"));
                a_arch.cmp(&b_arch)
            })
        });
        entries.into_iter().next().map(|(u, _)| u)
    }

    pub fn create_task_history(&self, task_type: &str, summary: &str) -> TaskHistoryItem {
        let id = Uuid::new_v4().to_string();
        let now = Utc::now().to_rfc3339();
        let conn = self.conn.lock().unwrap();
        let _ = conn.execute(
            r#"INSERT INTO task_history (id, type, status, summary, processed, succeeded, failed, started_at, finished_at, details)
               VALUES (?1, ?2, 'running', ?3, 0, 0, 0, ?4, NULL, '[]')"#,
            params![id, task_type, summary, now],
        );
        TaskHistoryItem {
            id,
            task_type: task_type.to_string(),
            status: "running".to_string(),
            summary: summary.to_string(),
            processed: 0,
            succeeded: 0,
            failed: 0,
            started_at: now,
            finished_at: None,
            details: Vec::new(),
        }
    }

    pub fn append_task_log_entry(&self, task_id: &str, mut entry: TaskLogEntry) {
        if entry.id.is_empty() {
            entry.id = Uuid::new_v4().to_string();
        }
        if entry.timestamp.is_empty() {
            entry.timestamp = Utc::now().to_rfc3339();
        }
        let conn = self.conn.lock().unwrap();
        let details_raw: Option<String> = conn
            .query_row(
                "SELECT details FROM task_history WHERE id = ?1",
                params![task_id],
                |r| r.get(0),
            )
            .optional()
            .ok()
            .flatten();
        let Some(details_str) = details_raw else {
            return;
        };

        let mut current: Vec<TaskLogEntry> =
            serde_json::from_str(&details_str).unwrap_or_default();
        current.push(entry);
        if current.len() > 500 {
            let drain_count = current.len() - 500;
            current.drain(0..drain_count);
        }
        if let Ok(serialized) = serde_json::to_string(&current) {
            let _ = conn.execute(
                "UPDATE task_history SET details = ?1 WHERE id = ?2",
                params![serialized, task_id],
            );
        }
    }

    pub fn finish_task_history(
        &self,
        id: &str,
        status: &str,
        summary: &str,
        processed: usize,
        succeeded: usize,
        failed: usize,
    ) {
        let now = Utc::now().to_rfc3339();
        let conn = self.conn.lock().unwrap();
        let _ = conn.execute(
            r#"UPDATE task_history SET
                 status = ?1,
                 summary = ?2,
                 processed = ?3,
                 succeeded = ?4,
                 failed = ?5,
                 finished_at = ?6
               WHERE id = ?7"#,
            params![
                status,
                summary,
                processed as i64,
                succeeded as i64,
                failed as i64,
                now,
                id
            ],
        );
    }

    pub fn list_task_history(&self, limit: usize) -> Vec<TaskHistoryItem> {
        let conn = self.conn.lock().unwrap();
        let mut stmt = match conn
            .prepare("SELECT * FROM task_history ORDER BY started_at DESC LIMIT ?1")
        {
            Ok(s) => s,
            Err(_) => return Vec::new(),
        };
        stmt.query_map(params![limit as i64], |r| {
            let details_str: Option<String> = r.get("details")?;
            let details: Vec<TaskLogEntry> = details_str
                .as_deref()
                .and_then(|s| serde_json::from_str(s).ok())
                .unwrap_or_default();
            Ok(TaskHistoryItem {
                id: r.get("id")?,
                task_type: r.get("type")?,
                status: r.get("status")?,
                summary: r.get("summary")?,
                processed: r.get("processed")?,
                succeeded: r.get("succeeded")?,
                failed: r.get("failed")?,
                started_at: r.get("started_at")?,
                finished_at: r.get("finished_at")?,
                details,
            })
        })
        .map(|it| it.filter_map(|r| r.ok()).collect())
        .unwrap_or_default()
    }

    pub fn clear_task_history(&self) -> usize {
        let conn = self.conn.lock().unwrap();
        conn.execute("DELETE FROM task_history WHERE status != 'running'", [])
            .unwrap_or(0)
    }

    // ---- Auth Config & Sessions ----

    pub fn get_auth_config(&self) -> Option<StoredAuthConfig> {
        let conn = self.conn.lock().unwrap();
        let raw: Option<String> = conn
            .query_row(
                "SELECT value FROM settings WHERE key = 'auth_config'",
                [],
                |r| r.get(0),
            )
            .optional()
            .ok()
            .flatten();
        let s = raw?;
        let parsed: StoredAuthConfig = serde_json::from_str(&s).ok()?;
        if parsed.password_hash.is_empty() || parsed.password_salt.is_empty() {
            return None;
        }
        Some(parsed)
    }

    pub fn save_auth_config(&self, config: &StoredAuthConfig) {
        if let Ok(serialized) = serde_json::to_string(config) {
            let conn = self.conn.lock().unwrap();
            let _ = conn.execute(
                "INSERT INTO settings (key, value) VALUES ('auth_config', ?1)
                 ON CONFLICT(key) DO UPDATE SET value = excluded.value",
                params![serialized],
            );
        }
    }

    pub fn create_auth_session(&self, token_hash: &str, expires_at: &str) {
        let now = Utc::now().to_rfc3339();
        let conn = self.conn.lock().unwrap();
        let _ = conn.execute(
            "DELETE FROM auth_sessions WHERE expires_at <= ?1",
            params![now],
        );
        let _ = conn.execute(
            "INSERT INTO auth_sessions (token_hash, created_at, expires_at) VALUES (?1, ?2, ?3)",
            params![token_hash, now, expires_at],
        );
    }

    pub fn has_valid_auth_session(&self, token_hash: &str) -> bool {
        let now = Utc::now().to_rfc3339();
        let conn = self.conn.lock().unwrap();
        conn.query_row(
            "SELECT 1 FROM auth_sessions WHERE token_hash = ?1 AND expires_at > ?2",
            params![token_hash, now],
            |_| Ok(()),
        )
        .optional()
        .ok()
        .flatten()
        .is_some()
    }

    pub fn delete_auth_session(&self, token_hash: &str) {
        let conn = self.conn.lock().unwrap();
        let _ = conn.execute(
            "DELETE FROM auth_sessions WHERE token_hash = ?1",
            params![token_hash],
        );
    }

    pub fn clear_all_auth_sessions(&self) {
        let conn = self.conn.lock().unwrap();
        let _ = conn.execute("DELETE FROM auth_sessions", []);
    }
}
