package aiaudit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/MyFaith/sonictag/packages/server/internal/ai"
	"github.com/MyFaith/sonictag/packages/server/internal/chinese"
	"github.com/MyFaith/sonictag/packages/server/internal/db"
	"github.com/MyFaith/sonictag/packages/server/internal/events"
	"github.com/MyFaith/sonictag/packages/server/internal/models"
	"github.com/MyFaith/sonictag/packages/server/internal/tagger"
	"github.com/MyFaith/sonictag/packages/server/internal/template"
)

var (
	lrcHeaderRe = regexp.MustCompile(`(?i)^\[(?:ti|ar|al|by|offset|re|ve|id|hash|sign|qq|total|language|kana|tool):[^\]]*\]$`)
	lrcTimeRe   = regexp.MustCompile(`\[\d{1,3}:\d{2}(?:\.\d{1,3})?\]`)
	syncedLrcRe = regexp.MustCompile(`\[\d{2}:\d{2}`)
)

func ExtractLyricsSnippet(raw *string, maxLines, maxChars int) string {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return ""
	}
	var lines []string
	for _, line := range strings.Split(*raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || lrcHeaderRe.MatchString(trimmed) {
			continue
		}
		cleaned := strings.TrimSpace(lrcTimeRe.ReplaceAllString(trimmed, ""))
		if cleaned == "" {
			continue
		}
		lines = append(lines, cleaned)
		if len(lines) >= maxLines {
			break
		}
	}
	joined := strings.Join(lines, " / ")
	runes := []rune(joined)
	if len(runes) > maxChars {
		return string(runes[:maxChars]) + "…"
	}
	return joined
}

func ResolveTargetDisplayPath(track models.TrackRecord, settings models.AppSettings) string {
	if track.TargetPath != nil && *track.TargetPath != "" {
		if strings.TrimSpace(settings.TargetDir) != "" {
			if rel, err := filepath.Rel(settings.TargetDir, *track.TargetPath); err == nil && !strings.HasPrefix(rel, "..") {
				return strings.ReplaceAll(rel, "\\", "/")
			}
		}
		return *track.TargetPath
	}
	eff := track.OriginalMeta
	if track.ScrapedMeta != nil {
		eff = track.OriginalMeta.MergedWith(*track.ScrapedMeta)
	}
	return template.RenderPathTemplate(settings.PathTemplate, eff, track.Ext).RelativePath
}

func ComputeChangedTagFields(track models.TrackRecord, settings models.AppSettings) []string {
	eff := track.OriginalMeta
	if track.ScrapedMeta != nil {
		eff = track.OriginalMeta.MergedWith(*track.ScrapedMeta)
	}
	norm := func(val *string) string {
		if val == nil {
			return ""
		}
		trimmed := strings.TrimSpace(*val)
		if trimmed == "" {
			return ""
		}
		if settings.ConvertTraditionalToSimplified {
			return chinese.ToSimplifiedStr(trimmed)
		}
		return trimmed
	}
	intToStr := func(v *int) *string {
		if v == nil {
			return nil
		}
		s := strconv.Itoa(*v)
		return &s
	}

	type pair struct {
		field string
		orig  *string
		eff   *string
	}
	pairs := []pair{
		{"title", track.OriginalMeta.Title, eff.Title},
		{"artist", track.OriginalMeta.Artist, eff.Artist},
		{"albumArtist", track.OriginalMeta.AlbumArtist, eff.AlbumArtist},
		{"album", track.OriginalMeta.Album, eff.Album},
		{"year", intToStr(track.OriginalMeta.Year), intToStr(eff.Year)},
		{"trackNumber", intToStr(track.OriginalMeta.TrackNumber), intToStr(eff.TrackNumber)},
		{"discNumber", intToStr(track.OriginalMeta.DiscNumber), intToStr(eff.DiscNumber)},
		{"genre", track.OriginalMeta.Genre, eff.Genre},
	}

	changed := []string{}
	for _, p := range pairs {
		if norm(p.orig) != norm(p.eff) {
			changed = append(changed, p.field)
		}
	}
	return changed
}

func ComputeTrackAuditSnapshotHash(track models.TrackRecord, settings models.AppSettings) string {
	eff := track.OriginalMeta
	if track.ScrapedMeta != nil {
		eff = track.OriginalMeta.MergedWith(*track.ScrapedMeta)
	}
	lyricsLen := 0
	if track.OriginalMeta.Lyrics != nil {
		lyricsLen = len(*track.OriginalMeta.Lyrics)
	}
	payload := map[string]any{
		"relativePath":      track.RelativePath,
		"targetDisplayPath": ResolveTargetDisplayPath(track, settings),
		"matchedSource":     track.MatchedSource,
		"original": map[string]any{
			"title":            track.OriginalMeta.Title,
			"artist":           track.OriginalMeta.Artist,
			"albumArtist":      track.OriginalMeta.AlbumArtist,
			"album":            track.OriginalMeta.Album,
			"year":             track.OriginalMeta.Year,
			"trackNumber":      track.OriginalMeta.TrackNumber,
			"discNumber":       track.OriginalMeta.DiscNumber,
			"genre":            track.OriginalMeta.Genre,
			"hasEmbeddedCover": track.OriginalMeta.HasEmbeddedCover,
			"lyricsLen":        lyricsLen,
		},
		"target": map[string]any{
			"title":       eff.Title,
			"artist":      eff.Artist,
			"albumArtist": eff.AlbumArtist,
			"album":       eff.Album,
			"year":        eff.Year,
			"trackNumber": eff.TrackNumber,
			"discNumber":  eff.DiscNumber,
			"genre":       eff.Genre,
			"coverUrl":    eff.CoverURL,
			"lyricsHead":  ExtractLyricsSnippet(eff.Lyrics, 4, 140),
		},
	}
	b, _ := json.Marshal(payload)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:16]
}

func fieldLabel(field string) string {
	switch field {
	case "title":
		return "歌曲标题"
	case "artist":
		return "艺术家"
	case "albumArtist":
		return "专辑艺术家"
	case "album":
		return "专辑名"
	case "year":
		return "发行年份"
	case "trackNumber":
		return "音轨号"
	case "discNumber":
		return "碟片号"
	case "genre":
		return "流派"
	case "cover":
		return "专辑封面"
	case "lyrics":
		return "歌词内容"
	default:
		return ""
	}
}

func normalizeChecks(raw any) []models.AiAuditFieldCheck {
	arr, ok := raw.([]any)
	if !ok {
		return []models.AiAuditFieldCheck{}
	}
	byField := map[string]models.AiAuditFieldCheck{}
	order := []string{}
	for _, item := range arr {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		field, _ := obj["field"].(string)
		label := fieldLabel(field)
		if label == "" {
			continue
		}
		status := "ok"
		if s, ok := obj["status"].(string); ok {
			if s == "error" || s == "warn" {
				status = s
			}
		}
		detail := "一致"
		if status != "ok" {
			detail = "存在差异"
		}
		if d, ok := obj["detail"].(string); ok && strings.TrimSpace(d) != "" {
			detail = strings.TrimSpace(d)
		}
		if _, exists := byField[field]; !exists {
			order = append(order, field)
		}
		byField[field] = models.AiAuditFieldCheck{
			Field:  field,
			Label:  label,
			Status: status,
			Detail: detail,
		}
	}
	out := make([]models.AiAuditFieldCheck, 0, len(order))
	for _, k := range order {
		out = append(out, byField[k])
	}
	return out
}

func assertAiReady(settings models.AppSettings) error {
	if !settings.Ai.Enabled || strings.TrimSpace(settings.Ai.APIKey) == "" || strings.TrimSpace(settings.Ai.Model) == "" {
		return fmt.Errorf("请先在系统设置 → AI 配置中启用并填写完整的 AI 接口配置")
	}
	return nil
}

func AuditSingleTrack(database *db.AppDatabase, trackID string) (*models.TrackRecord, error) {
	settings := database.GetSettings()
	if err := assertAiReady(settings); err != nil {
		return nil, err
	}

	track := database.GetTrackByID(trackID)
	if track == nil {
		return nil, fmt.Errorf("未找到音轨: %s", trackID)
	}

	eff := track.OriginalMeta
	if track.ScrapedMeta != nil {
		eff = track.OriginalMeta.MergedWith(*track.ScrapedMeta)
	}
	targetDisplayPath := ResolveTargetDisplayPath(*track, settings)
	snapshotHash := ComputeTrackAuditSnapshotHash(*track, settings)

	var targetCoverURL *string
	if eff.CoverURL != nil {
		if trimmed := strings.TrimSpace(*eff.CoverURL); trimmed != "" {
			targetCoverURL = &trimmed
		}
	}
	var coverAccessible *bool
	if targetCoverURL != nil {
		buf := tagger.DownloadCoverBuffer(targetCoverURL)
		ok := len(buf) > 256
		coverAccessible = &ok
	}

	var coverConsensus *bool
	if track.AlbumGroupKey != "" && targetCoverURL != nil {
		if maj := database.GetMajorityCoverURLForAlbumGroup(track.AlbumGroupKey); maj != "" {
			match := maj == *targetCoverURL
			coverConsensus = &match
		}
	}

	duplicateTrackNum := false
	if track.AlbumGroupKey != "" && eff.TrackNumber != nil {
		targetDisc := 1
		if eff.DiscNumber != nil {
			targetDisc = *eff.DiscNumber
		}
		for _, s := range database.ListTracks(db.TrackListFilters{}) {
			if s.AlbumGroupKey != track.AlbumGroupKey || s.ID == track.ID {
				continue
			}
			sm := s.OriginalMeta
			if s.ScrapedMeta != nil {
				sm = s.OriginalMeta.MergedWith(*s.ScrapedMeta)
			}
			sDisc := 1
			if sm.DiscNumber != nil {
				sDisc = *sm.DiscNumber
			}
			if sm.TrackNumber != nil && *sm.TrackNumber == *eff.TrackNumber && sDisc == targetDisc {
				duplicateTrackNum = true
				break
			}
		}
	}

	sourceName := "未刮削"
	if track.MatchedSource != nil && *track.MatchedSource != "" {
		sourceName = models.GetSourceDisplayName(*track.MatchedSource)
	}
	origSnippet := ExtractLyricsSnippet(track.OriginalMeta.Lyrics, 6, 220)
	targetSnippet := ExtractLyricsSnippet(eff.Lyrics, 6, 220)
	var origPreview, targetPreview any
	if origSnippet != "" {
		origPreview = origSnippet
	}
	if targetSnippet != "" {
		targetPreview = targetSnippet
	}

	systemPrompt := strings.Join([]string{
		"你是一个严谨且简洁的音乐曲库质检专家。请核对单首音乐的「整理前原始信息」与「刮削/整理后信息」（含全部标签、封面与歌词），给出准确率百分比（0-100）。",
		"重要判定规则：",
		"1. 属于「合理规范化/平台版本正常差异」的改动，对应字段 check 的 status 必须标为 \"ok\"，不要扣分，也不要写入 issues。",
		"2. 只有存在「真实异常或需人工确认的问题」时，才标为 \"warn\" 或 \"error\" 并写入 issues。",
		"3. 输出务必精炼：summary 用 1 句话概括结论；issues 只列真正的问题（每条不超过 20 字，无问题则为空数组 []）；checks 中 detail 控制在 15 字以内。",
		"4. 必须严格输出合法 JSON（不要 markdown 说明文字）：",
		`{"accuracy":95,"verdict":"高度准确","summary":"1句话中文总结","checks":[{"field":"title","status":"ok|warn|error","detail":"简短说明"},{"field":"artist","status":"ok|warn|error","detail":"..."},{"field":"albumArtist","status":"ok|warn|error","detail":"..."},{"field":"album","status":"ok|warn|error","detail":"..."},{"field":"year","status":"ok|warn|error","detail":"..."},{"field":"trackNumber","status":"ok|warn|error","detail":"..."},{"field":"discNumber","status":"ok|warn|error","detail":"..."},{"field":"genre","status":"ok|warn|error","detail":"..."},{"field":"cover","status":"ok|warn|error","detail":"..."},{"field":"lyrics","status":"ok|warn|error","detail":"..."}],"issues":["简短问题点"]}`,
	}, "\n")

	hasOrigCover := (track.OriginalMeta.HasEmbeddedCover != nil && *track.OriginalMeta.HasEmbeddedCover) || track.OriginalMeta.CoverURL != nil
	hasOrigLyrics := track.OriginalMeta.Lyrics != nil && strings.TrimSpace(*track.OriginalMeta.Lyrics) != ""
	hasTargetLyrics := eff.Lyrics != nil && strings.TrimSpace(*eff.Lyrics) != ""
	isSynced := eff.Lyrics != nil && syncedLrcRe.MatchString(*eff.Lyrics)

	comparison := map[string]any{
		"status":                         track.Status,
		"matchedSource":                  sourceName,
		"convertTraditionalToSimplified": settings.ConvertTraditionalToSimplified,
		"original": map[string]any{
			"relativePath":     track.RelativePath,
			"fileName":         track.FileName,
			"title":            track.OriginalMeta.Title,
			"artist":           track.OriginalMeta.Artist,
			"albumArtist":      track.OriginalMeta.AlbumArtist,
			"album":            track.OriginalMeta.Album,
			"year":             track.OriginalMeta.Year,
			"trackNumber":      track.OriginalMeta.TrackNumber,
			"discNumber":       track.OriginalMeta.DiscNumber,
			"genre":            track.OriginalMeta.Genre,
			"durationSec":      track.OriginalMeta.Duration,
			"hasEmbeddedCover": hasOrigCover,
			"hasLyrics":        hasOrigLyrics,
			"lyricsPreview":    origPreview,
		},
		"target": map[string]any{
			"targetRelativePath":          targetDisplayPath,
			"title":                       eff.Title,
			"artist":                      eff.Artist,
			"albumArtist":                 eff.AlbumArtist,
			"album":                       eff.Album,
			"year":                        eff.Year,
			"trackNumber":                 eff.TrackNumber,
			"discNumber":                  eff.DiscNumber,
			"duplicateTrackNumberInAlbum": duplicateTrackNum,
			"genre":                       eff.Genre,
			"coverUrl":                    targetCoverURL,
			"coverAccessible":             coverAccessible,
			"coverMatchesAlbumConsensus":  coverConsensus,
			"hasLyrics":                   hasTargetLyrics,
			"isSyncedLyrics":              isSynced,
			"lyricsPreview":               targetPreview,
		},
	}

	pretty, _ := json.MarshalIndent(comparison, "", "  ")
	raw, err := ai.CallAiModel(settings.Ai, systemPrompt, "请核对以下歌曲的整理前后信息：\n"+string(pretty), 35000)
	if err != nil {
		return nil, err
	}
	parsed, err := ai.ExtractJSONObject(raw)
	if err != nil {
		return nil, err
	}

	accuracy := 0
	if n, ok := parsed["accuracy"].(float64); ok {
		accuracy = int(math.Round(n))
		if accuracy < 0 {
			accuracy = 0
		} else if accuracy > 100 {
			accuracy = 100
		}
	}
	verdict := ""
	if v, ok := parsed["verdict"].(string); ok {
		verdict = strings.TrimSpace(v)
	}
	if verdict == "" {
		if accuracy >= 90 {
			verdict = "高度准确"
		} else if accuracy >= 70 {
			verdict = "存在疑点"
		} else {
			verdict = "明显错配"
		}
	}
	summary := "已完成 AI 核对"
	if s, ok := parsed["summary"].(string); ok && strings.TrimSpace(s) != "" {
		summary = strings.TrimSpace(s)
	}
	issues := []string{}
	if arr, ok := parsed["issues"].([]any); ok {
		for _, item := range arr {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				issues = append(issues, strings.TrimSpace(s))
			}
		}
	}

	modelName := settings.Ai.Model
	result := models.AiAuditResult{
		Accuracy:        accuracy,
		Verdict:         verdict,
		Summary:         summary,
		Checks:          normalizeChecks(parsed["checks"]),
		Issues:          issues,
		CoverAccessible: coverAccessible,
		SnapshotHash:    snapshotHash,
		Model:           &modelName,
		CheckedAt:       time.Now().UTC().Format(time.RFC3339Nano),
	}

	updated := database.UpdateTrackAiAudit(track.ID, &result)
	if updated == nil {
		return nil, fmt.Errorf("保存 AI 核对结果失败")
	}
	return updated, nil
}

func AuditBatchTracks(database *db.AppDatabase, hub *events.EventHub, trackIDs []string) (models.BatchResult, error) {
	settings := database.GetSettings()
	if err := assertAiReady(settings); err != nil {
		return models.BatchResult{}, err
	}

	seen := map[string]struct{}{}
	var targets []models.TrackRecord
	for _, id := range trackIDs {
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		if t := database.GetTrackByID(id); t != nil && !hub.IsTrackBusy(t.ID) {
			targets = append(targets, *t)
		}
	}
	if len(targets) == 0 {
		return models.BatchResult{}, nil
	}

	total := len(targets)
	scope := "batch"
	if total == 1 {
		scope = "single"
	}
	ids := make([]string, total)
	for i, t := range targets {
		ids[i] = t.ID
	}

	task := database.CreateTaskHistory("audit", fmt.Sprintf("AI 核对 %d 首音乐", total))
	startMsg := fmt.Sprintf("开始 AI 核对 %d 首音乐", total)
	hub.StartTask(task.ID, "audit", scope, ids, 0, total, startMsg)
	hub.EmitProgress(models.TaskProgressEvent{
		TaskID:   task.ID,
		TaskType: "audit",
		Scope:    &scope,
		Phase:    "started",
		Current:  0,
		Total:    total,
		Message:  startMsg,
		TrackIDs: ids,
	})
	defer hub.FinishTask(task.ID)

	succeeded := 0
	failed := 0
	for i, t := range targets {
		updated, err := AuditSingleTrack(database, t.ID)
		if err != nil {
			failed++
			errMsg := err.Error()
			msg := fmt.Sprintf("AI 核对失败 (%d/%d): %s - %s", i+1, total, t.FileName, errMsg)
			database.AppendTaskLogEntry(task.ID, models.TaskLogEntry{
				TrackID:  &t.ID,
				FileName: t.FileName,
				Status:   "failed",
				Message:  &errMsg,
			})
			hub.UpdateTask(task.ID, i+1, total, msg)
			hub.EmitProgress(models.TaskProgressEvent{
				TaskID:   task.ID,
				TaskType: "audit",
				Scope:    &scope,
				Phase:    "progress",
				Current:  i + 1,
				Total:    total,
				Message:  msg,
				TrackID:  &t.ID,
			})
			continue
		}
		succeeded++
		accStr := "-"
		var accPtr *int
		detailMsg := fmt.Sprintf("AI 核对 (%d/%d): %s", i+1, total, t.FileName)
		if updated.AiAudit != nil {
			accStr = strconv.Itoa(updated.AiAudit.Accuracy)
			a := updated.AiAudit.Accuracy
			accPtr = &a
			detailMsg = fmt.Sprintf("%s (%d%%): %s", updated.AiAudit.Verdict, updated.AiAudit.Accuracy, updated.AiAudit.Summary)
		}
		msg := fmt.Sprintf("AI 核对 (%d/%d): %s · 准确率 %s%%", i+1, total, t.FileName, accStr)
		database.AppendTaskLogEntry(task.ID, models.TaskLogEntry{
			TrackID:    &t.ID,
			FileName:   t.FileName,
			Status:     "succeeded",
			MatchScore: accPtr,
			Message:    &detailMsg,
		})
		hub.UpdateTask(task.ID, i+1, total, msg)
		hub.EmitProgress(models.TaskProgressEvent{
			TaskID:   task.ID,
			TaskType: "audit",
			Scope:    &scope,
			Phase:    "progress",
			Current:  i + 1,
			Total:    total,
			Message:  msg,
			TrackID:  &t.ID,
		})
	}

	summary := fmt.Sprintf("AI 核对完成：共 %d 首，成功 %d 首，失败 %d 首", total, succeeded, failed)
	finalStatus := "completed"
	if failed > 0 && succeeded == 0 {
		finalStatus = "failed"
	}
	database.FinishTaskHistory(task.ID, finalStatus, summary, total, succeeded, failed)
	hub.EmitProgress(models.TaskProgressEvent{
		TaskID:   task.ID,
		TaskType: "audit",
		Scope:    &scope,
		Phase:    "completed",
		Current:  total,
		Total:    total,
		Message:  summary,
	})
	return models.BatchResult{Total: total, Succeeded: succeeded, Failed: failed}, nil
}
