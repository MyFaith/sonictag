package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MyFaith/sonictag/packages/server/internal/ai"
	"github.com/MyFaith/sonictag/packages/server/internal/aiaudit"
	"github.com/MyFaith/sonictag/packages/server/internal/chinese"
	"github.com/MyFaith/sonictag/packages/server/internal/cue"
	"github.com/MyFaith/sonictag/packages/server/internal/envcheck"
	"github.com/MyFaith/sonictag/packages/server/internal/models"
	"github.com/MyFaith/sonictag/packages/server/internal/pathmeta"
	"github.com/MyFaith/sonictag/packages/server/internal/scraper"
	"github.com/MyFaith/sonictag/packages/server/internal/tagger"
	"github.com/MyFaith/sonictag/packages/server/internal/template"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func doReq(t *testing.T, handler http.Handler, method, target string, body any, cookie string) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		r = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, target, r)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func decodeJSON(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode JSON (%d): %s: %v", rec.Code, rec.Body.String(), err)
	}
	return out
}

func TestConvertMetadataToSimplified(t *testing.T) {
	res := chinese.ConvertMetadataToSimplified(models.TrackMetadata{
		Title:  models.StrPtr("斷了的弦"),
		Artist: models.StrPtr("周杰倫"),
		Album:  models.StrPtr("葉惠美"),
		Genre:  models.StrPtr("華語流行音樂"),
		Lyrics: models.StrPtr("[00:01.00] 尋找周杰倫的軌跡"),
	})
	if models.DerefStr(res.Title) != "断了的弦" {
		t.Fatalf("title got %q", models.DerefStr(res.Title))
	}
	if models.DerefStr(res.Artist) != "周杰伦" {
		t.Fatalf("artist got %q", models.DerefStr(res.Artist))
	}
	if models.DerefStr(res.Album) != "叶惠美" {
		t.Fatalf("album got %q", models.DerefStr(res.Album))
	}
	if models.DerefStr(res.Genre) != "华语流行音乐" {
		t.Fatalf("genre got %q", models.DerefStr(res.Genre))
	}
	if models.DerefStr(res.Lyrics) != "[00:01.00] 寻找周杰伦的轨迹" {
		t.Fatalf("lyrics got %q", models.DerefStr(res.Lyrics))
	}
}

func TestRenderPathTemplate(t *testing.T) {
	nested := template.RenderPathTemplate(
		"{albumArtist}/{album} ({year})/{track2} - {title}",
		models.TrackMetadata{
			AlbumArtist: models.StrPtr("周杰伦"),
			Album:       models.StrPtr("范特西: 特别版/Live"),
			Year:        models.IntPtr(2001),
			TrackNumber: models.IntPtr(3),
			Title:       models.StrPtr("双截棍?*"),
		},
		".flac",
	)
	if nested.RelativePath != "周杰伦/范特西_ 特别版_Live (2001)/03 - 双截棍__.flac" {
		t.Fatalf("nested got %q", nested.RelativePath)
	}

	flat := template.RenderPathTemplate(
		"{artist} - {title}",
		models.TrackMetadata{
			Artist: models.StrPtr("周杰伦"),
			Title:  models.StrPtr("晴天"),
		},
		".mp3",
	)
	if len(flat.FolderSegments) != 0 || flat.RelativePath != "周杰伦 - 晴天.mp3" {
		t.Fatalf("flat got %+v", flat)
	}

	single := template.RenderPathTemplate(
		"{albumArtist}/{album} ({year})/{discPrefix}{track2} - {title}",
		models.TrackMetadata{
			AlbumArtist: models.StrPtr("周杰伦"),
			Album:       models.StrPtr("范特西"),
			Year:        models.IntPtr(2001),
			TrackNumber: models.IntPtr(1),
			DiscNumber:  models.IntPtr(1),
			TotalDiscs:  models.IntPtr(1),
			Title:       models.StrPtr("爱在西元前"),
		},
		".flac",
	)
	if single.RelativePath != "周杰伦/范特西 (2001)/01 - 爱在西元前.flac" {
		t.Fatalf("single got %q", single.RelativePath)
	}

	multiPrefix := template.RenderPathTemplate(
		"{albumArtist}/{album} ({year})/{discPrefix}{track2} - {title}",
		models.TrackMetadata{
			AlbumArtist: models.StrPtr("陶喆"),
			Album:       models.StrPtr("黑色柳丁"),
			Year:        models.IntPtr(2002),
			TrackNumber: models.IntPtr(1),
			DiscNumber:  models.IntPtr(2),
			TotalDiscs:  models.IntPtr(2),
			Title:       models.StrPtr("讨厌红楼梦"),
		},
		".flac",
	)
	if multiPrefix.RelativePath != "陶喆/黑色柳丁 (2002)/2-01 - 讨厌红楼梦.flac" {
		t.Fatalf("multiPrefix got %q", multiPrefix.RelativePath)
	}

	multiDir := template.RenderPathTemplate(
		"{albumArtist}/{album} ({year})/{discDir}/{track2} - {title}",
		models.TrackMetadata{
			AlbumArtist: models.StrPtr("陶喆"),
			Album:       models.StrPtr("黑色柳丁"),
			Year:        models.IntPtr(2002),
			TrackNumber: models.IntPtr(1),
			DiscNumber:  models.IntPtr(2),
			TotalDiscs:  models.IntPtr(2),
			Title:       models.StrPtr("讨厌红楼梦"),
		},
		".flac",
	)
	if multiDir.RelativePath != "陶喆/黑色柳丁 (2002)/CD2/01 - 讨厌红楼梦.flac" {
		t.Fatalf("multiDir got %q", multiDir.RelativePath)
	}
}

func TestPathMetaAndAiAndScoring(t *testing.T) {
	parsed := pathmeta.ParseMetadataFromPath(
		"/music/周杰伦 - 范特西 (2001) [FLAC]/CD2/03 - 晴天.flac",
		"/music",
	)
	if models.DerefStr(parsed.Title) != "晴天" ||
		models.DerefStr(parsed.Artist) != "周杰伦" ||
		models.DerefStr(parsed.Album) != "范特西" ||
		parsed.Year == nil || *parsed.Year != 2001 ||
		parsed.TrackNumber == nil || *parsed.TrackNumber != 3 ||
		parsed.DiscNumber == nil || *parsed.DiscNumber != 2 {
		t.Fatalf("unexpected parsed meta: %+v", parsed)
	}

	if got := models.DerefStr(pathmeta.InferAlbumFromRelativePath("周杰伦 - 范特西 (2001)/CD1/01.flac")); got != "范特西" {
		t.Fatalf("infer album got %q", got)
	}
	if got := models.DerefStr(pathmeta.InferArtistFromRelativePath("周杰伦 - 范特西 (2001)/CD1/01.flac")); got != "周杰伦" {
		t.Fatalf("infer artist got %q", got)
	}

	eff := pathmeta.ResolveEffectiveQueryMeta(
		"周杰伦 - 范特西/01 - 爱在西元前.flac",
		"01 - 爱在西元前.flac",
		models.TrackMetadata{
			Title:  models.StrPtr("Track 01"),
			Artist: models.StrPtr("未知艺术家"),
			Album:  models.StrPtr("CD1"),
		},
	)
	if eff.Title != "爱在西元前" || models.DerefStr(eff.Artist) != "周杰伦" || models.DerefStr(eff.Album) != "范特西" {
		t.Fatalf("eff got %+v", eff)
	}

	if ep, _ := ai.ResolveAiEndpoint("https://api.openai.com/v1", "openai"); ep != "https://api.openai.com/v1/chat/completions" {
		t.Fatalf("openai ep got %q", ep)
	}
	if ep, _ := ai.ResolveAiEndpoint("https://api.anthropic.com", "anthropic"); ep != "https://api.anthropic.com/v1/messages" {
		t.Fatalf("anthropic ep got %q", ep)
	}
	if ep, _ := ai.ResolveAiEndpoint("https://api.openai.com/v1", "openai-responses"); ep != "https://api.openai.com/v1/responses" {
		t.Fatalf("responses ep got %q", ep)
	}

	lrc := "[ti:爱在西元前]\n[00:01.00] 古巴比伦王\n[00:05.00] 颁布了汉摩拉比法典"
	if got := aiaudit.ExtractLyricsSnippet(&lrc, 6, 220); got != "古巴比伦王 / 颁布了汉摩拉比法典" {
		t.Fatalf("snippet got %q", got)
	}

	q := scraper.ScrapeQuery{
		Title:    "爱在西元前",
		Artist:   models.StrPtr("周杰伦"),
		Album:    models.StrPtr("范特西"),
		Duration: models.IntPtr(230),
	}
	score, _ := scraper.ScoreCandidate(q, "愛在西元前", "周杰倫", "范特西", models.IntPtr(231))
	if score < 95 {
		t.Fatalf("expected high score, got %d", score)
	}

	kw := scraper.BuildSearchKeyword(scraper.ScrapeQuery{
		Title:  "晴天 (Karaoke)",
		Artist: models.StrPtr("周杰倫"),
	})
	if !strings.Contains(kw, "伴奏") || !strings.Contains(kw, "周杰伦") {
		t.Fatalf("unexpected keyword %q", kw)
	}
}

func TestCueParsingUTF8AndGB18030(t *testing.T) {
	sec, ok := cue.ParseCueTime("03:45:37")
	if !ok || math.Abs(sec-(225.0+37.0/75.0)) > 1e-6 {
		t.Fatalf("ParseCueTime got %v (%v)", sec, ok)
	}

	tmp := t.TempDir()
	wavPath := filepath.Join(tmp, "Album.wav")
	cuePath := filepath.Join(tmp, "Album.cue")
	if err := os.WriteFile(wavPath, []byte("RIFF-mock"), 0o644); err != nil {
		t.Fatal(err)
	}
	cueContent := `REM GENRE Pop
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
`
	if err := os.WriteFile(cuePath, []byte(cueContent), 0o644); err != nil {
		t.Fatal(err)
	}
	parsed := cue.ParseSingleFileCue(cuePath)
	if parsed == nil || models.DerefStr(parsed.AlbumTitle) != "范特西" ||
		models.DerefStr(parsed.AlbumArtist) != "周杰伦" ||
		parsed.Year == nil || *parsed.Year != 2001 ||
		len(parsed.Tracks) != 2 || parsed.Tracks[0].EndSec == nil || *parsed.Tracks[0].EndSec != 234.0 {
		t.Fatalf("unexpected parsed utf8 cue: %+v", parsed)
	}

	// GB18030 encoded CUE
	gbPath := filepath.Join(tmp, "AlbumGB.cue")
	gbBytes, _, err := transform.Bytes(simplifiedchinese.GB18030.NewEncoder(), []byte(cueContent))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gbPath, gbBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	parsedGB := cue.ParseSingleFileCue(gbPath)
	if parsedGB == nil || models.DerefStr(parsedGB.AlbumTitle) != "范特西" || models.DerefStr(parsedGB.Tracks[0].Title) != "爱在西元前" {
		t.Fatalf("unexpected parsed gb18030 cue: %+v", parsedGB)
	}
}

func TestAlbumAlignmentAndMixedFolder(t *testing.T) {
	mkTrack := func(id, rel, name string, trk, dur int) models.TrackRecord {
		return models.TrackRecord{
			ID:           id,
			SourcePath:   "/src/" + rel,
			RelativePath: rel,
			FileName:     name,
			Ext:          ".flac",
			FileSize:     1000,
			Status:       "pending_scrape",
			OriginalMeta: models.TrackMetadata{
				Title:       models.StrPtr(name),
				TrackNumber: models.IntPtr(trk),
				DiscNumber:  models.IntPtr(1),
				Duration:    models.IntPtr(dur),
			},
			AlbumGroupKey: "dir::fantasy",
			Candidates:    []models.ScrapeCandidate{},
		}
	}

	tracks := []models.TrackRecord{
		mkTrack("1", "Fantasy/01.flac", "Track 01", 1, 234),
		mkTrack("2", "Fantasy/02.flac", "Track 02", 2, 235),
	}
	if scraper.IsMixedOrCompilationFolder(tracks) {
		t.Fatal("fantasy folder should not be mixed")
	}

	mixed := []models.TrackRecord{
		mkTrack("1", "车载热歌合集/01.flac", "01.flac", 1, 200),
		mkTrack("2", "车载热歌合集/02.flac", "02.flac", 2, 210),
	}
	if !scraper.IsMixedOrCompilationFolder(mixed) {
		t.Fatal("compilation folder should be detected as mixed")
	}

	release := scraper.AlbumReleaseResult{
		SourceID:    "netease",
		AlbumID:     "100",
		AlbumTitle:  "范特西",
		AlbumArtist: "周杰伦",
		Year:        models.IntPtr(2001),
		Genre:       models.StrPtr("Pop"),
		CoverURL:    models.StrPtr("https://example.com/c.jpg"),
		Tracks: []scraper.AlbumTrackEntry{
			{SourceTrackID: "s1", Title: "爱在西元前", Artist: "周杰伦", Duration: models.IntPtr(234), TrackNumber: 1, DiscNumber: models.IntPtr(1)},
			{SourceTrackID: "s2", Title: "爸我回来了", Artist: "周杰伦", Duration: models.IntPtr(235), TrackNumber: 2, DiscNumber: models.IntPtr(1)},
		},
	}
	aligned := scraper.AlignAlbumToLocalTracks(tracks, release, "范特西", []string{"周杰伦"})
	if aligned == nil || len(aligned.Matches) != 2 || aligned.Matches["1"].Title != "爱在西元前" || aligned.Matches["2"].Title != "爸我回来了" {
		t.Fatalf("unexpected aligned match: %+v", aligned)
	}
}

func TestAuthLifecycleAndRateLimit(t *testing.T) {
	app, err := CreateApp(":memory:", false)
	if err != nil {
		t.Fatal(err)
	}
	defer app.DB.Close()

	// 1. Health & Version public endpoints
	rec := doReq(t, app.Handler, "GET", "/api/health", nil, "")
	if rec.Code != 200 {
		t.Fatalf("health got %d", rec.Code)
	}
	rec = doReq(t, app.Handler, "GET", "/api/version", nil, "")
	if rec.Code != 200 || decodeJSON(t, rec)["version"] == "" {
		t.Fatalf("version got %d %s", rec.Code, rec.Body.String())
	}

	// 2. Auth status before setup
	rec = doReq(t, app.Handler, "GET", "/api/auth/status", nil, "")
	body := decodeJSON(t, rec)
	if body["needsPasswordSetup"] != true || body["authenticated"] != false {
		t.Fatalf("unexpected auth status: %v", body)
	}

	// 3. Protected route returns 403 before setup
	rec = doReq(t, app.Handler, "GET", "/api/settings", nil, "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", rec.Code)
	}

	// 4. Short password rejected
	rec = doReq(t, app.Handler, "POST", "/api/auth/setup", map[string]string{"password": "123"}, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for short password, got %d", rec.Code)
	}

	// 5. Setup password
	rec = doReq(t, app.Handler, "POST", "/api/auth/setup", map[string]string{"password": "secret123"}, "")
	if rec.Code != 200 {
		t.Fatalf("setup got %d: %s", rec.Code, rec.Body.String())
	}
	cookie := strings.Split(rec.Header().Get("Set-Cookie"), ";")[0]

	// 6. Works with cookie, 401 without
	if r := doReq(t, app.Handler, "GET", "/api/settings", nil, cookie); r.Code != 200 {
		t.Fatalf("settings with cookie got %d", r.Code)
	}
	if r := doReq(t, app.Handler, "GET", "/api/settings", nil, ""); r.Code != 401 {
		t.Fatalf("settings without cookie got %d", r.Code)
	}

	// 7. Change password invalidates old cookie
	rec = doReq(t, app.Handler, "POST", "/api/auth/change-password", map[string]string{
		"currentPassword": "secret123",
		"newPassword":     "newpass456",
	}, cookie)
	if rec.Code != 200 {
		t.Fatalf("change password got %d: %s", rec.Code, rec.Body.String())
	}
	newCookie := strings.Split(rec.Header().Get("Set-Cookie"), ";")[0]
	if r := doReq(t, app.Handler, "GET", "/api/settings", nil, cookie); r.Code != 401 {
		t.Fatalf("old cookie should be 401, got %d", r.Code)
	}
	if r := doReq(t, app.Handler, "GET", "/api/settings", nil, newCookie); r.Code != 200 {
		t.Fatalf("new cookie should be 200, got %d", r.Code)
	}

	// 8. Logout invalidates cookie
	rec = doReq(t, app.Handler, "POST", "/api/auth/logout", nil, newCookie)
	if rec.Code != 200 {
		t.Fatalf("logout got %d", rec.Code)
	}
	if r := doReq(t, app.Handler, "GET", "/api/settings", nil, newCookie); r.Code != 401 {
		t.Fatalf("logged-out cookie should be 401, got %d", r.Code)
	}

	// 9. Login succeeds
	rec = doReq(t, app.Handler, "POST", "/api/auth/login", map[string]string{"password": "newpass456"}, "")
	if rec.Code != 200 {
		t.Fatalf("login got %d: %s", rec.Code, rec.Body.String())
	}

	// 10. Rate limiting after 10 wrong attempts from distinct IP header
	for i := 0; i < 10; i++ {
		req := httptest.NewRequest("POST", "/api/auth/login", strings.NewReader(`{"password":"wrong"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", "10.0.0.99")
		r := httptest.NewRecorder()
		app.Handler.ServeHTTP(r, req)
		if r.Code != 401 {
			t.Fatalf("attempt %d expected 401, got %d", i+1, r.Code)
		}
	}
	req := httptest.NewRequest("POST", "/api/auth/login", strings.NewReader(`{"password":"newpass456"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", "10.0.0.99")
	r := httptest.NewRecorder()
	app.Handler.ServeHTTP(r, req)
	if r.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after 10 failures, got %d", r.Code)
	}
}

func TestScanMetadataHardlinkReorganizeAndUndoWorkflow(t *testing.T) {
	tmp := t.TempDir()
	sourceDir := filepath.Join(tmp, "source")
	targetDir := filepath.Join(tmp, "target")
	if err := os.MkdirAll(filepath.Join(sourceDir, "Fantasy"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatal(err)
	}

	file1 := filepath.Join(sourceDir, "Fantasy", "01 - 爱在西元前.flac")
	file1Bytes := []byte("fLaC-mock-audio-content-track-1-for-pt-seeding-check")
	if err := os.WriteFile(file1, file1Bytes, 0o644); err != nil {
		t.Fatal(err)
	}
	origHash := sha256Hex(file1Bytes)

	app, err := CreateApp(":memory:", true)
	if err != nil {
		t.Fatal(err)
	}
	defer app.DB.Close()

	// 1. Save settings
	rec := doReq(t, app.Handler, "PUT", "/api/settings", map[string]any{
		"sourceDir":            sourceDir,
		"targetDir":            targetDir,
		"organizeMode":         "hardlink",
		"metadataWriteMode":    "sidecar",
		"hardlinkPtSafe":       true,
		"hardlinkWriteSidecar": true,
		"pathTemplate":         "{albumArtist}/{album} ({year})/{track2} - {title}",
	}, "")
	if rec.Code != 200 {
		t.Fatalf("put settings got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. First scan
	rec = doReq(t, app.Handler, "POST", "/api/tracks/scan", nil, "")
	if rec.Code != 200 {
		t.Fatalf("scan got %d: %s", rec.Code, rec.Body.String())
	}
	body := decodeJSON(t, rec)
	resObj := body["result"].(map[string]any)
	if resObj["totalFound"].(float64) != 1 || resObj["addedOrUpdated"].(float64) != 1 {
		t.Fatalf("unexpected scan result: %v", resObj)
	}

	// 3. Second scan skips unchanged
	rec = doReq(t, app.Handler, "POST", "/api/tracks/scan", nil, "")
	body = decodeJSON(t, rec)
	resObj = body["result"].(map[string]any)
	if resObj["skippedUnchanged"].(float64) != 1 || resObj["addedOrUpdated"].(float64) != 0 {
		t.Fatalf("unexpected rescan result: %v", resObj)
	}

	// 4. List & verify unscraped cannot be organized
	rec = doReq(t, app.Handler, "GET", "/api/tracks", nil, "")
	body = decodeJSON(t, rec)
	tracks := body["tracks"].([]any)
	trackID := tracks[0].(map[string]any)["id"].(string)

	if r := doReq(t, app.Handler, "POST", "/api/tracks/"+trackID+"/organize", nil, ""); r.Code != 400 {
		t.Fatalf("unscraped organize expected 400, got %d", r.Code)
	}

	// 5. Patch metadata
	rec = doReq(t, app.Handler, "PATCH", "/api/tracks/"+trackID+"/metadata", map[string]any{
		"title":       "爱在西元前",
		"artist":      "周杰伦",
		"albumArtist": "周杰伦",
		"album":       "范特西",
		"year":        2001,
		"trackNumber": 1,
		"lyrics":      "[00:00.00] 古巴比伦王颁布了汉摩拉比法典",
	}, "")
	if rec.Code != 200 || decodeJSON(t, rec)["track"].(map[string]any)["status"] != "pending_organize" {
		t.Fatalf("patch failed: %d %s", rec.Code, rec.Body.String())
	}

	// 6. Hardlink organize (PT-safe)
	rec = doReq(t, app.Handler, "POST", "/api/tracks/"+trackID+"/organize", nil, "")
	if rec.Code != 200 {
		t.Fatalf("organize got %d: %s", rec.Code, rec.Body.String())
	}
	trackObj := decodeJSON(t, rec)["track"].(map[string]any)
	targetPath := trackObj["targetPath"].(string)
	if !strings.HasSuffix(targetPath, "周杰伦/范特西 (2001)/01 - 爱在西元前.flac") {
		t.Fatalf("unexpected targetPath: %s", targetPath)
	}

	afterBytes, _ := os.ReadFile(file1)
	if sha256Hex(afterBytes) != origHash {
		t.Fatal("source file bytes were modified during hardlink organize!")
	}
	trackDir := filepath.Dir(targetPath)
	if lrc, err := os.ReadFile(filepath.Join(trackDir, "01 - 爱在西元前.lrc")); err != nil || !strings.Contains(string(lrc), "汉摩拉比法典") {
		t.Fatalf("missing/invalid lrc: %v", err)
	}
	if nfo, err := os.ReadFile(filepath.Join(trackDir, "01 - 爱在西元前.nfo")); err != nil || !strings.Contains(string(nfo), "<album>范特西</album>") {
		t.Fatalf("missing/invalid nfo: %v", err)
	}
	if _, err := os.Stat(filepath.Join(trackDir, "album.nfo")); err != nil {
		t.Fatalf("missing album.nfo: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(trackDir), "artist.nfo")); err != nil {
		t.Fatalf("missing artist.nfo: %v", err)
	}

	// 7. Re-organize cleans old target
	doReq(t, app.Handler, "PATCH", "/api/tracks/"+trackID+"/metadata", map[string]any{
		"title": "双截棍",
		"album": "范特西重制版",
	}, "")
	rec = doReq(t, app.Handler, "POST", "/api/tracks/"+trackID+"/organize", nil, "")
	if rec.Code != 200 {
		t.Fatalf("reorganize failed: %d %s", rec.Code, rec.Body.String())
	}
	newTarget := decodeJSON(t, rec)["track"].(map[string]any)["targetPath"].(string)
	if newTarget == targetPath {
		t.Fatal("expected newTarget != targetPath")
	}
	if _, err := os.Stat(targetPath); !os.IsNotExist(err) {
		t.Fatal("old target should have been cleaned up")
	}
	if _, err := os.Stat(newTarget); err != nil {
		t.Fatalf("new target missing: %v", err)
	}

	// 8. Undo organize
	rec = doReq(t, app.Handler, "POST", "/api/tracks/"+trackID+"/undo-organize", nil, "")
	if rec.Code != 200 {
		t.Fatalf("undo failed: %d %s", rec.Code, rec.Body.String())
	}
	undoTrack := decodeJSON(t, rec)["track"].(map[string]any)
	if undoTrack["status"] != "pending_organize" || undoTrack["targetPath"] != nil {
		t.Fatalf("unexpected undo state: %v", undoTrack)
	}
	if _, err := os.Stat(newTarget); !os.IsNotExist(err) {
		t.Fatal("target should be deleted after undo")
	}
	if _, err := os.Stat(file1); err != nil {
		t.Fatalf("source file should still exist after undo: %v", err)
	}
}

func TestNativeAudioTagReadWriteMP3AndFLAC(t *testing.T) {
	ff := envcheck.ResolveFFmpegBin()
	if ff == "" {
		t.Skip("ffmpeg not installed; skipping synthetic audio generation")
	}
	tmp := t.TempDir()
	mp3Path := filepath.Join(tmp, "test.mp3")
	flacPath := filepath.Join(tmp, "test.flac")
	wavPath := filepath.Join(tmp, "test.wav")

	gen := func(out string) {
		cmd := exec.Command(ff, "-y", "-f", "lavfi", "-i", "anullsrc=r=44100:cl=stereo", "-t", "2", out)
		if outBytes, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg generate %s failed: %v\n%s", out, err, string(outBytes))
		}
	}
	gen(mp3Path)
	gen(flacPath)
	gen(wavPath)

	// Valid minimal PNG image (16x16) so metadata picture decoders can read dimensions
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 16), G: uint8(y * 16), B: 180, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	cover := pngBuf.Bytes()
	meta := models.TrackMetadata{
		Title:       models.StrPtr("晴天"),
		Artist:      models.StrPtr("周杰伦"),
		AlbumArtist: models.StrPtr("周杰伦"),
		Album:       models.StrPtr("叶惠美"),
		Year:        models.IntPtr(2003),
		TrackNumber: models.IntPtr(3),
		TotalTracks: models.IntPtr(11),
		DiscNumber:  models.IntPtr(1),
		Genre:       models.StrPtr("Pop"),
		Lyrics:      models.StrPtr("[00:00.00] 故事的小黄花 从出生那年就飘着"),
	}

	// Test MP3 write + read
	res := tagger.WriteEmbeddedTags(mp3Path, meta, cover)
	if !res.Embedded {
		t.Fatalf("mp3 embed failed: %s", res.Note)
	}
	gotMP3 := tagger.ReadAudioHeaderMeta(mp3Path, ".mp3")
	if models.DerefStr(gotMP3.Title) != "晴天" ||
		models.DerefStr(gotMP3.Artist) != "周杰伦" ||
		models.DerefStr(gotMP3.Album) != "叶惠美" ||
		gotMP3.Year == nil || *gotMP3.Year != 2003 ||
		gotMP3.TrackNumber == nil || *gotMP3.TrackNumber != 3 ||
		gotMP3.HasEmbeddedCover == nil || !*gotMP3.HasEmbeddedCover ||
		gotMP3.Duration == nil || *gotMP3.Duration < 1 {
		t.Fatalf("unexpected mp3 readback: %+v", gotMP3)
	}

	// Test FLAC write + read
	res = tagger.WriteEmbeddedTags(flacPath, meta, cover)
	if !res.Embedded {
		t.Fatalf("flac embed failed: %s", res.Note)
	}
	gotFLAC := tagger.ReadAudioHeaderMeta(flacPath, ".flac")
	if models.DerefStr(gotFLAC.Title) != "晴天" ||
		models.DerefStr(gotFLAC.Artist) != "周杰伦" ||
		models.DerefStr(gotFLAC.AlbumArtist) != "周杰伦" ||
		models.DerefStr(gotFLAC.Album) != "叶惠美" ||
		gotFLAC.Year == nil || *gotFLAC.Year != 2003 ||
		gotFLAC.HasEmbeddedCover == nil || !*gotFLAC.HasEmbeddedCover ||
		!strings.Contains(models.DerefStr(gotFLAC.Lyrics), "故事的小黄花") ||
		gotFLAC.SampleRate == nil || *gotFLAC.SampleRate != 44100 ||
		gotFLAC.Duration == nil || *gotFLAC.Duration != 2 {
		derefInt := func(p *int) int {
			if p == nil {
				return -1
			}
			return *p
		}
		derefBool := func(p *bool) bool {
			if p == nil {
				return false
			}
			return *p
		}
		t.Fatalf("unexpected flac readback: title=%q artist=%q albumArtist=%q album=%q year=%d track=%d disc=%d genre=%q cover=%v lyrics=%q sr=%d dur=%d",
			models.DerefStr(gotFLAC.Title),
			models.DerefStr(gotFLAC.Artist),
			models.DerefStr(gotFLAC.AlbumArtist),
			models.DerefStr(gotFLAC.Album),
			derefInt(gotFLAC.Year),
			derefInt(gotFLAC.TrackNumber),
			derefInt(gotFLAC.DiscNumber),
			models.DerefStr(gotFLAC.Genre),
			derefBool(gotFLAC.HasEmbeddedCover),
			models.DerefStr(gotFLAC.Lyrics),
			derefInt(gotFLAC.SampleRate),
			derefInt(gotFLAC.Duration),
		)
	}

	// Test WAV header read
	gotWAV := tagger.ReadAudioHeaderMeta(wavPath, ".wav")
	if gotWAV.SampleRate == nil || *gotWAV.SampleRate != 44100 || gotWAV.Duration == nil || *gotWAV.Duration != 2 {
		t.Fatalf("unexpected wav readback: %+v", gotWAV)
	}
}

func TestEndpointsMockedAIAndSSEAndFS(t *testing.T) {
	// Mock OpenAI endpoint that rejects reasoning_effort once with 400 and then succeeds
	attempts := 0
	mockAI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		var reqBody map[string]any
		_ = json.NewDecoder(r.Body).Decode(&reqBody)
		if _, hasReasoning := reqBody["reasoning_effort"]; hasReasoning {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"unsupported parameter: reasoning_effort"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}]}`))
	}))
	defer mockAI.Close()

	app, err := CreateApp(":memory:", true)
	if err != nil {
		t.Fatal(err)
	}
	defer app.DB.Close()

	// 1. Test AI connection fallback
	rec := doReq(t, app.Handler, "POST", "/api/settings/ai/test", map[string]any{
		"apiType": "openai",
		"baseUrl": mockAI.URL,
		"apiKey":  "test-key",
		"model":   "mock-model",
	}, "")
	if rec.Code != 200 || attempts != 2 {
		t.Fatalf("ai test got %d (attempts=%d): %s", rec.Code, attempts, rec.Body.String())
	}

	// 2. Preview template
	rec = doReq(t, app.Handler, "POST", "/api/settings/preview-template", map[string]any{
		"pathTemplate": "{albumArtist}/{album}/{track2} - {title}",
	}, "")
	if rec.Code != 200 {
		t.Fatalf("preview got %d", rec.Code)
	}

	// 3. Environment check
	rec = doReq(t, app.Handler, "GET", "/api/environment", nil, "")
	if rec.Code != 200 {
		t.Fatalf("env got %d", rec.Code)
	}

	// 4. FS browse
	tmp := t.TempDir()
	_ = os.Mkdir(filepath.Join(tmp, "SubDir"), 0o755)
	rec = doReq(t, app.Handler, "GET", "/api/fs/browse?dir="+tmp, nil, "")
	if rec.Code != 200 {
		t.Fatalf("fs browse got %d: %s", rec.Code, rec.Body.String())
	}
	entries := decodeJSON(t, rec)["entries"].([]any)
	if len(entries) != 1 || entries[0].(map[string]any)["name"] != "SubDir" {
		t.Fatalf("unexpected browse entries: %v", entries)
	}

	// 5. Automation & Tasks
	if r := doReq(t, app.Handler, "GET", "/api/automation/status", nil, ""); r.Code != 200 {
		t.Fatalf("automation status got %d", r.Code)
	}
	if r := doReq(t, app.Handler, "GET", "/api/tasks", nil, ""); r.Code != 200 {
		t.Fatalf("tasks got %d", r.Code)
	}
	if r := doReq(t, app.Handler, "GET", "/api/tasks/active", nil, ""); r.Code != 200 {
		t.Fatalf("active tasks got %d", r.Code)
	}
	if r := doReq(t, app.Handler, "GET", "/api/audit/tracks", nil, ""); r.Code != 200 {
		t.Fatalf("audit tracks got %d", r.Code)
	}

	// 6. SSE connection
	ts := httptest.NewServer(app.Handler)
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+"/api/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("sse connect failed: %v", err)
	}
	defer resp.Body.Close()
	if !strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("unexpected sse content-type: %s", resp.Header.Get("Content-Type"))
	}
	scanner := bufio.NewScanner(resp.Body)
	gotConnected := false
	for scanner.Scan() {
		if strings.Contains(scanner.Text(), "event: connected") {
			gotConnected = true
			break
		}
	}
	if !gotConnected {
		t.Fatal("did not receive SSE connected event")
	}
}

func TestRealCueSplitAndApplyCandidateAndTaskEndpoints(t *testing.T) {
	ff := envcheck.ResolveFFmpegBin()
	if ff == "" {
		t.Skip("ffmpeg not installed; skipping CUE split test")
	}

	tmp := t.TempDir()
	srcDir := filepath.Join(tmp, "source")
	tgtDir := filepath.Join(tmp, "target")
	_ = os.MkdirAll(srcDir, 0o755)
	_ = os.MkdirAll(tgtDir, 0o755)

	wavPath := filepath.Join(srcDir, "Album.wav")
	cmd := exec.Command(ff, "-y", "-f", "lavfi", "-i", "anullsrc=r=44100:cl=stereo", "-t", "6", wavPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg generate wav failed: %v\n%s", err, string(out))
	}
	cuePath := filepath.Join(srcDir, "Album.cue")
	cueText := `REM GENRE Pop
REM DATE 2001
PERFORMER "周杰倫"
TITLE "范特西"
FILE "Album.wav" WAVE
  TRACK 01 AUDIO
    TITLE "愛在西元前"
    PERFORMER "周杰倫"
    INDEX 01 00:00:00
  TRACK 02 AUDIO
    TITLE "爸我回來了"
    PERFORMER "周杰倫"
    INDEX 01 00:03:00
`
	if err := os.WriteFile(cuePath, []byte(cueText), 0o644); err != nil {
		t.Fatal(err)
	}

	app, err := CreateApp(":memory:", true)
	if err != nil {
		t.Fatal(err)
	}
	defer app.DB.Close()

	// Configure copy + embedded
	doReq(t, app.Handler, "PUT", "/api/settings", map[string]any{
		"sourceDir":                      srcDir,
		"targetDir":                      tgtDir,
		"organizeMode":                   "copy",
		"metadataWriteMode":              "embedded",
		"writeLyricsSidecar":             false,
		"convertTraditionalToSimplified": true,
		"pathTemplate":                   "{albumArtist}/{album} ({year})/{track2} - {title}",
	}, "")

	// Scan expands CUE into 2 virtual tracks
	rec := doReq(t, app.Handler, "POST", "/api/tracks/scan", nil, "")
	if rec.Code != 200 {
		t.Fatalf("scan failed: %d %s", rec.Code, rec.Body.String())
	}
	resObj := decodeJSON(t, rec)["result"].(map[string]any)
	if int(resObj["totalFound"].(float64)) != 2 {
		t.Fatalf("expected 2 CUE tracks, got %v", resObj)
	}

	// Track 404 check
	if r := doReq(t, app.Handler, "GET", "/api/tracks/nonexistent-id", nil, ""); r.Code != 404 {
		t.Fatalf("expected 404, got %d", r.Code)
	}

	// Inject a candidate with Traditional Chinese and apply it via API
	tracks := app.DB.ListTracks(struct{ Status, Search, Source string }{})
	if len(tracks) != 2 {
		t.Fatalf("expected 2 tracks in DB, got %d", len(tracks))
	}
	t0 := tracks[0]
	cand := models.ScrapeCandidate{
		ID:            "mock:1",
		SourceID:      "netease",
		SourceTrackID: "1",
		Score:         98,
		MatchReason:   "标题精确",
		Title:         "愛在西元前",
		Artist:        "周杰倫",
		AlbumArtist:   models.StrPtr("周杰倫"),
		Album:         models.StrPtr("范特西"),
		Year:          models.IntPtr(2001),
		TrackNumber:   models.IntPtr(1),
		DiscNumber:    models.IntPtr(1),
		Lyrics:        models.StrPtr("[00:00.00] 尋找周杰倫的軌跡"),
	}
	app.DB.UpdateTrackScrapeResult(t0.ID, "pending_scrape", nil, nil, []models.ScrapeCandidate{cand}, nil)

	rec = doReq(t, app.Handler, "POST", "/api/tracks/"+t0.ID+"/apply-candidate", map[string]string{
		"candidateId": "mock:1",
	}, "")
	if rec.Code != 200 {
		t.Fatalf("apply-candidate failed: %d %s", rec.Code, rec.Body.String())
	}
	applied := decodeJSON(t, rec)["track"].(map[string]any)
	scrMeta := applied["scrapedMeta"].(map[string]any)
	if scrMeta["title"] != "爱在西元前" || scrMeta["artist"] != "周杰伦" {
		t.Fatalf("expected simplified conversion on apply-candidate, got %v", scrMeta)
	}

	// Organize CUE virtual track -> lossless split via ffmpeg
	rec = doReq(t, app.Handler, "POST", "/api/tracks/"+t0.ID+"/organize", nil, "")
	if rec.Code != 200 {
		t.Fatalf("cue organize failed: %d %s", rec.Code, rec.Body.String())
	}
	orgPath := decodeJSON(t, rec)["track"].(map[string]any)["targetPath"].(string)
	info, err := os.Stat(orgPath)
	if err != nil || info.Size() == 0 {
		t.Fatalf("split output missing or empty: %s (%v)", orgPath, err)
	}
	if _, err := os.Stat(wavPath); err != nil {
		t.Fatalf("original wav must stay untouched: %v", err)
	}

	// Check GET /api/tracks/{id}
	if r := doReq(t, app.Handler, "GET", "/api/tracks/"+t0.ID, nil, ""); r.Code != 200 {
		t.Fatalf("get track failed: %d", r.Code)
	}

	// Clear finished tasks
	rec = doReq(t, app.Handler, "DELETE", "/api/tasks", nil, "")
	if rec.Code != 200 {
		t.Fatalf("clear tasks failed: %d", rec.Code)
	}
	if int(decodeJSON(t, rec)["cleared"].(float64)) == 0 {
		t.Fatal("expected at least 1 cleared task")
	}

	// Automation run-now blocked when disabled
	if r := doReq(t, app.Handler, "POST", "/api/automation/run-now", nil, ""); r.Code != 400 {
		t.Fatalf("automation run-now should return 400 when disabled, got %d", r.Code)
	}
}

func TestCopyMoveEmbeddedBatchOrganizeAndUndo(t *testing.T) {
	ff := envcheck.ResolveFFmpegBin()
	if ff == "" {
		t.Skip("ffmpeg not installed")
	}
	tmp := t.TempDir()
	srcDir := filepath.Join(tmp, "source")
	tgtDir := filepath.Join(tmp, "target")
	_ = os.MkdirAll(filepath.Join(srcDir, "Jay"), 0o755)
	_ = os.MkdirAll(tgtDir, 0o755)

	mp3Src := filepath.Join(srcDir, "Jay", "01 - 晴天.mp3")
	flacSrc := filepath.Join(srcDir, "Jay", "02 - 轨迹.flac")
	for _, p := range []string{mp3Src, flacSrc} {
		cmd := exec.Command(ff, "-y", "-f", "lavfi", "-i", "anullsrc=r=44100:cl=stereo", "-t", "2", p)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg gen %s failed: %v\n%s", p, err, string(out))
		}
	}

	app, err := CreateApp(":memory:", true)
	if err != nil {
		t.Fatal(err)
	}
	defer app.DB.Close()

	// 1. Copy + embedded mode
	doReq(t, app.Handler, "PUT", "/api/settings", map[string]any{
		"sourceDir":          srcDir,
		"targetDir":          tgtDir,
		"organizeMode":       "copy",
		"metadataWriteMode":  "embedded",
		"writeLyricsSidecar": false,
		"pathTemplate":       "{albumArtist}/{album} ({year})/{track2} - {title}",
	}, "")
	doReq(t, app.Handler, "POST", "/api/tracks/scan", nil, "")

	tracks := app.DB.ListTracks(struct{ Status, Search, Source string }{})
	if len(tracks) != 2 {
		t.Fatalf("expected 2 tracks, got %d", len(tracks))
	}
	for _, tr := range tracks {
		title := "晴天"
		trk := 1
		if strings.Contains(tr.FileName, "轨迹") {
			title = "轨迹"
			trk = 2
		}
		doReq(t, app.Handler, "PATCH", "/api/tracks/"+tr.ID+"/metadata", map[string]any{
			"title":       title,
			"artist":      "周杰伦",
			"albumArtist": "周杰伦",
			"album":       "叶惠美",
			"year":        2003,
			"trackNumber": trk,
			"lyrics":      "[00:00.00] 测试内嵌歌词 " + title,
		}, "")
	}

	// Batch organize
	if r := doReq(t, app.Handler, "POST", "/api/tracks/organize-all", map[string]any{}, ""); r.Code != 200 {
		t.Fatalf("organize-all got %d", r.Code)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if app.DB.GetLibraryStats().Organized == 2 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if got := app.DB.GetLibraryStats().Organized; got != 2 {
		t.Fatalf("expected 2 organized, got %d", got)
	}
	for _, tr := range app.DB.ListTracks(struct{ Status, Search, Source string }{}) {
		if tr.TargetPath == nil {
			t.Fatalf("missing targetPath for %s", tr.FileName)
		}
		readBack := tagger.ReadAudioHeaderMeta(*tr.TargetPath, tr.Ext)
		if models.DerefStr(readBack.Artist) != "周杰伦" || models.DerefStr(readBack.Album) != "叶惠美" {
			t.Fatalf("embedded readback mismatch for %s: %+v", *tr.TargetPath, readBack)
		}
	}

	// Batch undo
	if r := doReq(t, app.Handler, "POST", "/api/tracks/undo-organize-all", map[string]any{}, ""); r.Code != 200 {
		t.Fatalf("undo-organize-all got %d", r.Code)
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if app.DB.GetLibraryStats().PendingOrganize == 2 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if got := app.DB.GetLibraryStats().PendingOrganize; got != 2 {
		t.Fatalf("expected 2 pending_organize after batch undo, got %d", got)
	}

	// 2. Move mode + single undo restores source file
	doReq(t, app.Handler, "PUT", "/api/settings", map[string]any{
		"organizeMode":      "move",
		"metadataWriteMode": "embedded",
	}, "")
	firstID := tracks[0].ID
	firstSrc := tracks[0].SourcePath
	rec := doReq(t, app.Handler, "POST", "/api/tracks/"+firstID+"/organize", nil, "")
	if rec.Code != 200 {
		t.Fatalf("move organize failed: %d %s", rec.Code, rec.Body.String())
	}
	movedTarget := decodeJSON(t, rec)["track"].(map[string]any)["targetPath"].(string)
	if _, err := os.Stat(firstSrc); !os.IsNotExist(err) {
		t.Fatal("source file should have been moved")
	}
	if _, err := os.Stat(movedTarget); err != nil {
		t.Fatalf("moved target missing: %v", err)
	}
	rec = doReq(t, app.Handler, "POST", "/api/tracks/"+firstID+"/undo-organize", nil, "")
	if rec.Code != 200 {
		t.Fatalf("move undo failed: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(firstSrc); err != nil {
		t.Fatalf("source file should be restored after move undo: %v", err)
	}
	if _, err := os.Stat(movedTarget); !os.IsNotExist(err) {
		t.Fatal("moved target should be removed after undo")
	}
}

func TestM4AAndOGGTagEmbeddingFallback(t *testing.T) {
	ff := envcheck.ResolveFFmpegBin()
	if ff == "" {
		t.Skip("ffmpeg not installed")
	}
	tmp := t.TempDir()
	m4aPath := filepath.Join(tmp, "test.m4a")
	oggPath := filepath.Join(tmp, "test.ogg")

	cmdM4A := exec.Command(ff, "-y", "-f", "lavfi", "-i", "anullsrc=r=44100:cl=stereo", "-t", "2", "-c:a", "aac", m4aPath)
	if out, err := cmdM4A.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg m4a failed: %v\n%s", err, string(out))
	}
	cmdOGG := exec.Command(ff, "-y", "-f", "lavfi", "-i", "anullsrc=r=44100:cl=stereo", "-t", "2", "-c:a", "libvorbis", oggPath)
	if _, err := cmdOGG.CombinedOutput(); err != nil {
		t.Logf("skipping ogg test (libvorbis unavailable): %v", err)
		oggPath = ""
	}

	meta := models.TrackMetadata{
		Title:       models.StrPtr("七里香"),
		Artist:      models.StrPtr("周杰伦"),
		AlbumArtist: models.StrPtr("周杰伦"),
		Album:       models.StrPtr("七里香"),
		Year:        models.IntPtr(2004),
		TrackNumber: models.IntPtr(2),
		Genre:       models.StrPtr("Pop"),
	}

	resM4A := tagger.WriteEmbeddedTags(m4aPath, meta, nil)
	if !resM4A.Embedded {
		t.Fatalf("m4a embed failed: %s", resM4A.Note)
	}
	gotM4A := tagger.ReadAudioHeaderMeta(m4aPath, ".m4a")
	if models.DerefStr(gotM4A.Title) != "七里香" || models.DerefStr(gotM4A.Artist) != "周杰伦" {
		t.Fatalf("unexpected m4a readback: title=%q artist=%q", models.DerefStr(gotM4A.Title), models.DerefStr(gotM4A.Artist))
	}

	if oggPath != "" {
		resOGG := tagger.WriteEmbeddedTags(oggPath, meta, nil)
		if !resOGG.Embedded {
			t.Fatalf("ogg embed failed: %s", resOGG.Note)
		}
		gotOGG := tagger.ReadAudioHeaderMeta(oggPath, ".ogg")
		if models.DerefStr(gotOGG.Title) != "七里香" || models.DerefStr(gotOGG.Artist) != "周杰伦" {
			t.Fatalf("unexpected ogg readback: title=%q artist=%q", models.DerefStr(gotOGG.Title), models.DerefStr(gotOGG.Artist))
		}
	}
}

func TestAiAnthropicResponsesAndAuditWorkflow(t *testing.T) {
	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/messages":
			if r.Header.Get("x-api-key") != "ant-key" {
				w.WriteHeader(401)
				return
			}
			_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"OK"}]}`))
		case "/v1/responses":
			_, _ = w.Write([]byte(`{"output_text":"OK"}`))
		case "/v1/chat/completions":
			auditJSON := `{"accuracy":96,"verdict":"高度准确","summary":"标题与歌手匹配准确","checks":[{"field":"title","status":"ok","detail":"一致"},{"field":"artist","status":"ok","detail":"一致"}],"issues":[]}`
			b, _ := json.Marshal(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{"content": auditJSON}}},
			})
			_, _ = w.Write(b)
		default:
			w.WriteHeader(404)
		}
	}))
	defer mockSrv.Close()

	app, err := CreateApp(":memory:", true)
	if err != nil {
		t.Fatal(err)
	}
	defer app.DB.Close()

	// Anthropic test
	rec := doReq(t, app.Handler, "POST", "/api/settings/ai/test", map[string]any{
		"apiType": "anthropic",
		"baseUrl": mockSrv.URL,
		"apiKey":  "ant-key",
		"model":   "claude-test",
	}, "")
	if rec.Code != 200 {
		t.Fatalf("anthropic test failed: %d %s", rec.Code, rec.Body.String())
	}

	// OpenAI Responses test
	rec = doReq(t, app.Handler, "POST", "/api/settings/ai/test", map[string]any{
		"apiType": "openai-responses",
		"baseUrl": mockSrv.URL,
		"apiKey":  "oa-key",
		"model":   "gpt-test",
	}, "")
	if rec.Code != 200 {
		t.Fatalf("responses test failed: %d %s", rec.Code, rec.Body.String())
	}

	// Configure AI audit + mock track
	doReq(t, app.Handler, "PUT", "/api/settings", map[string]any{
		"ai": map[string]any{
			"enabled": true,
			"apiType": "openai",
			"baseUrl": mockSrv.URL + "/v1",
			"apiKey":  "test-key",
			"model":   "mock-audit",
		},
	}, "")
	tmp := t.TempDir()
	fp := filepath.Join(tmp, "01 - 晴天.flac")
	_ = os.WriteFile(fp, []byte("mock"), 0o644)
	tr := app.DB.UpsertScannedTrack(struct {
		SourcePath, RelativePath, FileName, Ext string
		FileSize                                int64
		MtimeMs                                 float64
		Status                                  string
		OriginalMeta                            models.TrackMetadata
		AlbumGroupKey                           string
	}{
		SourcePath: fp, RelativePath: "01 - 晴天.flac", FileName: "01 - 晴天.flac", Ext: ".flac",
		FileSize: 4, Status: "pending_scrape", AlbumGroupKey: "dir::tmp",
		OriginalMeta: models.TrackMetadata{Title: models.StrPtr("晴天"), Artist: models.StrPtr("周杰伦")},
	})

	// Run single AI audit
	rec = doReq(t, app.Handler, "POST", "/api/tracks/"+tr.ID+"/audit", nil, "")
	if rec.Code != 200 {
		t.Fatalf("audit single failed: %d %s", rec.Code, rec.Body.String())
	}
	auditItem := decodeJSON(t, rec)["track"].(map[string]any)
	aiAud := auditItem["aiAudit"].(map[string]any)
	if int(aiAud["accuracy"].(float64)) != 96 || aiAud["verdict"] != "高度准确" {
		t.Fatalf("unexpected audit result: %v", aiAud)
	}

	// Modify metadata -> audit should become stale!
	doReq(t, app.Handler, "PATCH", "/api/tracks/"+tr.ID+"/metadata", map[string]any{
		"title": "晴天 (Live)",
	}, "")
	rec = doReq(t, app.Handler, "GET", "/api/audit/tracks", nil, "")
	if rec.Code != 200 {
		t.Fatalf("list audit tracks failed: %d", rec.Code)
	}
	items := decodeJSON(t, rec)["tracks"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["isAuditStale"] != true {
		t.Fatalf("expected isAuditStale=true after edit, got %v", items)
	}
}

func TestAutomationPipelineEndToEnd(t *testing.T) {
	tmp := t.TempDir()
	srcDir := filepath.Join(tmp, "source")
	tgtDir := filepath.Join(tmp, "target")
	_ = os.MkdirAll(srcDir, 0o755)
	_ = os.MkdirAll(tgtDir, 0o755)
	_ = os.WriteFile(filepath.Join(srcDir, "01 - 晴天.flac"), []byte("fLaC-auto-test"), 0o644)

	app, err := CreateApp(":memory:", true)
	if err != nil {
		t.Fatal(err)
	}
	defer app.DB.Close()

	doReq(t, app.Handler, "PUT", "/api/settings", map[string]any{
		"sourceDir": srcDir,
		"targetDir": tgtDir,
		"automation": map[string]any{
			"enabled": true,
			"autoScan": map[string]any{
				"enabled": true,
				"mode":    "poll",
			},
		},
	}, "")

	rec := doReq(t, app.Handler, "POST", "/api/automation/run-now", nil, "")
	if rec.Code != 200 {
		t.Fatalf("automation run-now failed: %d %s", rec.Code, rec.Body.String())
	}
	body := decodeJSON(t, rec)
	stats := body["stats"].(map[string]any)
	if int(stats["total"].(float64)) != 1 {
		t.Fatalf("expected 1 scanned track via automation, got %v", stats)
	}
	status := body["status"].(map[string]any)
	if !strings.Contains(status["lastResult"].(string), "扫描新增 1 首") {
		t.Fatalf("unexpected automation lastResult: %v", status)
	}
}

func TestLiveScraperProvidersSmoke(t *testing.T) {
	if os.Getenv("SONICTAG_LIVE_TEST") != "1" {
		t.Skip("set SONICTAG_LIVE_TEST=1 to run live network scraper checks")
	}
	q := scraper.ScrapeQuery{
		Title:    "十年",
		Artist:   models.StrPtr("陈奕迅"),
		Album:    models.StrPtr("黑白灰"),
		Duration: models.IntPtr(205),
	}
	ctx := scraper.ScraperContext{}
	for _, src := range []string{"netease", "kugou", "kuwo", "itunes"} {
		cands, err := scraper.SearchProvider(src, q, ctx)
		if err != nil {
			t.Errorf("provider %s error: %v", src, err)
			continue
		}
		if len(cands) == 0 {
			t.Errorf("provider %s returned 0 candidates", src)
			continue
		}
		if strings.Contains(cands[0].Title, "&nbsp;") || strings.Contains(cands[0].Artist, "&nbsp;") {
			t.Errorf("provider %s leaked &nbsp; HTML entity: %q / %q", src, cands[0].Title, cands[0].Artist)
		}
		t.Logf("provider %s: %d hits, top=%q by %q (score=%d)", src, len(cands), cands[0].Title, cands[0].Artist, cands[0].Score)
	}
	if qqCands, err := scraper.SearchProvider("qq", q, ctx); err != nil {
		t.Logf("provider qq warning: %v", err)
	} else if len(qqCands) == 0 {
		t.Logf("provider qq returned 0 candidates (may be temporarily rate-limited with code 2001)")
	} else {
		t.Logf("provider qq: %d hits, top=%q by %q (score=%d)", len(qqCands), qqCands[0].Title, qqCands[0].Artist, qqCands[0].Score)
	}
}
