package server

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/MyFaith/sonictag/packages/server/internal/ai"
	"github.com/MyFaith/sonictag/packages/server/internal/aiaudit"
	"github.com/MyFaith/sonictag/packages/server/internal/auth"
	"github.com/MyFaith/sonictag/packages/server/internal/automation"
	"github.com/MyFaith/sonictag/packages/server/internal/db"
	"github.com/MyFaith/sonictag/packages/server/internal/envcheck"
	"github.com/MyFaith/sonictag/packages/server/internal/events"
	"github.com/MyFaith/sonictag/packages/server/internal/models"
	"github.com/MyFaith/sonictag/packages/server/internal/organizer"
	"github.com/MyFaith/sonictag/packages/server/internal/scanner"
	"github.com/MyFaith/sonictag/packages/server/internal/scraper"
	"github.com/MyFaith/sonictag/packages/server/internal/template"
	"github.com/MyFaith/sonictag/packages/server/internal/version"
)

type App struct {
	DB          *db.AppDatabase
	Events      *events.EventHub
	Automation  *automation.Manager
	DisableAuth bool
	WebFS       fs.FS
	Handler     http.Handler
}

var publicAPIPaths = map[string]struct{}{
	"/api/health":      {},
	"/api/version":     {},
	"/api/auth/status": {},
	"/api/auth/setup":  {},
	"/api/auth/login":  {},
	"/api/auth/logout": {},
}

func CreateApp(dbPath string, disableAuth bool) (*App, error) {
	return CreateAppWithWebFS(dbPath, disableAuth, nil)
}

func CreateAppWithWebFS(dbPath string, disableAuth bool, webFS fs.FS) (*App, error) {
	database, err := db.Open(dbPath)
	if err != nil {
		return nil, err
	}
	hub := events.New()
	autoMgr := automation.New(database, hub)

	if webFS != nil {
		if _, err := fs.Stat(webFS, "index.html"); err != nil {
			webFS = nil
		}
	}

	app := &App{
		DB:          database,
		Events:      hub,
		Automation:  autoMgr,
		DisableAuth: disableAuth,
		WebFS:       webFS,
	}
	app.Handler = app.buildHandler()
	return app, nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func readJSON(r *http.Request, target any) error {
	if r.Body == nil {
		return io.EOF
	}
	defer r.Body.Close()
	body, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return io.EOF
	}
	return json.Unmarshal(body, target)
}

func extractClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if first := strings.TrimSpace(strings.Split(xff, ",")[0]); first != "" {
			return first
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	return "127.0.0.1"
}

func (a *App) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		} else {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Requested-With")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *App) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.DisableAuth {
			next.ServeHTTP(w, r)
			return
		}
		path := r.URL.Path
		if !strings.HasPrefix(path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		if _, isPublic := publicAPIPaths[path]; isPublic {
			next.ServeHTTP(w, r)
			return
		}
		if a.DB.GetAuthConfig() == nil {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error": "尚未设置访问密码，请先设置密码",
				"code":  "PASSWORD_SETUP_REQUIRED",
			})
			return
		}
		if !auth.IsRequestAuthenticated(a.DB, r) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error": "请先登录",
				"code":  "UNAUTHORIZED",
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func findWebDist() string {
	candidates := []string{
		filepath.Join("packages", "web", "dist"),
		filepath.Join("..", "web", "dist"),
		"/app/packages/web/dist",
	}
	for _, c := range candidates {
		if info, err := os.Stat(filepath.Join(c, "index.html")); err == nil && !info.IsDir() {
			return c
		}
	}
	return ""
}

func (a *App) buildHandler() http.Handler {
	mux := http.NewServeMux()

	// Health / Version / Env
	mux.HandleFunc("GET /api/health", a.handleHealth)
	mux.HandleFunc("GET /api/version", a.handleVersion)
	mux.HandleFunc("GET /api/environment", a.handleEnvironment)

	// Auth
	mux.HandleFunc("GET /api/auth/status", a.handleAuthStatus)
	mux.HandleFunc("POST /api/auth/setup", a.handleAuthSetup)
	mux.HandleFunc("POST /api/auth/login", a.handleAuthLogin)
	mux.HandleFunc("POST /api/auth/logout", a.handleAuthLogout)
	mux.HandleFunc("POST /api/auth/change-password", a.handleAuthChangePassword)

	// Settings / Automation / FS / Tasks
	mux.HandleFunc("GET /api/settings", a.handleGetSettings)
	mux.HandleFunc("PUT /api/settings", a.handlePutSettings)
	mux.HandleFunc("POST /api/settings/ai/test", a.handleTestAi)
	mux.HandleFunc("POST /api/settings/preview-template", a.handlePreviewTemplate)
	mux.HandleFunc("GET /api/automation/status", a.handleAutomationStatus)
	mux.HandleFunc("POST /api/automation/run-now", a.handleAutomationRunNow)
	mux.HandleFunc("GET /api/fs/browse", a.handleFSBrowse)
	mux.HandleFunc("GET /api/tasks", a.handleListTasks)
	mux.HandleFunc("DELETE /api/tasks", a.handleClearTasks)
	mux.HandleFunc("GET /api/tasks/active", a.handleActiveTasks)

	// SSE
	mux.HandleFunc("GET /api/events", a.handleSSEEvents)

	// Tracks & Audit
	mux.HandleFunc("GET /api/tracks", a.handleListTracks)
	mux.HandleFunc("POST /api/tracks/scan", a.handleScanTracks)
	mux.HandleFunc("POST /api/tracks/scrape-all", a.handleScrapeAll)
	mux.HandleFunc("POST /api/tracks/organize-all", a.handleOrganizeAll)
	mux.HandleFunc("POST /api/tracks/undo-organize-all", a.handleUndoOrganizeAll)
	mux.HandleFunc("GET /api/tracks/{id}", a.handleGetTrack)
	mux.HandleFunc("POST /api/tracks/{id}/scrape", a.handleScrapeSingle)
	mux.HandleFunc("POST /api/tracks/{id}/apply-candidate", a.handleApplyCandidate)
	mux.HandleFunc("PATCH /api/tracks/{id}/metadata", a.handlePatchMetadata)
	mux.HandleFunc("POST /api/tracks/{id}/organize", a.handleOrganizeSingle)
	mux.HandleFunc("POST /api/tracks/{id}/undo-organize", a.handleUndoOrganizeSingle)
	mux.HandleFunc("POST /api/tracks/{id}/audit", a.handleAuditSingle)
	mux.HandleFunc("GET /api/audit/tracks", a.handleListAuditTracks)
	mux.HandleFunc("POST /api/audit/check", a.handleAuditBatch)

	// SPA static file fallback (prefer embedded WebFS for standalone binary)
	if a.WebFS != nil {
		staticMimeTypes := map[string]string{
			".html":  "text/html; charset=utf-8",
			".js":    "application/javascript; charset=utf-8",
			".css":   "text/css; charset=utf-8",
			".svg":   "image/svg+xml",
			".png":   "image/png",
			".jpg":   "image/jpeg",
			".jpeg":  "image/jpeg",
			".webp":  "image/webp",
			".woff2": "font/woff2",
			".json":  "application/json; charset=utf-8",
			".ico":   "image/x-icon",
		}
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "Not found"})
				return
			}
			cleaned := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
			if cleaned == "" {
				cleaned = "index.html"
			}
			target := cleaned
			if info, err := fs.Stat(a.WebFS, target); err != nil || info.IsDir() {
				if strings.HasPrefix(r.URL.Path, "/assets/") {
					http.NotFound(w, r)
					return
				}
				target = "index.html"
			}
			data, err := fs.ReadFile(a.WebFS, target)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			ext := strings.ToLower(path.Ext(target))
			if ct, ok := staticMimeTypes[ext]; ok {
				w.Header().Set("Content-Type", ct)
			} else {
				w.Header().Set("Content-Type", "application/octet-stream")
			}
			if ext == ".html" {
				w.Header().Set("Cache-Control", "no-cache")
			} else if strings.HasPrefix(r.URL.Path, "/assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			w.WriteHeader(http.StatusOK)
			if r.Method != http.MethodHead {
				_, _ = w.Write(data)
			}
		})
	} else if webDist := findWebDist(); webDist != "" {
		fileServer := http.FileServer(http.Dir(webDist))
		indexPath := filepath.Join(webDist, "index.html")
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "Not found"})
				return
			}
			clean := filepath.Clean(strings.TrimPrefix(r.URL.Path, "/"))
			target := filepath.Join(webDist, clean)
			if info, err := os.Stat(target); err == nil && !info.IsDir() {
				fileServer.ServeHTTP(w, r)
				return
			}
			http.ServeFile(w, r, indexPath)
		})
	}

	return a.corsMiddleware(a.authMiddleware(mux))
}

// ---- Handlers ----

func (a *App) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":    "ok",
		"service":   "sonictag",
		"timestamp": time.Now().UTC().Format(time.RFC3339Nano),
	})
}

func (a *App) handleVersion(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"version": version.GetCurrentVersion(),
	})
}

func (a *App) handleEnvironment(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"environment": envcheck.RunEnvironmentChecks(),
	})
}

// ---- Auth Handlers ----

func (a *App) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, auth.GetAuthStatus(a.DB, r))
}

func (a *App) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	if a.DB.GetAuthConfig() != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "访问密码已设置，请使用登录或修改密码功能"})
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求参数无效"})
		return
	}
	if errMsg := auth.ValidatePasswordStrength(body.Password); errMsg != "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": errMsg})
		return
	}

	hash, salt := auth.HashPassword(body.Password, "")
	updatedAt := time.Now().UTC().Format(time.RFC3339Nano)
	a.DB.SaveAuthConfig(models.StoredAuthConfig{
		PasswordHash: hash,
		PasswordSalt: salt,
		UpdatedAt:    updatedAt,
	})
	a.DB.ClearAllAuthSessions()
	cookie := auth.IssueSessionCookie(a.DB, r)
	w.Header().Set("Set-Cookie", cookie)
	writeJSON(w, http.StatusOK, map[string]any{
		"needsPasswordSetup": false,
		"authenticated":      true,
		"passwordUpdatedAt":  updatedAt,
	})
}

func (a *App) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	cfg := a.DB.GetAuthConfig()
	if cfg == nil {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error": "尚未设置访问密码，请先设置密码",
			"code":  "PASSWORD_SETUP_REQUIRED",
		})
		return
	}
	ip := extractClientIP(r)
	if ok, retrySecs := auth.CheckLoginRateLimit(ip); !ok {
		mins := (retrySecs + 59) / 60
		if mins < 1 {
			mins = 1
		}
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error": fmt.Sprintf("登录失败次数过多，请在 %d 分钟后重试", mins),
		})
		return
	}

	var body struct {
		Password string `json:"password"`
	}
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求参数无效"})
		return
	}
	if body.Password == "" || !auth.VerifyPassword(body.Password, cfg.PasswordHash, cfg.PasswordSalt) {
		auth.RecordLoginFailure(ip)
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "密码不正确，请重新输入"})
		return
	}

	auth.ClearLoginFailures(ip)
	cookie := auth.IssueSessionCookie(a.DB, r)
	w.Header().Set("Set-Cookie", cookie)
	writeJSON(w, http.StatusOK, map[string]any{
		"needsPasswordSetup": false,
		"authenticated":      true,
		"passwordUpdatedAt":  cfg.UpdatedAt,
	})
}

func (a *App) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	cookie := auth.ClearSessionCookie(a.DB, r)
	cfg := a.DB.GetAuthConfig()
	var updatedAt *string
	if cfg != nil {
		v := cfg.UpdatedAt
		updatedAt = &v
	}
	w.Header().Set("Set-Cookie", cookie)
	writeJSON(w, http.StatusOK, map[string]any{
		"needsPasswordSetup": cfg == nil,
		"authenticated":      false,
		"passwordUpdatedAt":  updatedAt,
	})
}

func (a *App) handleAuthChangePassword(w http.ResponseWriter, r *http.Request) {
	cfg := a.DB.GetAuthConfig()
	if cfg == nil {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error": "尚未设置访问密码，请先完成首次密码设置",
			"code":  "PASSWORD_SETUP_REQUIRED",
		})
		return
	}
	if !a.DisableAuth && !auth.IsRequestAuthenticated(a.DB, r) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"error": "登录状态已失效，请重新登录",
			"code":  "UNAUTHORIZED",
		})
		return
	}

	var body struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求参数无效"})
		return
	}
	if body.CurrentPassword == "" || !auth.VerifyPassword(body.CurrentPassword, cfg.PasswordHash, cfg.PasswordSalt) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "当前密码不正确"})
		return
	}
	if errMsg := auth.ValidatePasswordStrength(body.NewPassword); errMsg != "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": errMsg})
		return
	}
	if body.CurrentPassword == body.NewPassword {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "新密码不能与当前密码相同"})
		return
	}

	hash, salt := auth.HashPassword(body.NewPassword, "")
	updatedAt := time.Now().UTC().Format(time.RFC3339Nano)
	a.DB.SaveAuthConfig(models.StoredAuthConfig{
		PasswordHash: hash,
		PasswordSalt: salt,
		UpdatedAt:    updatedAt,
	})
	a.DB.ClearAllAuthSessions()
	cookie := auth.IssueSessionCookie(a.DB, r)
	w.Header().Set("Set-Cookie", cookie)
	writeJSON(w, http.StatusOK, map[string]any{
		"needsPasswordSetup": false,
		"authenticated":      true,
		"passwordUpdatedAt":  updatedAt,
	})
}

// ---- Settings / Automation / FS / Tasks ----

func (a *App) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"settings": a.DB.GetSettings()})
}

func (a *App) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	patch := map[string]any{}
	if err := readJSON(r, &patch); err != nil && err != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求参数无效"})
		return
	}
	updated := a.DB.SaveSettings(patch)
	a.Automation.Reload()
	writeJSON(w, http.StatusOK, map[string]any{
		"settings":         updated,
		"automationStatus": a.Automation.GetStatus(),
	})
}

func (a *App) handleTestAi(w http.ResponseWriter, r *http.Request) {
	current := a.DB.GetSettings().Ai
	patch := map[string]any{}
	_ = readJSON(r, &patch)

	baseBytes, _ := json.Marshal(current)
	mergedMap := map[string]any{}
	_ = json.Unmarshal(baseBytes, &mergedMap)
	for k, v := range patch {
		mergedMap[k] = v
	}
	mergedMap["enabled"] = true
	mergedBytes, _ := json.Marshal(mergedMap)
	cfg := current
	_ = json.Unmarshal(mergedBytes, &cfg)

	endpoint, reply, err := ai.TestAiConnection(cfg)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"ok":    false,
			"error": err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"endpoint": endpoint,
		"reply":    reply,
	})
}

func (a *App) handleAutomationStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": a.Automation.GetStatus()})
}

func (a *App) handleAutomationRunNow(w http.ResponseWriter, r *http.Request) {
	settings := a.DB.GetSettings()
	if !settings.Automation.Enabled {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请先开启并保存自动化总开关"})
		return
	}
	status := a.Automation.RunNow()
	writeJSON(w, http.StatusOK, map[string]any{
		"status": status,
		"stats":  a.DB.GetLibraryStats(),
	})
}

func (a *App) handlePreviewTemplate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PathTemplate   *string               `json:"pathTemplate"`
		FolderTemplate *string               `json:"folderTemplate"`
		FileTemplate   *string               `json:"fileTemplate"`
		SampleMeta     *models.TrackMetadata `json:"sampleMeta"`
		Ext            *string               `json:"ext"`
	}
	_ = readJSON(r, &body)
	current := a.DB.GetSettings()
	tpl := current.PathTemplate
	if body.PathTemplate != nil {
		tpl = *body.PathTemplate
	} else {
		var parts []string
		if body.FolderTemplate != nil && *body.FolderTemplate != "" {
			parts = append(parts, *body.FolderTemplate)
		}
		if body.FileTemplate != nil && *body.FileTemplate != "" {
			parts = append(parts, *body.FileTemplate)
		}
		if len(parts) > 0 {
			tpl = strings.Join(parts, "/")
		}
	}
	sample := models.TrackMetadata{
		Title:       models.StrPtr("爱在西元前"),
		Artist:      models.StrPtr("周杰伦"),
		AlbumArtist: models.StrPtr("周杰伦"),
		Album:       models.StrPtr("范特西"),
		Year:        models.IntPtr(2001),
		TrackNumber: models.IntPtr(1),
		TotalTracks: models.IntPtr(10),
		DiscNumber:  models.IntPtr(1),
		Genre:       models.StrPtr("Pop"),
	}
	if body.SampleMeta != nil {
		sample = *body.SampleMeta
	}
	ext := ".flac"
	if body.Ext != nil && *body.Ext != "" {
		ext = *body.Ext
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"preview": template.RenderPathTemplate(tpl, sample, ext),
	})
}

func (a *App) handleFSBrowse(w http.ResponseWriter, r *http.Request) {
	requested := strings.TrimSpace(r.URL.Query().Get("dir"))
	if requested == "" {
		if home, err := os.UserHomeDir(); err == nil {
			requested = home
		} else {
			requested = "/"
		}
	}
	resolved := filepath.Clean(requested)
	if real, err := filepath.EvalSymlinks(requested); err == nil {
		resolved = filepath.Clean(real)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if !info.IsDir() {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "不是有效的目录路径"})
		return
	}

	dirEntries, err := os.ReadDir(resolved)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	entries := []models.DirectoryEntry{}
	for _, de := range dirEntries {
		name := de.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(resolved, name)
		isDir := de.IsDir()
		if !isDir && de.Type()&os.ModeSymlink != 0 {
			if si, err := os.Stat(full); err == nil {
				isDir = si.IsDir()
			}
		}
		if isDir {
			entries = append(entries, models.DirectoryEntry{
				Name:        name,
				Path:        full,
				IsDirectory: true,
			})
		}
	}
	sort.Slice(entries, func(i, j int) bool {
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})

	var parent *string
	if p := filepath.Dir(resolved); p != resolved {
		parent = &p
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"current": resolved,
		"parent":  parent,
		"entries": entries,
	})
}

func (a *App) handleListTasks(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"tasks": a.DB.ListTaskHistory(50)})
}

func (a *App) handleClearTasks(w http.ResponseWriter, r *http.Request) {
	cleared := a.DB.ClearTaskHistory()
	writeJSON(w, http.StatusOK, map[string]any{
		"cleared": cleared,
		"tasks":   a.DB.ListTaskHistory(50),
	})
}

func (a *App) handleActiveTasks(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"activeTasks": a.Events.ListActiveTasks()})
}

// ---- SSE ----

func (a *App) handleSSEEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	writeEvent := func(event string, data any) {
		b, _ := json.Marshal(data)
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
		flusher.Flush()
	}

	ch, unsub := a.Events.Subscribe()
	defer unsub()

	writeEvent("connected", map[string]any{"ok": true})
	writeEvent("active-tasks", a.Events.ListActiveTasks())

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case msg, ok := <-ch:
			if !ok {
				return
			}
			writeEvent(msg.Event, msg.Data)
		case <-ticker.C:
			_, _ = fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}

// ---- Track & Audit Handlers ----

func (a *App) handleListTracks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	tracks := a.DB.ListTracks(db.TrackListFilters{
		Status: q.Get("status"),
		Search: q.Get("search"),
		Source: q.Get("source"),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"tracks": tracks,
		"stats":  a.DB.GetLibraryStats(),
	})
}

func (a *App) handleGetTrack(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	track := a.DB.GetTrackByID(id)
	if track == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "Track not found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"track": track})
}

func (a *App) handleScanTracks(w http.ResponseWriter, r *http.Request) {
	res, err := scanner.RunIncrementalScan(a.DB, a.Events)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"result": res,
		"stats":  a.DB.GetLibraryStats(),
	})
}

func (a *App) handleScrapeSingle(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		PreferredSource *string `json:"preferredSource"`
		QueryOverride   *struct {
			Title  *string `json:"title"`
			Artist *string `json:"artist"`
			Album  *string `json:"album"`
		} `json:"queryOverride"`
		CollectAllCandidates *bool `json:"collectAllCandidates"`
	}
	_ = readJSON(r, &body)

	collectAll := true
	if body.CollectAllCandidates != nil {
		collectAll = *body.CollectAllCandidates
	}
	opts := scraper.ScrapeTrackOptions{
		PreferredSource:      models.DerefStr(body.PreferredSource),
		CollectAllCandidates: collectAll,
	}
	if body.QueryOverride != nil {
		opts.QueryOverride = &scraper.QueryOverride{
			Title:  body.QueryOverride.Title,
			Artist: body.QueryOverride.Artist,
			Album:  body.QueryOverride.Album,
		}
	}

	track, err := scraper.ScrapeSingleTrack(a.DB, a.Events, id, opts)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"track": track,
		"stats": a.DB.GetLibraryStats(),
	})
}

func (a *App) handleApplyCandidate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		CandidateID string `json:"candidateId"`
	}
	if err := readJSON(r, &body); err != nil || body.CandidateID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "缺少 candidateId"})
		return
	}
	track, err := scraper.ApplyTrackCandidate(a.DB, id, body.CandidateID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"track": track,
		"stats": a.DB.GetLibraryStats(),
	})
}

func (a *App) handlePatchMetadata(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var patch models.TrackMetadata
	if err := readJSON(r, &patch); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求参数无效"})
		return
	}
	track, err := scraper.UpdateTrackMetadataManual(a.DB, id, patch)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"track": track,
		"stats": a.DB.GetLibraryStats(),
	})
}

type trackIDsBody struct {
	TrackIDs []string `json:"trackIds"`
}

func (a *App) handleScrapeAll(w http.ResponseWriter, r *http.Request) {
	var body trackIDsBody
	_ = readJSON(r, &body)
	ids := body.TrackIDs
	go func() {
		if _, err := scraper.ScrapeBatchTracks(a.DB, a.Events, ids); err != nil {
			fmt.Fprintf(os.Stderr, "[SonicTag] Background ScrapeBatchTracks failed: %v\n", err)
		}
	}()
	writeJSON(w, http.StatusOK, map[string]any{
		"queued": true,
		"stats":  a.DB.GetLibraryStats(),
	})
}

func (a *App) handleOrganizeSingle(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	track, err := organizer.OrganizeSingleTrack(a.DB, a.Events, id, false, "")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"track": track,
		"stats": a.DB.GetLibraryStats(),
	})
}

func (a *App) handleUndoOrganizeSingle(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	track, err := organizer.UndoOrganizeTrack(a.DB, a.Events, id)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"track": track,
		"stats": a.DB.GetLibraryStats(),
	})
}

func (a *App) handleOrganizeAll(w http.ResponseWriter, r *http.Request) {
	var body trackIDsBody
	_ = readJSON(r, &body)
	ids := body.TrackIDs
	go func() {
		if _, err := organizer.OrganizeBatchTracks(a.DB, a.Events, ids); err != nil {
			fmt.Fprintf(os.Stderr, "[SonicTag] Background OrganizeBatchTracks failed: %v\n", err)
		}
	}()
	writeJSON(w, http.StatusOK, map[string]any{
		"queued": true,
		"stats":  a.DB.GetLibraryStats(),
	})
}

func (a *App) handleUndoOrganizeAll(w http.ResponseWriter, r *http.Request) {
	var body trackIDsBody
	_ = readJSON(r, &body)
	ids := body.TrackIDs
	go func() {
		if _, err := organizer.UndoOrganizeBatchTracks(a.DB, a.Events, ids); err != nil {
			fmt.Fprintf(os.Stderr, "[SonicTag] Background UndoOrganizeBatchTracks failed: %v\n", err)
		}
	}()
	writeJSON(w, http.StatusOK, map[string]any{
		"queued": true,
		"stats":  a.DB.GetLibraryStats(),
	})
}

func (a *App) handleListAuditTracks(w http.ResponseWriter, r *http.Request) {
	settings := a.DB.GetSettings()
	tracks := a.DB.ListTracks(db.TrackListFilters{
		Search: r.URL.Query().Get("search"),
	})
	items := make([]models.AuditTrackItem, 0, len(tracks))
	for _, t := range tracks {
		targetRel := aiaudit.ResolveTargetDisplayPath(t, settings)
		snapHash := aiaudit.ComputeTrackAuditSnapshotHash(t, settings)
		isStale := t.AiAudit != nil && t.AiAudit.SnapshotHash != snapHash
		changed := aiaudit.ComputeChangedTagFields(t, settings)
		items = append(items, models.AuditTrackItem{
			TrackRecord:         t,
			TargetRelativePath:  targetRel,
			CurrentSnapshotHash: snapHash,
			IsAuditStale:        isStale,
			ChangedTagFields:    changed,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"tracks": items,
		"stats":  a.DB.GetLibraryStats(),
	})
}

func (a *App) handleAuditSingle(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	track, err := aiaudit.AuditSingleTrack(a.DB, id)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	settings := a.DB.GetSettings()
	item := models.AuditTrackItem{
		TrackRecord:         *track,
		TargetRelativePath:  aiaudit.ResolveTargetDisplayPath(*track, settings),
		CurrentSnapshotHash: aiaudit.ComputeTrackAuditSnapshotHash(*track, settings),
		IsAuditStale:        false,
		ChangedTagFields:    aiaudit.ComputeChangedTagFields(*track, settings),
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"track": item,
		"stats": a.DB.GetLibraryStats(),
	})
}

func (a *App) handleAuditBatch(w http.ResponseWriter, r *http.Request) {
	var body trackIDsBody
	_ = readJSON(r, &body)
	if len(body.TrackIDs) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": "请至少选择一首曲目再进行 AI 核对（不支持无限制全库自动消耗 Token）",
		})
		return
	}
	settings := a.DB.GetSettings()
	if !settings.Ai.Enabled || strings.TrimSpace(settings.Ai.APIKey) == "" || strings.TrimSpace(settings.Ai.Model) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": "请先在系统设置 → AI 配置中启用并填写完整的 AI 接口配置",
		})
		return
	}
	ids := body.TrackIDs
	go func() {
		if _, err := aiaudit.AuditBatchTracks(a.DB, a.Events, ids); err != nil {
			fmt.Fprintf(os.Stderr, "[SonicTag] Background AuditBatchTracks failed: %v\n", err)
		}
	}()
	writeJSON(w, http.StatusOK, map[string]any{
		"queued": true,
		"count":  len(ids),
	})
}
