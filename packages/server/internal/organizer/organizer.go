package organizer

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/MyFaith/sonictag/packages/server/internal/db"
	"github.com/MyFaith/sonictag/packages/server/internal/envcheck"
	"github.com/MyFaith/sonictag/packages/server/internal/events"
	"github.com/MyFaith/sonictag/packages/server/internal/models"
	"github.com/MyFaith/sonictag/packages/server/internal/tagger"
	"github.com/MyFaith/sonictag/packages/server/internal/template"
)

var audioExtRe = regexp.MustCompile(`(?i)\.(flac|mp3|m4a|aac|wav|ogg|opus|aiff|alac|ape|wv|dsf|dff|wma)$`)

func resolveAbs(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	return filepath.Clean(abs)
}

func isStrictSubPath(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func removeFileIfExists(p string) bool {
	if err := os.Remove(p); err == nil {
		return true
	}
	return false
}

func cleanupPreviousOrganizedArtifacts(oldTargetPath, resolvedTargetRoot string, removeAudioFile bool) []string {
	resolvedOld := resolveAbs(oldTargetPath)
	if !isStrictSubPath(resolvedTargetRoot, resolvedOld) {
		return nil
	}

	var removed []string
	if removeAudioFile && removeFileIfExists(resolvedOld) {
		removed = append(removed, filepath.Base(resolvedOld))
	}

	oldDir := filepath.Dir(resolvedOld)
	oldBase := strings.TrimSuffix(filepath.Base(resolvedOld), filepath.Ext(resolvedOld))
	for _, sidecar := range []string{oldBase + ".nfo", oldBase + ".lrc"} {
		if removeFileIfExists(filepath.Join(oldDir, sidecar)) {
			removed = append(removed, sidecar)
		}
	}

	curDir := oldDir
	for isStrictSubPath(resolvedTargetRoot, curDir) {
		entries, err := os.ReadDir(curDir)
		if err != nil {
			break
		}
		hasAudio := false
		allDisposable := true
		for _, e := range entries {
			name := e.Name()
			if audioExtRe.MatchString(name) {
				hasAudio = true
			}
			if name != "cover.jpg" && name != "album.nfo" && name != "artist.nfo" && name != ".DS_Store" {
				allDisposable = false
			}
		}
		if !hasAudio && allDisposable {
			for _, e := range entries {
				_ = removeFileIfExists(filepath.Join(curDir, e.Name()))
			}
		}
		entriesAfter, err := os.ReadDir(curDir)
		if err == nil && len(entriesAfter) == 0 {
			if err := os.Remove(curDir); err == nil {
				curDir = filepath.Dir(curDir)
				continue
			}
		}
		break
	}
	return removed
}

func resolveNonConflictingPath(desiredPath, previousTargetPath string) string {
	if previousTargetPath != "" && desiredPath == previousTargetPath {
		return desiredPath
	}
	if _, err := os.Stat(desiredPath); os.IsNotExist(err) {
		return desiredPath
	}

	dir := filepath.Dir(desiredPath)
	ext := filepath.Ext(desiredPath)
	base := strings.TrimSuffix(filepath.Base(desiredPath), ext)
	if base == "" {
		base = "track"
	}
	for i := 2; i <= 99; i++ {
		candidate := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
	return filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, time.Now().UnixMilli(), ext))
}

func formatCueSec(sec float64) string {
	m := int(math.Floor(sec / 60.0))
	s := int(math.Floor(math.Mod(sec, 60.0)))
	return fmt.Sprintf("%02d:%02d", m, s)
}

func extractCueTrackLossless(cue *models.CueTrackInfo, targetPath string) error {
	bin := envcheck.ResolveFFmpegBin()
	if bin == "" {
		return fmt.Errorf("整轨 CUE 分轨需要系统安装 ffmpeg，请先安装 ffmpeg 后重试")
	}

	args := []string{
		"-hide_banner", "-loglevel", "error", "-y",
		"-i", cue.AudioPath,
		"-ss", fmt.Sprintf("%.4f", cue.StartSec),
	}
	if cue.EndSec != nil && *cue.EndSec > cue.StartSec {
		args = append(args, "-to", fmt.Sprintf("%.4f", *cue.EndSec))
	}
	args = append(args, "-vn")
	if strings.ToLower(filepath.Ext(targetPath)) == ".flac" {
		args = append(args, "-c:a", "flac")
	} else {
		args = append(args, "-c:a", "copy")
	}
	args = append(args, targetPath)

	out, err := exec.Command(bin, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("CUE 整轨切割失败: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

func copyFile(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dest)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(dest)
		return err
	}
	return out.Close()
}

func moveFileSmart(src, dest string) error {
	err := os.Rename(src, dest)
	if err == nil {
		return nil
	}
	if errors.Is(err, syscall.EXDEV) {
		if cErr := copyFile(src, dest); cErr != nil {
			return cErr
		}
		return os.Remove(src)
	}
	return err
}

func OrganizeSingleTrack(
	database *db.AppDatabase,
	hub *events.EventHub,
	trackID string,
	partOfBatch bool,
	parentTaskID string,
) (*models.TrackRecord, error) {
	track := database.GetTrackByID(trackID)
	if track == nil {
		return nil, fmt.Errorf("未找到音轨: %s", trackID)
	}
	if !partOfBatch && hub.IsTrackBusy(trackID) {
		return nil, fmt.Errorf("该曲目正在刮削或整理中，请勿重复提交")
	}
	if track.Status == "pending_scrape" || (track.ScrapedMeta == nil && track.MatchedSource == nil) {
		return nil, fmt.Errorf("该曲目尚未刮削，只有刮削完成后才能进行整理")
	}

	settings := database.GetSettings()
	if strings.TrimSpace(settings.TargetDir) == "" {
		return nil, fmt.Errorf("请先在设置页面配置整理目录（Target Directory）")
	}
	mode := settings.OrganizeMode

	var singleTask *models.TaskHistoryItem
	scope := "single"
	if !partOfBatch {
		t := database.CreateTaskHistory("organize", "单曲整理: "+track.FileName)
		singleTask = &t
		startMsg := "正在整理: " + track.FileName
		hub.StartTask(t.ID, "organize", scope, []string{track.ID}, 0, 1, startMsg)
		hub.EmitProgress(models.TaskProgressEvent{
			TaskID:   t.ID,
			TaskType: "organize",
			Scope:    &scope,
			Phase:    "started",
			Current:  0,
			Total:    1,
			Message:  startMsg,
			TrackID:  &track.ID,
			TrackIDs: []string{track.ID},
		})
	}

	logTaskID := parentTaskID
	if singleTask != nil {
		logTaskID = singleTask.ID
	}

	updated, orgErr := organizeSingleInner(database, track, settings, mode, logTaskID)
	if orgErr != nil {
		msg := orgErr.Error()
		database.UpdateTrackOrganizeResult(track.ID, "error", track.TargetPath, track.OrganizeMode, track.OrganizedAt, &msg)
		if logTaskID != "" {
			database.AppendTaskLogEntry(logTaskID, models.TaskLogEntry{
				TrackID:      &track.ID,
				FileName:     track.FileName,
				Status:       "failed",
				OrganizeMode: &mode,
				Message:      &msg,
			})
		}
		if singleTask != nil {
			database.FinishTaskHistory(singleTask.ID, "failed", fmt.Sprintf("单曲整理失败: %s - %s", track.FileName, msg), 1, 0, 1)
			hub.EmitProgress(models.TaskProgressEvent{
				TaskID:   singleTask.ID,
				TaskType: "organize",
				Scope:    &scope,
				Phase:    "failed",
				Current:  1,
				Total:    1,
				Message:  "整理失败: " + msg,
				TrackID:  &track.ID,
			})
			hub.FinishTask(singleTask.ID)
		}
		return nil, orgErr
	}

	if singleTask != nil {
		doneMsg := "单曲整理完成: " + track.FileName
		database.FinishTaskHistory(singleTask.ID, "completed", doneMsg, 1, 1, 0)
		hub.EmitProgress(models.TaskProgressEvent{
			TaskID:   singleTask.ID,
			TaskType: "organize",
			Scope:    &scope,
			Phase:    "completed",
			Current:  1,
			Total:    1,
			Message:  doneMsg,
			TrackID:  &track.ID,
		})
		hub.FinishTask(singleTask.ID)
	}
	return updated, nil
}

func organizeSingleInner(
	database *db.AppDatabase,
	track *models.TrackRecord,
	settings models.AppSettings,
	mode string,
	logTaskID string,
) (*models.TrackRecord, error) {
	resolvedTargetRoot := resolveAbs(settings.TargetDir)
	previousTargetPath := ""
	if track.TargetPath != nil && *track.TargetPath != "" {
		previousTargetPath = resolveAbs(*track.TargetPath)
	}
	cueInfo := track.OriginalMeta.Cue

	effectiveSrc := track.SourcePath
	if cueInfo != nil {
		effectiveSrc = cueInfo.AudioPath
	}
	if _, err := os.Stat(effectiveSrc); err != nil {
		if cueInfo == nil && previousTargetPath != "" {
			if _, err2 := os.Stat(previousTargetPath); err2 == nil {
				effectiveSrc = previousTargetPath
			} else {
				return nil, fmt.Errorf("源文件不存在: %s", effectiveSrc)
			}
		} else {
			return nil, fmt.Errorf("源文件不存在: %s", effectiveSrc)
		}
	}

	effectiveMeta := track.OriginalMeta.Clone()
	if track.ScrapedMeta != nil {
		effectiveMeta = track.OriginalMeta.MergedWith(*track.ScrapedMeta)
	}
	if (effectiveMeta.TotalDiscs == nil || *effectiveMeta.TotalDiscs <= 1) && track.AlbumGroupKey != "" {
		maxDisc := database.GetMaxDiscForAlbumGroup(track.AlbumGroupKey)
		if maxDisc > 1 {
			effectiveMeta.TotalDiscs = &maxDisc
		}
	}

	rendered := template.RenderPathTemplate(settings.PathTemplate, effectiveMeta, track.Ext)
	desiredParts := append([]string{resolvedTargetRoot}, rendered.FolderSegments...)
	desiredParts = append(desiredParts, rendered.FileName)
	desiredTargetPath := filepath.Clean(filepath.Join(desiredParts...))

	if !isStrictSubPath(resolvedTargetRoot, desiredTargetPath) {
		return nil, fmt.Errorf("目标路径越界，请检查命名模板配置")
	}
	if err := os.MkdirAll(filepath.Dir(desiredTargetPath), 0o755); err != nil {
		return nil, err
	}

	targetPath := resolveNonConflictingPath(desiredTargetPath, previousTargetPath)
	pathChanged := previousTargetPath != "" && previousTargetPath != targetPath
	absSrc := resolveAbs(effectiveSrc)

	if cueInfo != nil {
		if err := extractCueTrackLossless(cueInfo, targetPath); err != nil {
			return nil, err
		}
	} else if mode == "copy" {
		if absSrc != targetPath {
			if err := copyFile(effectiveSrc, targetPath); err != nil {
				return nil, err
			}
		}
	} else if mode == "move" {
		if absSrc != targetPath {
			if err := moveFileSmart(effectiveSrc, targetPath); err != nil {
				return nil, err
			}
		}
	} else if mode == "hardlink" {
		if absSrc != targetPath {
			if _, err := os.Stat(targetPath); err == nil {
				_ = os.Remove(targetPath)
			}
			if err := os.Link(effectiveSrc, targetPath); err != nil {
				if errors.Is(err, syscall.EXDEV) {
					return nil, fmt.Errorf("硬链接失败（跨文件系统/分区不支持硬链接），请确保源目录与整理目录在同一磁盘分区，或改用「复制」模式")
				}
				if errors.Is(err, syscall.ENOTSUP) || errors.Is(err, syscall.EOPNOTSUPP) || errors.Is(err, syscall.ENOSYS) {
					return nil, fmt.Errorf("硬链接失败（SMB/网络挂载盘或当前文件系统不支持硬链接），请到系统设置改用「复制」或「移动」模式，或在 NAS 本机路径部署运行")
				}
				return nil, err
			}
		}
	}

	fields := settings.ScrapeFields
	filtered := models.TrackMetadata{}
	if fields.Title {
		filtered.Title = models.CloneStrPtr(effectiveMeta.Title)
	}
	if fields.Artist {
		filtered.Artist = models.CloneStrPtr(effectiveMeta.Artist)
	}
	if fields.AlbumArtist {
		filtered.AlbumArtist = models.CloneStrPtr(effectiveMeta.AlbumArtist)
	}
	if fields.Album {
		filtered.Album = models.CloneStrPtr(effectiveMeta.Album)
	}
	if fields.Year {
		filtered.Year = models.CloneIntPtr(effectiveMeta.Year)
	}
	if fields.TrackNumber {
		filtered.TrackNumber = models.CloneIntPtr(effectiveMeta.TrackNumber)
		filtered.TotalTracks = models.CloneIntPtr(effectiveMeta.TotalTracks)
	}
	if fields.DiscNumber {
		filtered.DiscNumber = models.CloneIntPtr(effectiveMeta.DiscNumber)
	}
	if fields.Genre {
		filtered.Genre = models.CloneStrPtr(effectiveMeta.Genre)
	}
	if fields.Lyrics {
		filtered.Lyrics = models.CloneStrPtr(effectiveMeta.Lyrics)
	}

	writeMode := settings.MetadataWriteMode
	if mode == "hardlink" {
		writeMode = "sidecar"
	} else if writeMode == "" {
		writeMode = "embedded"
	}

	preferredCoverURL := effectiveMeta.CoverURL
	if writeMode == "sidecar" && track.AlbumGroupKey != "" {
		if maj := database.GetMajorityCoverURLForAlbumGroup(track.AlbumGroupKey); maj != "" {
			preferredCoverURL = &maj
		}
	}

	var coverBuf []byte
	if fields.Cover {
		coverBuf = tagger.DownloadCoverBuffer(preferredCoverURL)
		if len(coverBuf) == 0 && effectiveMeta.CoverURL != nil && (preferredCoverURL == nil || *preferredCoverURL != *effectiveMeta.CoverURL) {
			coverBuf = tagger.DownloadCoverBuffer(effectiveMeta.CoverURL)
		}
	}

	writtenFiles := []string{filepath.Base(targetPath)}
	baseNoExt := strings.TrimSuffix(filepath.Base(targetPath), filepath.Ext(targetPath))
	hasLyrics := fields.Lyrics && filtered.Lyrics != nil && strings.TrimSpace(*filtered.Lyrics) != ""

	if writeMode == "embedded" {
		useExternalLrc := settings.WriteLyricsSidecar
		embeddedMeta := filtered.Clone()
		if useExternalLrc {
			embeddedMeta.Lyrics = nil
		}
		var embedCover []byte
		if fields.Cover {
			embedCover = coverBuf
		}
		embedRes := tagger.WriteEmbeddedTags(targetPath, embeddedMeta, embedCover)
		if embedRes.Embedded {
			parts := []string{"内嵌标签"}
			if fields.Cover && len(coverBuf) > 0 {
				parts = append(parts, "内嵌封面")
			}
			if !useExternalLrc && hasLyrics {
				parts = append(parts, "内嵌歌词")
			}
			writtenFiles = append(writtenFiles, strings.Join(parts, " + "))
		} else if embedRes.Note != "" {
			writtenFiles = append(writtenFiles, embedRes.Note)
		}
		if useExternalLrc && hasLyrics {
			if err := tagger.WriteSidecarFiles(targetPath, filtered, nil, tagger.SidecarOptions{
				WriteLyrics: true,
				TargetRoot:  resolvedTargetRoot,
			}); err != nil {
				return nil, err
			}
			writtenFiles = append(writtenFiles, baseNoExt+".lrc")
		}
	} else {
		hasAnyNfo := fields.Title || fields.Artist || fields.AlbumArtist || fields.Album ||
			fields.Year || fields.TrackNumber || fields.DiscNumber || fields.Genre
		if err := tagger.WriteSidecarFiles(targetPath, filtered, coverBuf, tagger.SidecarOptions{
			WriteLyrics: fields.Lyrics,
			WriteCover:  fields.Cover,
			WriteNFO:    hasAnyNfo,
			TargetRoot:  resolvedTargetRoot,
		}); err != nil {
			return nil, err
		}
		if hasAnyNfo {
			writtenFiles = append(writtenFiles, baseNoExt+".nfo")
		}
		if hasLyrics {
			writtenFiles = append(writtenFiles, baseNoExt+".lrc")
		}
		if fields.Cover && len(coverBuf) > 0 {
			writtenFiles = append(writtenFiles, "cover.jpg")
		}
	}

	var cleanedFiles []string
	if pathChanged {
		audioAlreadyMoved := mode == "move" && absSrc == previousTargetPath
		cleanedFiles = cleanupPreviousOrganizedArtifacts(previousTargetPath, resolvedTargetRoot, !audioAlreadyMoved)
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	updated := database.UpdateTrackOrganizeResult(track.ID, "organized", &targetPath, &mode, &now, nil)
	if updated == nil {
		return nil, fmt.Errorf("更新曲目状态失败")
	}

	if logTaskID != "" {
		var notes []string
		if cueInfo != nil {
			endStr := "结尾"
			if cueInfo.EndSec != nil {
				endStr = formatCueSec(*cueInfo.EndSec)
			}
			notes = append(notes, fmt.Sprintf("CUE 无损分轨 (%s → %s)", formatCueSec(cueInfo.StartSec), endStr))
		}
		if len(cleanedFiles) > 0 {
			notes = append(notes, "已自动清理旧整理文件: "+strings.Join(cleanedFiles, ", "))
		}
		var msgPtr *string
		if len(notes) > 0 {
			s := strings.Join(notes, " · ")
			msgPtr = &s
		}
		database.AppendTaskLogEntry(logTaskID, models.TaskLogEntry{
			TrackID:           &track.ID,
			FileName:          track.FileName,
			Status:            "succeeded",
			TargetPath:        &targetPath,
			OrganizeMode:      &mode,
			MetadataWriteMode: &writeMode,
			WrittenFiles:      writtenFiles,
			Message:           msgPtr,
		})
	}
	return updated, nil
}

func OrganizeBatchTracks(database *db.AppDatabase, hub *events.EventHub, trackIDs []string) (models.BatchResult, error) {
	var rawTargets []models.TrackRecord
	if len(trackIDs) > 0 {
		for _, id := range trackIDs {
			if t := database.GetTrackByID(id); t != nil && t.Status != "pending_scrape" && (t.ScrapedMeta != nil || t.MatchedSource != nil) {
				rawTargets = append(rawTargets, *t)
			}
		}
	} else {
		rawTargets = database.ListTracks(db.TrackListFilters{Status: "pending_organize"})
	}

	var targets []models.TrackRecord
	for _, t := range rawTargets {
		if !hub.IsTrackBusy(t.ID) {
			targets = append(targets, t)
		}
	}
	if len(targets) == 0 {
		return models.BatchResult{}, nil
	}

	targetIDs := make([]string, len(targets))
	for i, t := range targets {
		targetIDs[i] = t.ID
	}
	total := len(targets)
	task := database.CreateTaskHistory("organize", fmt.Sprintf("批量整理 %d 首音乐", total))
	startMsg := fmt.Sprintf("开始批量整理 %d 首音乐", total)
	scope := "batch"
	hub.StartTask(task.ID, "organize", scope, targetIDs, 0, total, startMsg)
	hub.EmitProgress(models.TaskProgressEvent{
		TaskID:   task.ID,
		TaskType: "organize",
		Scope:    &scope,
		Phase:    "started",
		Current:  0,
		Total:    total,
		Message:  startMsg,
		TrackIDs: targetIDs,
	})
	defer hub.FinishTask(task.ID)

	succeeded := 0
	failed := 0
	for i, t := range targets {
		updated, err := OrganizeSingleTrack(database, hub, t.ID, true, task.ID)
		if err != nil {
			failed++
			msg := fmt.Sprintf("整理失败 (%d/%d): %s - %v", i+1, total, t.FileName, err)
			hub.UpdateTask(task.ID, i+1, total, msg)
			hub.EmitProgress(models.TaskProgressEvent{
				TaskID:   task.ID,
				TaskType: "organize",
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
		destName := ""
		if updated.TargetPath != nil {
			destName = filepath.Base(*updated.TargetPath)
		}
		msg := fmt.Sprintf("整理 (%d/%d): %s → %s", i+1, total, t.FileName, destName)
		hub.UpdateTask(task.ID, i+1, total, msg)
		hub.EmitProgress(models.TaskProgressEvent{
			TaskID:   task.ID,
			TaskType: "organize",
			Scope:    &scope,
			Phase:    "progress",
			Current:  i + 1,
			Total:    total,
			Message:  msg,
			TrackID:  &t.ID,
		})
	}

	summary := fmt.Sprintf("批量整理完成：共 %d 首，成功 %d 首，失败 %d 首", total, succeeded, failed)
	finalStatus := "completed"
	if failed > 0 && succeeded == 0 {
		finalStatus = "failed"
	}
	database.FinishTaskHistory(task.ID, finalStatus, summary, total, succeeded, failed)
	hub.EmitProgress(models.TaskProgressEvent{
		TaskID:   task.ID,
		TaskType: "organize",
		Scope:    &scope,
		Phase:    "completed",
		Current:  total,
		Total:    total,
		Message:  summary,
	})
	return models.BatchResult{Total: total, Succeeded: succeeded, Failed: failed}, nil
}

func undoOrganizeTrackInternal(database *db.AppDatabase, track *models.TrackRecord, resolvedTargetRoot, taskID string) (*models.TrackRecord, string, error) {
	targetPath := resolveAbs(models.DerefStr(track.TargetPath))
	restoredToSource := false
	isCue := track.OriginalMeta.Cue != nil
	isMove := track.OrganizeMode != nil && *track.OrganizeMode == "move" && !isCue

	if isMove {
		if _, err := os.Stat(targetPath); err == nil {
			if _, errSrc := os.Stat(track.SourcePath); os.IsNotExist(errSrc) {
				if err := os.MkdirAll(filepath.Dir(track.SourcePath), 0o755); err != nil {
					return nil, "", err
				}
				if err := moveFileSmart(targetPath, track.SourcePath); err != nil {
					return nil, "", err
				}
				restoredToSource = true
			}
		}
	}

	removed := cleanupPreviousOrganizedArtifacts(targetPath, resolvedTargetRoot, !restoredToSource)
	updated := database.UpdateTrackOrganizeResult(track.ID, "pending_organize", nil, nil, nil, nil)
	if updated == nil {
		return nil, "", fmt.Errorf("更新曲目状态失败")
	}

	summary := "已撤销整理文件: " + track.FileName
	if restoredToSource {
		summary = "已撤销整理并还原源文件: " + track.FileName
	}
	detailMsg := "目标文件已不存在，已重置为待整理状态"
	if len(removed) > 0 {
		prefix := "已"
		if restoredToSource {
			prefix = "已移回源目录，并"
		}
		detailMsg = prefix + "清理整理产物: " + strings.Join(removed, ", ")
	} else if restoredToSource {
		detailMsg = "已将音频文件移回源目录"
	}

	database.AppendTaskLogEntry(taskID, models.TaskLogEntry{
		TrackID:      &track.ID,
		FileName:     track.FileName,
		Status:       "succeeded",
		TargetPath:   &targetPath,
		OrganizeMode: track.OrganizeMode,
		Message:      &detailMsg,
	})
	return updated, summary, nil
}

func UndoOrganizeTrack(database *db.AppDatabase, hub *events.EventHub, trackID string) (*models.TrackRecord, error) {
	track := database.GetTrackByID(trackID)
	if track == nil {
		return nil, fmt.Errorf("未找到音轨: %s", trackID)
	}
	if hub.IsTrackBusy(trackID) {
		return nil, fmt.Errorf("该曲目正在刮削或整理中，请稍后再试")
	}
	if track.Status != "organized" || track.TargetPath == nil {
		return nil, fmt.Errorf("该曲目尚未整理，无需撤销")
	}

	settings := database.GetSettings()
	targetAbs := resolveAbs(*track.TargetPath)
	resolvedRoot := filepath.Dir(targetAbs)
	if strings.TrimSpace(settings.TargetDir) != "" {
		resolvedRoot = resolveAbs(settings.TargetDir)
	}

	task := database.CreateTaskHistory("organize", "撤销整理: "+track.FileName)
	updated, summary, err := undoOrganizeTrackInternal(database, track, resolvedRoot, task.ID)
	if err != nil {
		msg := err.Error()
		database.AppendTaskLogEntry(task.ID, models.TaskLogEntry{
			TrackID:    &track.ID,
			FileName:   track.FileName,
			Status:     "failed",
			TargetPath: &targetAbs,
			Message:    &msg,
		})
		database.FinishTaskHistory(task.ID, "failed", fmt.Sprintf("撤销整理失败: %s - %s", track.FileName, msg), 1, 0, 1)
		return nil, err
	}
	database.FinishTaskHistory(task.ID, "completed", summary, 1, 1, 0)
	return updated, nil
}

func UndoOrganizeBatchTracks(database *db.AppDatabase, hub *events.EventHub, trackIDs []string) (models.BatchResult, error) {
	var rawTargets []models.TrackRecord
	if len(trackIDs) > 0 {
		for _, id := range trackIDs {
			if t := database.GetTrackByID(id); t != nil {
				rawTargets = append(rawTargets, *t)
			}
		}
	} else {
		rawTargets = database.ListTracks(db.TrackListFilters{Status: "organized"})
	}

	var targets []models.TrackRecord
	for _, t := range rawTargets {
		if t.Status == "organized" && t.TargetPath != nil && !hub.IsTrackBusy(t.ID) {
			targets = append(targets, t)
		}
	}
	if len(targets) == 0 {
		return models.BatchResult{}, nil
	}

	total := len(targets)
	ids := make([]string, total)
	for i, t := range targets {
		ids[i] = t.ID
	}
	task := database.CreateTaskHistory("organize", fmt.Sprintf("批量撤销整理 %d 首音乐", total))
	startMsg := fmt.Sprintf("开始批量撤销整理 %d 首音乐", total)
	scope := "batch"
	hub.StartTask(task.ID, "organize", scope, ids, 0, total, startMsg)
	hub.EmitProgress(models.TaskProgressEvent{
		TaskID:   task.ID,
		TaskType: "organize",
		Scope:    &scope,
		Phase:    "started",
		Current:  0,
		Total:    total,
		Message:  startMsg,
		TrackIDs: ids,
	})
	defer hub.FinishTask(task.ID)

	settings := database.GetSettings()
	succeeded := 0
	failed := 0
	for i, t := range targets {
		targetAbs := resolveAbs(*t.TargetPath)
		root := filepath.Dir(targetAbs)
		if strings.TrimSpace(settings.TargetDir) != "" {
			root = resolveAbs(settings.TargetDir)
		}
		_, _, err := undoOrganizeTrackInternal(database, &t, root, task.ID)
		if err != nil {
			failed++
			errMsg := err.Error()
			database.AppendTaskLogEntry(task.ID, models.TaskLogEntry{
				TrackID:    &t.ID,
				FileName:   t.FileName,
				Status:     "failed",
				TargetPath: t.TargetPath,
				Message:    &errMsg,
			})
			msg := fmt.Sprintf("撤销失败 (%d/%d): %s - %s", i+1, total, t.FileName, errMsg)
			hub.UpdateTask(task.ID, i+1, total, msg)
			hub.EmitProgress(models.TaskProgressEvent{
				TaskID:   task.ID,
				TaskType: "organize",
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
		msg := fmt.Sprintf("撤销 (%d/%d): %s", i+1, total, t.FileName)
		hub.UpdateTask(task.ID, i+1, total, msg)
		hub.EmitProgress(models.TaskProgressEvent{
			TaskID:   task.ID,
			TaskType: "organize",
			Scope:    &scope,
			Phase:    "progress",
			Current:  i + 1,
			Total:    total,
			Message:  msg,
			TrackID:  &t.ID,
		})
	}

	summary := fmt.Sprintf("批量撤销完成：共 %d 首，成功 %d 首，失败 %d 首", total, succeeded, failed)
	database.FinishTaskHistory(task.ID, "completed", summary, total, succeeded, failed)
	hub.EmitProgress(models.TaskProgressEvent{
		TaskID:   task.ID,
		TaskType: "organize",
		Scope:    &scope,
		Phase:    "completed",
		Current:  total,
		Total:    total,
		Message:  summary,
	})
	return models.BatchResult{Total: total, Succeeded: succeeded, Failed: failed}, nil
}
