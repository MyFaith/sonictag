use serde::{Deserialize, Serialize};

pub const DEFAULT_PATH_TEMPLATE: &str = "{albumArtist}/{album} ({year})/{discPrefix}{track2} - {title}";

pub const ALL_SCRAPER_SOURCES: &[(&str, &str)] = &[
    ("netease", "网易云音乐"),
    ("qq", "QQ音乐"),
    ("kugou", "酷狗音乐"),
    ("kuwo", "酷我音乐"),
    ("migu", "咪咕音乐"),
    ("itunes", "Apple Music / iTunes"),
    ("musicbrainz", "MusicBrainz"),
    ("deezer", "Deezer"),
    ("discogs", "Discogs"),
];

pub fn default_source_priority() -> Vec<String> {
    ALL_SCRAPER_SOURCES
        .iter()
        .map(|(id, _)| (*id).to_string())
        .collect()
}

pub fn default_enabled_sources() -> Vec<String> {
    vec![
        "netease".into(),
        "qq".into(),
        "kugou".into(),
        "kuwo".into(),
        "itunes".into(),
    ]
}

pub fn get_source_display_name(source_id: &str) -> String {
    ALL_SCRAPER_SOURCES
        .iter()
        .find(|(id, _)| *id == source_id)
        .map(|(_, name)| (*name).to_string())
        .unwrap_or_else(|| source_id.to_string())
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct CueTrackInfo {
    pub cue_path: String,
    pub audio_path: String,
    pub track_number: u32,
    pub start_sec: f64,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub end_sec: Option<f64>,
}

#[derive(Debug, Clone, Default, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct TrackMetadata {
    #[serde(skip_serializing_if = "Option::is_none")]
    pub title: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub artist: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub album_artist: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub album: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub year: Option<i32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub track_number: Option<u32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub total_tracks: Option<u32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub disc_number: Option<u32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub total_discs: Option<u32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub genre: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub cover_url: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub lyrics: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub duration: Option<u32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub bitrate: Option<u32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub sample_rate: Option<u32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub format: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub has_embedded_cover: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub cue: Option<CueTrackInfo>,
}

impl TrackMetadata {
    pub fn merged_with(&self, overlay: &TrackMetadata) -> TrackMetadata {
        TrackMetadata {
            title: overlay.title.clone().or_else(|| self.title.clone()),
            artist: overlay.artist.clone().or_else(|| self.artist.clone()),
            album_artist: overlay.album_artist.clone().or_else(|| self.album_artist.clone()),
            album: overlay.album.clone().or_else(|| self.album.clone()),
            year: overlay.year.or(self.year),
            track_number: overlay.track_number.or(self.track_number),
            total_tracks: overlay.total_tracks.or(self.total_tracks),
            disc_number: overlay.disc_number.or(self.disc_number),
            total_discs: overlay.total_discs.or(self.total_discs),
            genre: overlay.genre.clone().or_else(|| self.genre.clone()),
            cover_url: overlay.cover_url.clone().or_else(|| self.cover_url.clone()),
            lyrics: overlay.lyrics.clone().or_else(|| self.lyrics.clone()),
            duration: overlay.duration.or(self.duration),
            bitrate: overlay.bitrate.or(self.bitrate),
            sample_rate: overlay.sample_rate.or(self.sample_rate),
            format: overlay.format.clone().or_else(|| self.format.clone()),
            has_embedded_cover: overlay.has_embedded_cover.or(self.has_embedded_cover),
            cue: overlay.cue.clone().or_else(|| self.cue.clone()),
        }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct ScrapeCandidate {
    pub id: String,
    pub source_id: String,
    pub source_track_id: String,
    pub score: i32,
    pub match_reason: String,
    pub title: String,
    pub artist: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub album_artist: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub album: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub year: Option<i32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub track_number: Option<u32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub total_tracks: Option<u32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub disc_number: Option<u32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub genre: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub cover_url: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub lyrics: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub duration: Option<u32>,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct AiAuditFieldCheck {
    pub field: String,
    pub label: String,
    pub status: String,
    pub detail: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct AiAuditResult {
    pub accuracy: i32,
    pub verdict: String,
    pub summary: String,
    pub checks: Vec<AiAuditFieldCheck>,
    pub issues: Vec<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub cover_accessible: Option<bool>,
    pub snapshot_hash: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub model: Option<String>,
    pub checked_at: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct TrackRecord {
    pub id: String,
    pub source_path: String,
    pub relative_path: String,
    pub file_name: String,
    pub ext: String,
    pub file_size: i64,
    pub mtime_ms: f64,
    pub status: String,
    pub original_meta: TrackMetadata,
    pub scraped_meta: Option<TrackMetadata>,
    pub matched_source: Option<String>,
    pub album_group_key: String,
    pub target_path: Option<String>,
    pub organized_at: Option<String>,
    pub organize_mode: Option<String>,
    pub last_error: Option<String>,
    pub candidates: Vec<ScrapeCandidate>,
    pub ai_audit: Option<AiAuditResult>,
    pub created_at: String,
    pub updated_at: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct AuditTrackItem {
    #[serde(flatten)]
    pub track: TrackRecord,
    pub target_relative_path: String,
    pub current_snapshot_hash: String,
    pub is_audit_stale: bool,
    pub changed_tag_fields: Vec<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct ScrapeFieldsConfig {
    #[serde(default = "default_true")]
    pub title: bool,
    #[serde(default = "default_true")]
    pub artist: bool,
    #[serde(default = "default_true")]
    pub album_artist: bool,
    #[serde(default = "default_true")]
    pub album: bool,
    #[serde(default = "default_true")]
    pub year: bool,
    #[serde(default = "default_true")]
    pub track_number: bool,
    #[serde(default = "default_true")]
    pub disc_number: bool,
    #[serde(default = "default_true")]
    pub genre: bool,
    #[serde(default = "default_true")]
    pub cover: bool,
    #[serde(default = "default_true")]
    pub lyrics: bool,
}

fn default_true() -> bool {
    true
}

impl Default for ScrapeFieldsConfig {
    fn default() -> Self {
        Self {
            title: true,
            artist: true,
            album_artist: true,
            album: true,
            year: true,
            track_number: true,
            disc_number: true,
            genre: true,
            cover: true,
            lyrics: true,
        }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct AutoScanSettings {
    #[serde(default)]
    pub enabled: bool,
    #[serde(default = "default_scan_mode")]
    pub mode: String,
    #[serde(default = "default_interval_minutes")]
    pub interval_minutes: i64,
    #[serde(default = "default_settle_delay")]
    pub settle_delay_seconds: i64,
    #[serde(default)]
    pub run_on_startup: bool,
}

fn default_scan_mode() -> String {
    "both".into()
}
fn default_interval_minutes() -> i64 {
    10
}
fn default_settle_delay() -> i64 {
    15
}

impl Default for AutoScanSettings {
    fn default() -> Self {
        Self {
            enabled: false,
            mode: "both".into(),
            interval_minutes: 10,
            settle_delay_seconds: 15,
            run_on_startup: false,
        }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct AutoScrapeSettings {
    #[serde(default)]
    pub enabled: bool,
    #[serde(default = "default_scope")]
    pub scope: String,
    #[serde(default = "default_max_per_run")]
    pub max_per_run: i64,
    #[serde(default = "default_true")]
    pub skip_failed: bool,
}

fn default_scope() -> String {
    "new_only".into()
}
fn default_max_per_run() -> i64 {
    50
}

impl Default for AutoScrapeSettings {
    fn default() -> Self {
        Self {
            enabled: false,
            scope: "new_only".into(),
            max_per_run: 50,
            skip_failed: true,
        }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct AutoOrganizeSettings {
    #[serde(default)]
    pub enabled: bool,
    #[serde(default = "default_scope")]
    pub scope: String,
    #[serde(default = "default_min_match_score")]
    pub min_match_score: i64,
    #[serde(default)]
    pub require_cover: bool,
    #[serde(default)]
    pub require_lyrics: bool,
    #[serde(default = "default_max_per_run")]
    pub max_per_run: i64,
}

fn default_min_match_score() -> i64 {
    80
}

impl Default for AutoOrganizeSettings {
    fn default() -> Self {
        Self {
            enabled: false,
            scope: "new_only".into(),
            min_match_score: 80,
            require_cover: false,
            require_lyrics: false,
            max_per_run: 50,
        }
    }
}

#[derive(Debug, Clone, Default, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct AutomationSettings {
    #[serde(default)]
    pub enabled: bool,
    #[serde(default)]
    pub auto_scan: AutoScanSettings,
    #[serde(default)]
    pub auto_scrape: AutoScrapeSettings,
    #[serde(default)]
    pub auto_organize: AutoOrganizeSettings,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct AutomationRuntimeStatus {
    pub enabled: bool,
    pub running: bool,
    pub watching: bool,
    pub watch_dir: Option<String>,
    pub last_run_at: Option<String>,
    pub last_result: Option<String>,
    pub next_scheduled_at: Option<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct AiSettings {
    #[serde(default)]
    pub enabled: bool,
    #[serde(default = "default_ai_api_type")]
    pub api_type: String,
    #[serde(default = "default_ai_base_url")]
    pub base_url: String,
    #[serde(default)]
    pub api_key: String,
    #[serde(default = "default_ai_model")]
    pub model: String,
    #[serde(default = "default_ai_mode")]
    pub mode: String,
}

fn default_ai_api_type() -> String {
    "openai".into()
}
fn default_ai_base_url() -> String {
    "https://api.openai.com/v1".into()
}
fn default_ai_model() -> String {
    "gpt-4o-mini".into()
}
fn default_ai_mode() -> String {
    "fallback".into()
}

impl Default for AiSettings {
    fn default() -> Self {
        Self {
            enabled: false,
            api_type: "openai".into(),
            base_url: "https://api.openai.com/v1".into(),
            api_key: String::new(),
            model: "gpt-4o-mini".into(),
            mode: "fallback".into(),
        }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct AppSettings {
    #[serde(default)]
    pub source_dir: String,
    #[serde(default)]
    pub target_dir: String,
    #[serde(default = "default_organize_mode")]
    pub organize_mode: String,
    #[serde(default = "default_metadata_write_mode")]
    pub metadata_write_mode: String,
    #[serde(default = "default_true")]
    pub hardlink_pt_safe: bool,
    #[serde(default = "default_true")]
    pub hardlink_write_sidecar: bool,
    #[serde(default = "default_true")]
    pub copy_use_reflink: bool,
    #[serde(default = "default_true")]
    pub embed_tags_on_copy_move: bool,
    #[serde(default = "default_true")]
    pub write_lyrics_sidecar: bool,
    #[serde(default = "default_true")]
    pub write_cover_sidecar: bool,
    #[serde(default = "default_path_template_string")]
    pub path_template: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub folder_template: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub file_template: Option<String>,
    #[serde(default)]
    pub scrape_fields: ScrapeFieldsConfig,
    #[serde(default = "default_source_priority")]
    pub source_priority: Vec<String>,
    #[serde(default = "default_enabled_sources")]
    pub enabled_sources: Vec<String>,
    #[serde(default = "default_true")]
    pub prefer_same_album_source: bool,
    #[serde(default = "default_true")]
    pub convert_traditional_to_simplified: bool,
    #[serde(default)]
    pub discogs_token: String,
    #[serde(default)]
    pub ai: AiSettings,
    #[serde(default)]
    pub automation: AutomationSettings,
}

fn default_organize_mode() -> String {
    "copy".into()
}
fn default_metadata_write_mode() -> String {
    "embedded".into()
}
fn default_path_template_string() -> String {
    DEFAULT_PATH_TEMPLATE.into()
}

impl Default for AppSettings {
    fn default() -> Self {
        Self {
            source_dir: String::new(),
            target_dir: String::new(),
            organize_mode: "copy".into(),
            metadata_write_mode: "embedded".into(),
            hardlink_pt_safe: true,
            hardlink_write_sidecar: true,
            copy_use_reflink: true,
            embed_tags_on_copy_move: true,
            write_lyrics_sidecar: true,
            write_cover_sidecar: true,
            path_template: DEFAULT_PATH_TEMPLATE.into(),
            folder_template: None,
            file_template: None,
            scrape_fields: ScrapeFieldsConfig::default(),
            source_priority: default_source_priority(),
            enabled_sources: default_enabled_sources(),
            prefer_same_album_source: true,
            convert_traditional_to_simplified: true,
            discogs_token: String::new(),
            ai: AiSettings::default(),
            automation: AutomationSettings::default(),
        }
    }
}

#[derive(Debug, Clone, Default, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct LibraryStats {
    pub total: i64,
    pub pending_scrape: i64,
    pub pending_organize: i64,
    pub organized: i64,
    pub error: i64,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct TaskProgressEvent {
    pub task_id: String,
    #[serde(rename = "type")]
    pub task_type: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub scope: Option<String>,
    pub phase: String,
    pub current: usize,
    pub total: usize,
    pub message: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub track_id: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub track_ids: Option<Vec<String>>,
    pub timestamp: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct ActiveTaskState {
    pub task_id: String,
    #[serde(rename = "type")]
    pub task_type: String,
    pub scope: String,
    pub track_ids: Vec<String>,
    pub current: usize,
    pub total: usize,
    pub message: String,
    pub started_at: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct TaskLogFieldDetail {
    pub field: String,
    pub label: String,
    pub value: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub source: Option<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct TaskLogSourceAttempt {
    pub source_id: String,
    pub source_name: String,
    pub hits: usize,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub top_score: Option<i32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub error: Option<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct TaskLogAiParsedQuery {
    #[serde(skip_serializing_if = "Option::is_none")]
    pub title: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub artist: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub album: Option<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct TaskLogAiDebug {
    pub used: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub mode: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub model: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub endpoint: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub duration_ms: Option<u64>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub raw_reply: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub parsed_query: Option<TaskLogAiParsedQuery>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub error: Option<String>,
}

#[derive(Debug, Clone, Default, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct TaskLogEntry {
    pub id: String,
    pub timestamp: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub track_id: Option<String>,
    pub file_name: String,
    pub status: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub source_id: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub source_name: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub lyrics_source_name: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub match_score: Option<i32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub tried_sources: Option<Vec<TaskLogSourceAttempt>>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub ai_debug: Option<TaskLogAiDebug>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub fields: Option<Vec<TaskLogFieldDetail>>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub target_path: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub organize_mode: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub metadata_write_mode: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub written_files: Option<Vec<String>>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub message: Option<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct TaskHistoryItem {
    pub id: String,
    #[serde(rename = "type")]
    pub task_type: String,
    pub status: String,
    pub summary: String,
    pub processed: i64,
    pub succeeded: i64,
    pub failed: i64,
    pub started_at: String,
    pub finished_at: Option<String>,
    pub details: Vec<TaskLogEntry>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct DirectoryEntry {
    pub name: String,
    pub path: String,
    pub is_directory: bool,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct EnvCheckItem {
    pub id: String,
    pub name: String,
    pub category: String,
    pub required: bool,
    pub status: String,
    pub version: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub path: Option<String>,
    pub description: String,
    pub features: Vec<String>,
    pub unavailable_impact: Vec<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub detail: Option<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct EnvironmentCapabilities {
    pub ffmpeg: bool,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct EnvironmentInfo {
    pub checked_at: String,
    pub platform: String,
    pub arch: String,
    pub node_version: String,
    pub capabilities: EnvironmentCapabilities,
    pub checks: Vec<EnvCheckItem>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct AuthStatus {
    pub needs_password_setup: bool,
    pub authenticated: bool,
    pub password_updated_at: Option<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct StoredAuthConfig {
    pub password_hash: String,
    pub password_salt: String,
    pub updated_at: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct RenderedTargetPath {
    pub folder_segments: Vec<String>,
    pub file_name: String,
    pub relative_path: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct ScanResult {
    pub total_found: usize,
    pub added_or_updated: usize,
    pub skipped_unchanged: usize,
    pub removed_missing: usize,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct BatchResult {
    pub total: usize,
    pub succeeded: usize,
    pub failed: usize,
}
