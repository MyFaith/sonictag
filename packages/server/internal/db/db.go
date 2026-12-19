package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MyFaith/sonictag/packages/server/internal/models"
	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

type AppDatabase struct {
	mu   sync.Mutex
	sql  *sql.DB
	path string
}

type UpsertScannedTrackInput struct {
	SourcePath    string
	RelativePath  string
	FileName      string
	Ext           string
	FileSize      int64
	MtimeMs       float64
	Status        string
	OriginalMeta  models.TrackMetadata
	AlbumGroupKey string
}

type TrackListFilters struct {
	Status string
	Search string
	Source string
}

func defaultDBPath() string {
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	return filepath.Join(cwd, "data", "sonictag.db")
}

func Open(dbPath string) (*AppDatabase, error) {
	resolved := strings.TrimSpace(dbPath)
	if resolved == "" {
		resolved = strings.TrimSpace(os.Getenv("SONICTAG_DB_PATH"))
	}
	if resolved == "" {
		resolved = defaultDBPath()
	}

	dsn := resolved
	if resolved != ":memory:" {
		parent := filepath.Dir(resolved)
		if parent != "" && parent != "." {
			if err := os.MkdirAll(parent, 0o755); err != nil {
				return nil, fmt.Errorf("create DB directory %s: %w", parent, err)
			}
		}
		dsn = resolved + "?_pragma=busy_timeout(5000)"
	}

	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open SQLite %s: %w", resolved, err)
	}
	sqlDB.SetMaxOpenConns(1)

	d := &AppDatabase{sql: sqlDB, path: resolved}
	if err := d.initSchema(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	return d, nil
}

func (d *AppDatabase) Close() error {
	return d.sql.Close()
}

func (d *AppDatabase) initSchema() error {
	d.mu.Lock()
	defer d.mu.Unlock()

	schema := `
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
	`
	if _, err := d.sql.Exec(schema); err != nil {
		return err
	}

	hasAiAudit, err := d.hasColumnLocked("tracks", "ai_audit")
	if err != nil {
		return err
	}
	if !hasAiAudit {
		if _, err := d.sql.Exec("ALTER TABLE tracks ADD COLUMN ai_audit TEXT"); err != nil {
			return err
		}
	}

	hasDetails, err := d.hasColumnLocked("task_history", "details")
	if err != nil {
		return err
	}
	if !hasDetails {
		if _, err := d.sql.Exec("ALTER TABLE task_history ADD COLUMN details TEXT NOT NULL DEFAULT '[]'"); err != nil {
			return err
		}
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = d.sql.Exec(`
		UPDATE task_history
		SET status = 'failed',
		    finished_at = COALESCE(finished_at, ?),
		    summary = CASE
		      WHEN summary LIKE '%服务重启%' THEN summary
		      ELSE summary || '（服务重启，任务已中断）'
		    END
		WHERE status = 'running'`, now)
	return err
}

func (d *AppDatabase) hasColumnLocked(table, col string) (bool, error) {
	rows, err := d.sql.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err == nil {
			if name == col {
				return true, nil
			}
		}
	}
	return false, rows.Err()
}

func safeInt64(val any, fallback int64) int64 {
	switch v := val.(type) {
	case float64:
		if !math.IsNaN(v) && !math.IsInf(v, 0) {
			return int64(math.Round(v))
		}
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return int64(math.Round(f))
		}
	case int64:
		return v
	case int:
		return int64(v)
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return i
		}
		if f, err := v.Float64(); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return int64(math.Round(f))
		}
	}
	return fallback
}

func clampInt64(v, lo, hi int64) int64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func normalizeAiSettings(base models.AiSettings, patch map[string]any) models.AiSettings {
	out := base
	if patch == nil {
		return out
	}
	if v, ok := patch["enabled"].(bool); ok {
		out.Enabled = v
	}
	if v, ok := patch["apiType"].(string); ok {
		if v == "anthropic" || v == "openai-responses" || v == "openai" {
			out.APIType = v
		}
	}
	if v, ok := patch["baseUrl"].(string); ok {
		out.BaseURL = strings.TrimSpace(v)
	}
	if v, ok := patch["apiKey"].(string); ok {
		out.APIKey = strings.TrimSpace(v)
	}
	if v, ok := patch["model"].(string); ok {
		out.Model = strings.TrimSpace(v)
	}
	if v, ok := patch["mode"].(string); ok {
		if v == "always" || v == "fallback" {
			out.Mode = v
		}
	}
	return out
}

func normalizeAutomationSettings(base models.AutomationSettings, patch map[string]any) models.AutomationSettings {
	out := base
	if patch == nil {
		return out
	}
	if v, ok := patch["enabled"].(bool); ok {
		out.Enabled = v
	}
	if scan, ok := patch["autoScan"].(map[string]any); ok {
		if v, ok := scan["enabled"].(bool); ok {
			out.AutoScan.Enabled = v
		}
		if v, ok := scan["mode"].(string); ok {
			if v == "watch" || v == "poll" || v == "both" {
				out.AutoScan.Mode = v
			} else {
				out.AutoScan.Mode = "both"
			}
		}
		if raw, exists := scan["intervalMinutes"]; exists {
			out.AutoScan.IntervalMinutes = clampInt64(safeInt64(raw, 10), 1, 1440)
		}
		if raw, exists := scan["settleDelaySeconds"]; exists {
			out.AutoScan.SettleDelaySeconds = clampInt64(safeInt64(raw, 15), 3, 300)
		}
		if v, ok := scan["runOnStartup"].(bool); ok {
			out.AutoScan.RunOnStartup = v
		}
	}
	if scrape, ok := patch["autoScrape"].(map[string]any); ok {
		if v, ok := scrape["enabled"].(bool); ok {
			out.AutoScrape.Enabled = v
		}
		if v, ok := scrape["scope"].(string); ok {
			if v == "all_pending" {
				out.AutoScrape.Scope = "all_pending"
			} else {
				out.AutoScrape.Scope = "new_only"
			}
		}
		if raw, exists := scrape["maxPerRun"]; exists {
			out.AutoScrape.MaxPerRun = clampInt64(safeInt64(raw, 0), 0, 5000)
		}
		if v, ok := scrape["skipFailed"].(bool); ok {
			out.AutoScrape.SkipFailed = v
		}
	}
	if org, ok := patch["autoOrganize"].(map[string]any); ok {
		if v, ok := org["enabled"].(bool); ok {
			out.AutoOrganize.Enabled = v
		}
		if v, ok := org["scope"].(string); ok {
			if v == "all_pending" {
				out.AutoOrganize.Scope = "all_pending"
			} else {
				out.AutoOrganize.Scope = "new_only"
			}
		}
		if raw, exists := org["minMatchScore"]; exists {
			out.AutoOrganize.MinMatchScore = clampInt64(safeInt64(raw, 0), 0, 100)
		}
		if v, ok := org["requireCover"].(bool); ok {
			out.AutoOrganize.RequireCover = v
		}
		if v, ok := org["requireLyrics"].(bool); ok {
			out.AutoOrganize.RequireLyrics = v
		}
		if raw, exists := org["maxPerRun"]; exists {
			out.AutoOrganize.MaxPerRun = clampInt64(safeInt64(raw, 0), 0, 5000)
		}
	}
	return out
}

func mergeSettingsMap(base models.AppSettings, patch map[string]any) models.AppSettings {
	baseBytes, _ := json.Marshal(base)
	baseMap := map[string]any{}
	_ = json.Unmarshal(baseBytes, &baseMap)

	for k, v := range patch {
		if k == "scrapeFields" {
			if sfPatch, ok := v.(map[string]any); ok {
				sfBase, ok2 := baseMap["scrapeFields"].(map[string]any)
				if !ok2 {
					sfBase = map[string]any{}
				}
				for sk, sv := range sfPatch {
					sfBase[sk] = sv
				}
				baseMap["scrapeFields"] = sfBase
				continue
			}
		}
		if k == "ai" || k == "automation" {
			continue
		}
		baseMap[k] = v
	}

	mergedBytes, _ := json.Marshal(baseMap)
	merged := base
	_ = json.Unmarshal(mergedBytes, &merged)

	if aiPatch, ok := patch["ai"].(map[string]any); ok {
		merged.Ai = normalizeAiSettings(base.Ai, aiPatch)
	} else {
		merged.Ai = base.Ai
	}
	if autoPatch, ok := patch["automation"].(map[string]any); ok {
		merged.Automation = normalizeAutomationSettings(base.Automation, autoPatch)
	} else {
		merged.Automation = base.Automation
	}

	if strings.TrimSpace(merged.PathTemplate) == "" {
		parts := []string{}
		if merged.FolderTemplate != nil {
			if t := strings.TrimSpace(*merged.FolderTemplate); t != "" {
				parts = append(parts, t)
			}
		}
		if merged.FileTemplate != nil {
			if t := strings.TrimSpace(*merged.FileTemplate); t != "" {
				parts = append(parts, t)
			}
		}
		if len(parts) == 0 {
			merged.PathTemplate = models.DefaultPathTemplate
		} else {
			merged.PathTemplate = strings.Join(parts, "/")
		}
	}
	if len(merged.SourcePriority) == 0 {
		merged.SourcePriority = models.DefaultSourcePriority()
	}
	if len(merged.EnabledSources) == 0 {
		merged.EnabledSources = models.DefaultEnabledSources()
	}
	if merged.OrganizeMode == "hardlink" {
		merged.MetadataWriteMode = "sidecar"
		merged.HardlinkPtSafe = true
	}
	return merged
}

func (d *AppDatabase) getSettingsLocked() models.AppSettings {
	defaults := models.DefaultAppSettings()
	var raw string
	err := d.sql.QueryRow("SELECT value FROM settings WHERE key = 'app_settings'").Scan(&raw)
	if err != nil {
		return defaults
	}
	patch := map[string]any{}
	if err := json.Unmarshal([]byte(raw), &patch); err != nil {
		return defaults
	}
	return mergeSettingsMap(defaults, patch)
}

func (d *AppDatabase) GetSettings() models.AppSettings {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.getSettingsLocked()
}

func (d *AppDatabase) SaveSettings(patch map[string]any) models.AppSettings {
	d.mu.Lock()
	defer d.mu.Unlock()
	current := d.getSettingsLocked()
	merged := mergeSettingsMap(current, patch)
	data, _ := json.Marshal(merged)
	_, _ = d.sql.Exec(`
		INSERT INTO settings (key, value) VALUES ('app_settings', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, string(data))
	return merged
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanTrackRow(s rowScanner) (*models.TrackRecord, error) {
	var (
		t              models.TrackRecord
		origMetaStr    string
		scrMetaStr     sql.NullString
		matchedSrc     sql.NullString
		targetPath     sql.NullString
		organizedAt    sql.NullString
		organizeMode   sql.NullString
		lastError      sql.NullString
		candidatesStr  string
		aiAuditStr     sql.NullString
	)
	err := s.Scan(
		&t.ID,
		&t.SourcePath,
		&t.RelativePath,
		&t.FileName,
		&t.Ext,
		&t.FileSize,
		&t.MtimeMs,
		&t.Status,
		&origMetaStr,
		&scrMetaStr,
		&matchedSrc,
		&t.AlbumGroupKey,
		&targetPath,
		&organizedAt,
		&organizeMode,
		&lastError,
		&candidatesStr,
		&aiAuditStr,
		&t.CreatedAt,
		&t.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(origMetaStr), &t.OriginalMeta)
	if scrMetaStr.Valid && scrMetaStr.String != "" {
		var m models.TrackMetadata
		if json.Unmarshal([]byte(scrMetaStr.String), &m) == nil {
			t.ScrapedMeta = &m
		}
	}
	if matchedSrc.Valid {
		v := matchedSrc.String
		t.MatchedSource = &v
	}
	if targetPath.Valid {
		v := targetPath.String
		t.TargetPath = &v
	}
	if organizedAt.Valid {
		v := organizedAt.String
		t.OrganizedAt = &v
	}
	if organizeMode.Valid {
		v := organizeMode.String
		t.OrganizeMode = &v
	}
	if lastError.Valid {
		v := lastError.String
		t.LastError = &v
	}
	t.Candidates = []models.ScrapeCandidate{}
	if candidatesStr != "" {
		var cands []models.ScrapeCandidate
		if json.Unmarshal([]byte(candidatesStr), &cands) == nil && cands != nil {
			t.Candidates = cands
		}
	}
	if aiAuditStr.Valid && aiAuditStr.String != "" {
		var aud models.AiAuditResult
		if json.Unmarshal([]byte(aiAuditStr.String), &aud) == nil {
			t.AiAudit = &aud
		}
	}
	return &t, nil
}

const trackColumns = `id, source_path, relative_path, file_name, ext, file_size, mtime_ms, status,
	original_meta, scraped_meta, matched_source, album_group_key, target_path, organized_at,
	organize_mode, last_error, candidates, ai_audit, created_at, updated_at`

func (d *AppDatabase) ListTracks(filters TrackListFilters) []models.TrackRecord {
	d.mu.Lock()
	defer d.mu.Unlock()

	clauses := []string{}
	args := []any{}
	if filters.Status != "" && filters.Status != "all" {
		clauses = append(clauses, "status = ?")
		args = append(args, filters.Status)
	}
	if filters.Source != "" && filters.Source != "all" {
		clauses = append(clauses, "matched_source = ?")
		args = append(args, filters.Source)
	}
	if trimmed := strings.TrimSpace(filters.Search); trimmed != "" {
		q := "%" + strings.ToLower(trimmed) + "%"
		clauses = append(clauses, "(LOWER(file_name) LIKE ? OR LOWER(relative_path) LIKE ? OR LOWER(original_meta) LIKE ? OR LOWER(COALESCE(scraped_meta, '')) LIKE ?)")
		args = append(args, q, q, q, q)
	}

	whereSQL := ""
	if len(clauses) > 0 {
		whereSQL = "WHERE " + strings.Join(clauses, " AND ")
	}
	query := fmt.Sprintf(`SELECT %s FROM tracks %s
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
		  file_name ASC`, trackColumns, whereSQL)

	rows, err := d.sql.Query(query, args...)
	if err != nil {
		return []models.TrackRecord{}
	}
	defer rows.Close()

	out := []models.TrackRecord{}
	for rows.Next() {
		t, err := scanTrackRow(rows)
		if err == nil && t != nil {
			out = append(out, *t)
		}
	}
	return out
}

func (d *AppDatabase) getTrackByIDLocked(id string) *models.TrackRecord {
	row := d.sql.QueryRow("SELECT "+trackColumns+" FROM tracks WHERE id = ?", id)
	t, err := scanTrackRow(row)
	if err != nil {
		return nil
	}
	return t
}

func (d *AppDatabase) GetTrackByID(id string) *models.TrackRecord {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.getTrackByIDLocked(id)
}

func (d *AppDatabase) getTrackBySourcePathLocked(sourcePath string) *models.TrackRecord {
	row := d.sql.QueryRow("SELECT "+trackColumns+" FROM tracks WHERE source_path = ?", sourcePath)
	t, err := scanTrackRow(row)
	if err != nil {
		return nil
	}
	return t
}

func (d *AppDatabase) GetTrackBySourcePath(sourcePath string) *models.TrackRecord {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.getTrackBySourcePathLocked(sourcePath)
}

func (d *AppDatabase) UpsertScannedTrack(input UpsertScannedTrackInput) models.TrackRecord {
	d.mu.Lock()
	defer d.mu.Unlock()

	now := time.Now().UTC().Format(time.RFC3339Nano)
	metaBytes, _ := json.Marshal(input.OriginalMeta)
	metaJSON := string(metaBytes)

	if existing := d.getTrackBySourcePathLocked(input.SourcePath); existing != nil {
		_, _ = d.sql.Exec(`
			UPDATE tracks SET
			  relative_path = ?,
			  file_name = ?,
			  ext = ?,
			  file_size = ?,
			  mtime_ms = ?,
			  original_meta = ?,
			  album_group_key = ?,
			  status = CASE WHEN status = 'organized' THEN status ELSE ? END,
			  updated_at = ?
			WHERE id = ?`,
			input.RelativePath, input.FileName, input.Ext, input.FileSize,
			input.MtimeMs, metaJSON, input.AlbumGroupKey, input.Status, now, existing.ID,
		)
		if updated := d.getTrackByIDLocked(existing.ID); updated != nil {
			return *updated
		}
		return *existing
	}

	id := uuid.NewString()
	_, _ = d.sql.Exec(`
		INSERT INTO tracks (
		  id, source_path, relative_path, file_name, ext, file_size, mtime_ms,
		  status, original_meta, scraped_meta, matched_source, album_group_key,
		  target_path, organized_at, organize_mode, last_error, candidates,
		  created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, NULL, ?, NULL, NULL, NULL, NULL, '[]', ?, ?)`,
		id, input.SourcePath, input.RelativePath, input.FileName, input.Ext,
		input.FileSize, input.MtimeMs, input.Status, metaJSON, input.AlbumGroupKey, now, now,
	)
	if created := d.getTrackByIDLocked(id); created != nil {
		return *created
	}
	return models.TrackRecord{ID: id}
}

func nullableStr(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func (d *AppDatabase) UpdateTrackScrapeResult(
	id, status string,
	scrapedMeta *models.TrackMetadata,
	matchedSource *string,
	candidates []models.ScrapeCandidate,
	lastError *string,
) *models.TrackRecord {
	d.mu.Lock()
	defer d.mu.Unlock()

	now := time.Now().UTC().Format(time.RFC3339Nano)
	var scrapedJSON any
	if scrapedMeta != nil {
		if b, err := json.Marshal(scrapedMeta); err == nil {
			scrapedJSON = string(b)
		}
	}
	if candidates == nil {
		candidates = []models.ScrapeCandidate{}
	}
	candBytes, _ := json.Marshal(candidates)

	_, _ = d.sql.Exec(`
		UPDATE tracks SET
		  status = ?,
		  scraped_meta = ?,
		  matched_source = ?,
		  candidates = ?,
		  last_error = ?,
		  updated_at = ?
		WHERE id = ?`,
		status, scrapedJSON, nullableStr(matchedSource), string(candBytes), nullableStr(lastError), now, id,
	)
	return d.getTrackByIDLocked(id)
}

func (d *AppDatabase) UpdateTrackOrganizeResult(
	id, status string,
	targetPath, organizeMode, organizedAt, lastError *string,
) *models.TrackRecord {
	d.mu.Lock()
	defer d.mu.Unlock()

	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, _ = d.sql.Exec(`
		UPDATE tracks SET
		  status = ?,
		  target_path = ?,
		  organize_mode = ?,
		  organized_at = ?,
		  last_error = ?,
		  updated_at = ?
		WHERE id = ?`,
		status, nullableStr(targetPath), nullableStr(organizeMode), nullableStr(organizedAt), nullableStr(lastError), now, id,
	)
	return d.getTrackByIDLocked(id)
}

func (d *AppDatabase) UpdateTrackAiAudit(id string, audit *models.AiAuditResult) *models.TrackRecord {
	d.mu.Lock()
	defer d.mu.Unlock()

	now := time.Now().UTC().Format(time.RFC3339Nano)
	var auditJSON any
	if audit != nil {
		if b, err := json.Marshal(audit); err == nil {
			auditJSON = string(b)
		}
	}
	_, _ = d.sql.Exec("UPDATE tracks SET ai_audit = ?, updated_at = ? WHERE id = ?", auditJSON, now, id)
	return d.getTrackByIDLocked(id)
}

func (d *AppDatabase) DeleteMissingSourcePaths(existingPaths map[string]struct{}) int {
	d.mu.Lock()
	defer d.mu.Unlock()

	type row struct {
		id, sourcePath, status string
		organizeMode           sql.NullString
	}
	rows, err := d.sql.Query("SELECT id, source_path, status, organize_mode FROM tracks")
	if err != nil {
		return 0
	}
	items := []row{}
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.sourcePath, &r.status, &r.organizeMode); err == nil {
			items = append(items, r)
		}
	}
	_ = rows.Close()

	removed := 0
	for _, r := range items {
		if r.status == "organized" && r.organizeMode.Valid && r.organizeMode.String == "move" {
			continue
		}
		if _, ok := existingPaths[r.sourcePath]; !ok {
			if _, err := d.sql.Exec("DELETE FROM tracks WHERE id = ?", r.id); err == nil {
				removed++
			}
		}
	}
	return removed
}

func (d *AppDatabase) GetLibraryStats() models.LibraryStats {
	d.mu.Lock()
	defer d.mu.Unlock()

	var stats models.LibraryStats
	rows, err := d.sql.Query("SELECT status, COUNT(*) FROM tracks GROUP BY status")
	if err != nil {
		return stats
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var cnt int64
		if err := rows.Scan(&status, &cnt); err == nil {
			stats.Total += cnt
			switch status {
			case "pending_scrape":
				stats.PendingScrape = cnt
			case "pending_organize":
				stats.PendingOrganize = cnt
			case "organized":
				stats.Organized = cnt
			case "error":
				stats.Error = cnt
			}
		}
	}
	return stats
}

func (d *AppDatabase) GetAlbumPreferredSource(albumGroupKey string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var pref string
	if err := d.sql.QueryRow("SELECT preferred_source FROM album_sources WHERE album_group_key = ?", albumGroupKey).Scan(&pref); err != nil {
		return ""
	}
	return pref
}

func (d *AppDatabase) SetAlbumPreferredSource(albumGroupKey, sourceID string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, _ = d.sql.Exec(`
		INSERT INTO album_sources (album_group_key, preferred_source, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(album_group_key) DO UPDATE SET
		  preferred_source = excluded.preferred_source,
		  updated_at = excluded.updated_at`, albumGroupKey, sourceID, now)
}

func (d *AppDatabase) GetMaxDiscForAlbumGroup(albumGroupKey string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	rows, err := d.sql.Query("SELECT original_meta, scraped_meta FROM tracks WHERE album_group_key = ?", albumGroupKey)
	if err != nil {
		return 1
	}
	defer rows.Close()
	maxDisc := 1
	for rows.Next() {
		var origStr string
		var scrStr sql.NullString
		if err := rows.Scan(&origStr, &scrStr); err != nil {
			continue
		}
		var orig models.TrackMetadata
		_ = json.Unmarshal([]byte(origStr), &orig)
		disc := 1
		if orig.DiscNumber != nil {
			disc = *orig.DiscNumber
		}
		if scrStr.Valid && scrStr.String != "" {
			var scr models.TrackMetadata
			if json.Unmarshal([]byte(scrStr.String), &scr) == nil && scr.DiscNumber != nil {
				disc = *scr.DiscNumber
			}
		}
		if disc > maxDisc {
			maxDisc = disc
		}
	}
	return maxDisc
}

func (d *AppDatabase) GetMajorityCoverURLForAlbumGroup(albumGroupKey string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	rows, err := d.sql.Query("SELECT original_meta, scraped_meta FROM tracks WHERE album_group_key = ?", albumGroupKey)
	if err != nil {
		return ""
	}
	defer rows.Close()

	counts := map[string]int{}
	for rows.Next() {
		var origStr string
		var scrStr sql.NullString
		if err := rows.Scan(&origStr, &scrStr); err != nil {
			continue
		}
		var orig models.TrackMetadata
		_ = json.Unmarshal([]byte(origStr), &orig)
		url := models.DerefStr(orig.CoverURL)
		if scrStr.Valid && scrStr.String != "" {
			var scr models.TrackMetadata
			if json.Unmarshal([]byte(scrStr.String), &scr) == nil && scr.CoverURL != nil {
				url = *scr.CoverURL
			}
		}
		if trimmed := strings.TrimSpace(url); trimmed != "" {
			counts[trimmed]++
		}
	}
	if len(counts) == 0 {
		return ""
	}
	type pair struct {
		url   string
		count int
	}
	list := make([]pair, 0, len(counts))
	for u, c := range counts {
		list = append(list, pair{u, c})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].count != list[j].count {
			return list[i].count > list[j].count
		}
		ai := strings.Contains(list[i].url, "coverartarchive.org")
		aj := strings.Contains(list[j].url, "coverartarchive.org")
		if ai != aj {
			return !ai
		}
		return list[i].url < list[j].url
	})
	return list[0].url
}

func (d *AppDatabase) CreateTaskHistory(taskType, summary string) models.TaskHistoryItem {
	d.mu.Lock()
	defer d.mu.Unlock()
	id := uuid.NewString()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, _ = d.sql.Exec(`
		INSERT INTO task_history (id, type, status, summary, processed, succeeded, failed, started_at, finished_at, details)
		VALUES (?, ?, 'running', ?, 0, 0, 0, ?, NULL, '[]')`, id, taskType, summary, now)
	return models.TaskHistoryItem{
		ID:        id,
		TaskType:  taskType,
		Status:    "running",
		Summary:   summary,
		StartedAt: now,
		Details:   []models.TaskLogEntry{},
	}
}

func (d *AppDatabase) AppendTaskLogEntry(taskID string, entry models.TaskLogEntry) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if entry.ID == "" {
		entry.ID = uuid.NewString()
	}
	if entry.Timestamp == "" {
		entry.Timestamp = time.Now().UTC().Format(time.RFC3339Nano)
	}
	var detailsStr string
	if err := d.sql.QueryRow("SELECT details FROM task_history WHERE id = ?", taskID).Scan(&detailsStr); err != nil {
		return
	}
	current := []models.TaskLogEntry{}
	_ = json.Unmarshal([]byte(detailsStr), &current)
	current = append(current, entry)
	if len(current) > 500 {
		current = current[len(current)-500:]
	}
	if b, err := json.Marshal(current); err == nil {
		_, _ = d.sql.Exec("UPDATE task_history SET details = ? WHERE id = ?", string(b), taskID)
	}
}

func (d *AppDatabase) FinishTaskHistory(id, status, summary string, processed, succeeded, failed int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, _ = d.sql.Exec(`
		UPDATE task_history SET
		  status = ?,
		  summary = ?,
		  processed = ?,
		  succeeded = ?,
		  failed = ?,
		  finished_at = ?
		WHERE id = ?`, status, summary, int64(processed), int64(succeeded), int64(failed), now, id)
}

func (d *AppDatabase) ListTaskHistory(limit int) []models.TaskHistoryItem {
	d.mu.Lock()
	defer d.mu.Unlock()
	rows, err := d.sql.Query("SELECT id, type, status, summary, processed, succeeded, failed, started_at, finished_at, details FROM task_history ORDER BY started_at DESC LIMIT ?", limit)
	if err != nil {
		return []models.TaskHistoryItem{}
	}
	defer rows.Close()
	out := []models.TaskHistoryItem{}
	for rows.Next() {
		var (
			item       models.TaskHistoryItem
			finishedAt sql.NullString
			detailsStr sql.NullString
		)
		if err := rows.Scan(
			&item.ID, &item.TaskType, &item.Status, &item.Summary,
			&item.Processed, &item.Succeeded, &item.Failed,
			&item.StartedAt, &finishedAt, &detailsStr,
		); err != nil {
			continue
		}
		if finishedAt.Valid {
			v := finishedAt.String
			item.FinishedAt = &v
		}
		item.Details = []models.TaskLogEntry{}
		if detailsStr.Valid && detailsStr.String != "" {
			var det []models.TaskLogEntry
			if json.Unmarshal([]byte(detailsStr.String), &det) == nil && det != nil {
				item.Details = det
			}
		}
		out = append(out, item)
	}
	return out
}

func (d *AppDatabase) ClearTaskHistory() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	res, err := d.sql.Exec("DELETE FROM task_history WHERE status != 'running'")
	if err != nil {
		return 0
	}
	n, _ := res.RowsAffected()
	return int(n)
}

// ---- Auth Config & Sessions ----

func (d *AppDatabase) GetAuthConfig() *models.StoredAuthConfig {
	d.mu.Lock()
	defer d.mu.Unlock()
	var raw string
	if err := d.sql.QueryRow("SELECT value FROM settings WHERE key = 'auth_config'").Scan(&raw); err != nil {
		return nil
	}
	var cfg models.StoredAuthConfig
	if json.Unmarshal([]byte(raw), &cfg) != nil {
		return nil
	}
	if cfg.PasswordHash == "" || cfg.PasswordSalt == "" {
		return nil
	}
	return &cfg
}

func (d *AppDatabase) SaveAuthConfig(cfg models.StoredAuthConfig) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if b, err := json.Marshal(cfg); err == nil {
		_, _ = d.sql.Exec(`
			INSERT INTO settings (key, value) VALUES ('auth_config', ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, string(b))
	}
}

func (d *AppDatabase) CreateAuthSession(tokenHash, expiresAt string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, _ = d.sql.Exec("DELETE FROM auth_sessions WHERE expires_at <= ?", now)
	_, _ = d.sql.Exec("INSERT INTO auth_sessions (token_hash, created_at, expires_at) VALUES (?, ?, ?)", tokenHash, now, expiresAt)
}

func (d *AppDatabase) HasValidAuthSession(tokenHash string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	var one int
	return d.sql.QueryRow("SELECT 1 FROM auth_sessions WHERE token_hash = ? AND expires_at > ?", tokenHash, now).Scan(&one) == nil
}

func (d *AppDatabase) DeleteAuthSession(tokenHash string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, _ = d.sql.Exec("DELETE FROM auth_sessions WHERE token_hash = ?", tokenHash)
}

func (d *AppDatabase) ClearAllAuthSessions() {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, _ = d.sql.Exec("DELETE FROM auth_sessions")
}
