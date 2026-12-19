package automation

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/MyFaith/sonictag/packages/server/internal/db"
	"github.com/MyFaith/sonictag/packages/server/internal/events"
	"github.com/MyFaith/sonictag/packages/server/internal/models"
	"github.com/MyFaith/sonictag/packages/server/internal/organizer"
	"github.com/MyFaith/sonictag/packages/server/internal/scanner"
	"github.com/MyFaith/sonictag/packages/server/internal/scraper"
	"github.com/fsnotify/fsnotify"
)

func isMediaOrCuePath(p string) bool {
	ext := strings.ToLower(filepath.Ext(p))
	if ext == "" {
		return true
	}
	return ext == ".cue" || scanner.IsAudioExt(ext)
}

func getTrackScore(t models.TrackRecord) int64 {
	if len(t.Candidates) > 0 {
		return int64(t.Candidates[0].Score)
	}
	if t.ScrapedMeta != nil {
		return 100
	}
	return 0
}

func trackHasCover(t models.TrackRecord) bool {
	if t.ScrapedMeta != nil && t.ScrapedMeta.CoverURL != nil && *t.ScrapedMeta.CoverURL != "" {
		return true
	}
	if t.OriginalMeta.CoverURL != nil && *t.OriginalMeta.CoverURL != "" {
		return true
	}
	return t.OriginalMeta.HasEmbeddedCover != nil && *t.OriginalMeta.HasEmbeddedCover
}

func trackHasLyrics(t models.TrackRecord) bool {
	if t.ScrapedMeta != nil && t.ScrapedMeta.Lyrics != nil && strings.TrimSpace(*t.ScrapedMeta.Lyrics) != "" {
		return true
	}
	return t.OriginalMeta.Lyrics != nil && strings.TrimSpace(*t.OriginalMeta.Lyrics) != ""
}

type Manager struct {
	db              *db.AppDatabase
	events          *events.EventHub
	mu              sync.Mutex
	started         bool
	running         bool
	watching        bool
	watchDir        string
	lastRunAt       string
	lastResult      string
	nextScheduledAt string
	stopCh          chan struct{}
	watcher         *fsnotify.Watcher
}

func New(database *db.AppDatabase, hub *events.EventHub) *Manager {
	return &Manager{
		db:     database,
		events: hub,
	}
}

func (m *Manager) Start() {
	m.mu.Lock()
	m.started = true
	m.mu.Unlock()
	m.Reload()

	settings := m.db.GetSettings()
	if settings.Automation.Enabled &&
		settings.Automation.AutoScan.Enabled &&
		settings.Automation.AutoScan.RunOnStartup &&
		strings.TrimSpace(settings.SourceDir) != "" {
		go func() {
			time.Sleep(2 * time.Second)
			m.TriggerPipeline("启动自动检测", false)
		}()
	}
}

func (m *Manager) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.started = false
	m.clearLocked()
}

func (m *Manager) clearLocked() {
	if m.stopCh != nil {
		close(m.stopCh)
		m.stopCh = nil
	}
	if m.watcher != nil {
		_ = m.watcher.Close()
		m.watcher = nil
	}
	m.watching = false
	m.watchDir = ""
	m.nextScheduledAt = ""
}

func addRecursiveWatch(w *fsnotify.Watcher, root string) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if p != root && strings.HasPrefix(d.Name(), ".") {
			return filepath.SkipDir
		}
		_ = w.Add(p)
		return nil
	})
}

func (m *Manager) Reload() {
	m.mu.Lock()
	m.clearLocked()
	if !m.started {
		m.mu.Unlock()
		return
	}

	settings := m.db.GetSettings()
	auto := settings.Automation
	if !auto.Enabled || !auto.AutoScan.Enabled || strings.TrimSpace(settings.SourceDir) == "" {
		m.mu.Unlock()
		return
	}

	stopCh := make(chan struct{})
	m.stopCh = stopCh
	mode := auto.AutoScan.Mode
	settleDelay := time.Duration(auto.AutoScan.SettleDelaySeconds) * time.Second
	if settleDelay < 3*time.Second {
		settleDelay = 3 * time.Second
	}
	intervalMins := auto.AutoScan.IntervalMinutes
	if intervalMins < 1 {
		intervalMins = 1
	}

	// 1. Recursive filesystem watcher
	if mode == "watch" || mode == "both" {
		if info, err := os.Stat(settings.SourceDir); err == nil && info.IsDir() {
			if w, err := fsnotify.NewWatcher(); err == nil {
				if err := addRecursiveWatch(w, settings.SourceDir); err == nil {
					m.watcher = w
					m.watching = true
					m.watchDir = settings.SourceDir
					go m.watchLoop(w, stopCh, settleDelay)
				} else {
					_ = w.Close()
				}
			}
		}
	}

	// 2. Periodic poll timer
	if mode == "poll" || mode == "both" {
		interval := time.Duration(intervalMins) * time.Minute
		m.nextScheduledAt = time.Now().UTC().Add(interval).Format(time.RFC3339Nano)
		go m.pollLoop(stopCh, interval)
	}
	m.mu.Unlock()
}

func (m *Manager) watchLoop(w *fsnotify.Watcher, stopCh <-chan struct{}, settleDelay time.Duration) {
	var timer *time.Timer
	var timerCh <-chan time.Time
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()

	for {
		select {
		case <-stopCh:
			return
		case ev, ok := <-w.Events:
			if !ok {
				return
			}
			if ev.Has(fsnotify.Create) {
				if info, err := os.Stat(ev.Name); err == nil && info.IsDir() && !strings.HasPrefix(filepath.Base(ev.Name), ".") {
					_ = addRecursiveWatch(w, ev.Name)
				}
			}
			if isMediaOrCuePath(ev.Name) {
				if timer != nil {
					timer.Stop()
				}
				timer = time.NewTimer(settleDelay)
				timerCh = timer.C
			}
		case _, ok := <-w.Errors:
			if !ok {
				return
			}
		case <-timerCh:
			timerCh = nil
			m.TriggerPipeline("检测到源目录文件变更", false)
		}
	}
}

func (m *Manager) pollLoop(stopCh <-chan struct{}, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			m.mu.Lock()
			m.nextScheduledAt = time.Now().UTC().Add(interval).Format(time.RFC3339Nano)
			m.mu.Unlock()
			m.TriggerPipeline("定时轮询检测", false)
		}
	}
}

func (m *Manager) GetStatus() models.AutomationRuntimeStatus {
	settings := m.db.GetSettings()
	m.mu.Lock()
	defer m.mu.Unlock()
	optPtr := func(s string) *string {
		if s == "" {
			return nil
		}
		v := s
		return &v
	}
	return models.AutomationRuntimeStatus{
		Enabled:         settings.Automation.Enabled,
		Running:         m.running,
		Watching:        m.watching,
		WatchDir:        optPtr(m.watchDir),
		LastRunAt:       optPtr(m.lastRunAt),
		LastResult:      optPtr(m.lastResult),
		NextScheduledAt: optPtr(m.nextScheduledAt),
	}
}

func (m *Manager) RunNow() models.AutomationRuntimeStatus {
	m.TriggerPipeline("手动立即执行", false)
	return m.GetStatus()
}

func (m *Manager) TriggerPipeline(reason string, ignoreMasterSwitch bool) {
	settings := m.db.GetSettings()
	auto := settings.Automation
	if !ignoreMasterSwitch && !auto.Enabled {
		return
	}

	m.mu.Lock()
	if m.running || m.events.HasBatchTask("") {
		m.lastRunAt = time.Now().UTC().Format(time.RFC3339Nano)
		m.lastResult = reason + "：已有任务正在运行，跳过本次执行"
		m.mu.Unlock()
		return
	}
	if !auto.AutoScan.Enabled && !auto.AutoScrape.Enabled && !auto.AutoOrganize.Enabled {
		m.lastRunAt = time.Now().UTC().Format(time.RFC3339Nano)
		m.lastResult = reason + "：未启用任何自动化步骤"
		m.mu.Unlock()
		return
	}
	m.running = true
	m.mu.Unlock()

	var summaryParts []string
	var runErr error

	runErr = func() error {
		var newlyAddedIDs []string
		var scrapedTargetIDs []string

		// Step 1: Auto Scan
		if auto.AutoScan.Enabled {
			if strings.TrimSpace(settings.SourceDir) == "" {
				summaryParts = append(summaryParts, "跳过扫描（未配置源目录）")
			} else {
				before := map[string]struct{}{}
				for _, t := range m.db.ListTracks(db.TrackListFilters{}) {
					before[t.ID] = struct{}{}
				}
				scanRes, err := scanner.RunIncrementalScan(m.db, m.events)
				if err != nil {
					return err
				}
				for _, t := range m.db.ListTracks(db.TrackListFilters{}) {
					if _, existed := before[t.ID]; !existed && t.Status == "pending_scrape" {
						newlyAddedIDs = append(newlyAddedIDs, t.ID)
					}
				}
				if len(newlyAddedIDs) > 0 {
					summaryParts = append(summaryParts, fmt.Sprintf("扫描新增 %d 首", len(newlyAddedIDs)))
				} else {
					summaryParts = append(summaryParts, fmt.Sprintf("扫描完成（共 %d 首，无新曲）", scanRes.TotalFound))
				}
			}
		}

		// Step 2: Auto Scrape
		if auto.AutoScrape.Enabled {
			var targets []string
			if auto.AutoScrape.Scope == "new_only" {
				targets = append(targets, newlyAddedIDs...)
			} else {
				for _, t := range m.db.ListTracks(db.TrackListFilters{}) {
					if t.Status == "pending_scrape" || (!auto.AutoScrape.SkipFailed && t.Status == "error" && t.ScrapedMeta == nil) {
						targets = append(targets, t.ID)
					}
				}
			}
			if auto.AutoScrape.MaxPerRun > 0 && int64(len(targets)) > auto.AutoScrape.MaxPerRun {
				targets = targets[:auto.AutoScrape.MaxPerRun]
			}
			if len(targets) > 0 {
				scrapedTargetIDs = targets
				res, err := scraper.ScrapeBatchTracks(m.db, m.events, targets)
				if err != nil {
					return err
				}
				summaryParts = append(summaryParts, fmt.Sprintf("刮削成功 %d/%d", res.Succeeded, res.Total))
			} else {
				summaryParts = append(summaryParts, "无需刮削")
			}
		}

		// Step 3: Auto Organize
		if auto.AutoOrganize.Enabled {
			if strings.TrimSpace(settings.TargetDir) == "" {
				summaryParts = append(summaryParts, "跳过整理（未配置整理目录）")
			} else {
				sessionIDs := map[string]struct{}{}
				for _, id := range newlyAddedIDs {
					sessionIDs[id] = struct{}{}
				}
				for _, id := range scrapedTargetIDs {
					sessionIDs[id] = struct{}{}
				}
				allPending := m.db.ListTracks(db.TrackListFilters{Status: "pending_organize"})
				var pending []models.TrackRecord
				if auto.AutoOrganize.Scope == "new_only" {
					for _, t := range allPending {
						if _, ok := sessionIDs[t.ID]; ok {
							pending = append(pending, t)
						}
					}
				} else {
					pending = allPending
				}

				skipped := 0
				var eligible []string
				for _, t := range pending {
					if getTrackScore(t) < auto.AutoOrganize.MinMatchScore {
						skipped++
						continue
					}
					if auto.AutoOrganize.RequireCover && !trackHasCover(t) {
						skipped++
						continue
					}
					if auto.AutoOrganize.RequireLyrics && !trackHasLyrics(t) {
						skipped++
						continue
					}
					eligible = append(eligible, t.ID)
				}
				if auto.AutoOrganize.MaxPerRun > 0 && int64(len(eligible)) > auto.AutoOrganize.MaxPerRun {
					eligible = eligible[:auto.AutoOrganize.MaxPerRun]
				}
				if len(eligible) > 0 {
					res, err := organizer.OrganizeBatchTracks(m.db, m.events, eligible)
					if err != nil {
						return err
					}
					skipNote := ""
					if skipped > 0 {
						skipNote = fmt.Sprintf("（%d 首未达自动整理条件跳过）", skipped)
					}
					summaryParts = append(summaryParts, fmt.Sprintf("整理成功 %d/%d%s", res.Succeeded, res.Total, skipNote))
				} else if skipped > 0 {
					summaryParts = append(summaryParts, fmt.Sprintf("整理跳过 %d 首（未达匹配分/条件）", skipped))
				} else {
					summaryParts = append(summaryParts, "无需整理")
				}
			}
		}
		return nil
	}()

	m.mu.Lock()
	m.lastRunAt = time.Now().UTC().Format(time.RFC3339Nano)
	if runErr != nil {
		m.lastResult = fmt.Sprintf("%s失败：%v", reason, runErr)
	} else {
		m.lastResult = fmt.Sprintf("%s：%s", reason, strings.Join(summaryParts, " · "))
	}
	m.running = false
	m.mu.Unlock()
}
