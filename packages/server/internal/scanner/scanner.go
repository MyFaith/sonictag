package scanner

import (
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/MyFaith/sonictag/packages/server/internal/cue"
	"github.com/MyFaith/sonictag/packages/server/internal/db"
	"github.com/MyFaith/sonictag/packages/server/internal/events"
	"github.com/MyFaith/sonictag/packages/server/internal/models"
	"github.com/MyFaith/sonictag/packages/server/internal/pathmeta"
	"github.com/MyFaith/sonictag/packages/server/internal/tagger"
)

var audioExtensions = map[string]struct{}{
	".flac": {}, ".mp3": {}, ".m4a": {}, ".aac": {}, ".ogg": {}, ".opus": {},
	".wav": {}, ".aiff": {}, ".alac": {}, ".wma": {}, ".ape": {}, ".wv": {},
	".dsf": {}, ".dff": {},
}

var ignoredDirs = map[string]struct{}{
	".git": {}, "node_modules": {}, "@eaDir": {}, "#recycle": {}, ".Trash": {},
}

func IsAudioExt(ext string) bool {
	_, ok := audioExtensions[strings.ToLower(ext)]
	return ok
}

func walkMediaFiles(rootDir string) (audioFiles, cueFiles []string) {
	_ = filepath.WalkDir(rootDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if path != rootDir {
			name := d.Name()
			if d.IsDir() {
				if strings.HasPrefix(name, ".") {
					return filepath.SkipDir
				}
				if _, ignored := ignoredDirs[name]; ignored {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasPrefix(name, ".") {
				return nil
			}
		}
		if d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		if ext == ".cue" {
			cueFiles = append(cueFiles, path)
		} else if IsAudioExt(ext) {
			audioFiles = append(audioFiles, path)
		}
		return nil
	})
	return audioFiles, cueFiles
}

func buildAlbumGroupKey(relativePath string, meta models.TrackMetadata) string {
	normalizedDir := pathmeta.PosixDirname(relativePath)
	var dirSegs []string
	if normalizedDir != "" && normalizedDir != "." {
		for _, p := range strings.Split(normalizedDir, "/") {
			if p != "" {
				dirSegs = append(dirSegs, p)
			}
		}
	}
	effectiveDir := strings.ToLower(normalizedDir)
	if len(dirSegs) >= 2 && pathmeta.IsDiscSubdir(dirSegs[len(dirSegs)-1]) {
		effectiveDir = strings.ToLower(strings.Join(dirSegs[:len(dirSegs)-1], "/"))
	}

	album := strings.ToLower(strings.TrimSpace(models.DerefStr(meta.Album)))
	albumArtist := strings.ToLower(strings.TrimSpace(models.DerefStr(meta.AlbumArtist)))
	if albumArtist == "" {
		albumArtist = strings.ToLower(strings.TrimSpace(models.DerefStr(meta.Artist)))
	}

	if album != "" && !pathmeta.IsDiscSubdir(album) && albumArtist != "" {
		return albumArtist + "::" + album
	}
	if effectiveDir != "" && effectiveDir != "." {
		return "dir::" + effectiveDir
	}
	return "single::" + strings.ToLower(relativePath)
}

func fileMtimeMs(info os.FileInfo) float64 {
	return float64(info.ModTime().UnixNano()) / 1e6
}

func canonPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return filepath.Clean(r)
	}
	return filepath.Clean(p)
}

func RunIncrementalScan(database *db.AppDatabase, hub *events.EventHub) (models.ScanResult, error) {
	settings := database.GetSettings()
	if strings.TrimSpace(settings.SourceDir) == "" {
		return models.ScanResult{}, fmt.Errorf("请先在设置页面配置源目录（Source Directory）")
	}

	info, err := os.Stat(settings.SourceDir)
	if err != nil || !info.IsDir() {
		return models.ScanResult{}, fmt.Errorf("源目录不存在或不可访问: %s", settings.SourceDir)
	}
	if hub.HasBatchTask("scan") {
		return models.ScanResult{}, fmt.Errorf("扫描任务正在进行中，请稍候")
	}

	task := database.CreateTaskHistory("scan", "扫描目录 "+settings.SourceDir)
	startMsg := "正在扫描目录: " + settings.SourceDir
	scope := "batch"
	hub.StartTask(task.ID, "scan", scope, nil, 0, 0, startMsg)
	hub.EmitProgress(models.TaskProgressEvent{
		TaskID:   task.ID,
		TaskType: "scan",
		Scope:    &scope,
		Phase:    "started",
		Message:  startMsg,
	})
	defer hub.FinishTask(task.ID)

	res, scanErr := runScanInner(database, hub, task.ID, settings.SourceDir)
	if scanErr != nil {
		msg := fmt.Sprintf("扫描失败: %v", scanErr)
		database.FinishTaskHistory(task.ID, "failed", msg, 0, 0, 1)
		hub.EmitProgress(models.TaskProgressEvent{
			TaskID:   task.ID,
			TaskType: "scan",
			Scope:    &scope,
			Phase:    "failed",
			Message:  msg,
		})
		return models.ScanResult{}, scanErr
	}
	return res, nil
}

func runScanInner(database *db.AppDatabase, hub *events.EventHub, taskID, sourceDir string) (models.ScanResult, error) {
	audioFiles, cueFiles := walkMediaFiles(sourceDir)

	var singleFileCues []*cue.ParsedSingleFileCue
	cueHandled := map[string]struct{}{}
	for _, cp := range cueFiles {
		if parsed := cue.ParseSingleFileCue(cp); parsed != nil {
			cueHandled[canonPath(parsed.AudioPath)] = struct{}{}
			singleFileCues = append(singleFileCues, parsed)
		}
	}

	var standalone []string
	for _, af := range audioFiles {
		if _, handled := cueHandled[canonPath(af)]; !handled {
			standalone = append(standalone, af)
		}
	}

	cueTrackCount := 0
	for _, c := range singleFileCues {
		cueTrackCount += len(c.Tracks)
	}
	totalItems := len(standalone) + cueTrackCount

	existingSet := map[string]struct{}{}
	addedOrUpdated := 0
	skippedUnchanged := 0
	processedCount := 0
	scope := "batch"

	// 1. CUE-expanded virtual tracks
	for _, c := range singleFileCues {
		audioStat, err1 := os.Stat(c.AudioPath)
		cueStat, err2 := os.Stat(c.CuePath)
		if err1 != nil || err2 != nil {
			continue
		}
		combinedMtime := math.Max(fileMtimeMs(audioStat), fileMtimeMs(cueStat))
		ext := strings.ToLower(filepath.Ext(c.AudioPath))
		if ext == "" {
			ext = ".wav"
		}
		relAudio, err := filepath.Rel(sourceDir, c.AudioPath)
		if err != nil {
			relAudio = c.AudioPath
		}
		relAudio = strings.ReplaceAll(relAudio, "\\", "/")
		relDir := pathmeta.PosixDirname(relAudio)

		var fmtMeta *models.TrackMetadata
		for _, ct := range c.Tracks {
			trackTag := fmt.Sprintf("%02d", ct.TrackNumber)
			virtualSourcePath := fmt.Sprintf("%s#track=%s", c.AudioPath, trackTag)
			existingSet[virtualSourcePath] = struct{}{}

			if existing := database.GetTrackBySourcePath(virtualSourcePath); existing != nil {
				if existing.FileSize == audioStat.Size() &&
					math.Abs(existing.MtimeMs-combinedMtime) < 1.0 &&
					existing.OriginalMeta.Cue != nil &&
					existing.OriginalMeta.Cue.CuePath == c.CuePath {
					skippedUnchanged++
					processedCount++
					continue
				}
			}

			if fmtMeta == nil {
				m := tagger.ReadAudioHeaderMeta(c.AudioPath, ext)
				fmtMeta = &m
			}

			var durSec *int
			if ct.EndSec != nil {
				d := int(math.Max(1, math.Round(*ct.EndSec-ct.StartSec)))
				durSec = &d
			} else if fmtMeta.Duration != nil {
				d := int(math.Max(1, math.Round(float64(*fmtMeta.Duration)-ct.StartSec)))
				durSec = &d
			}

			trackTitle := fmt.Sprintf("Track %s", trackTag)
			if ct.Title != nil && *ct.Title != "" {
				trackTitle = *ct.Title
			}
			displayFileName := fmt.Sprintf("%s - %s%s", trackTag, trackTitle, ext)
			relPath := displayFileName
			if relDir != "" && relDir != "." {
				relPath = relDir + "/" + displayFileName
			}

			artist := ct.Artist
			if artist == nil {
				artist = c.AlbumArtist
			}
			albumArtist := c.AlbumArtist
			if albumArtist == nil {
				albumArtist = ct.Artist
			}
			tn := ct.TrackNumber
			tot := len(c.Tracks)
			disc := 1
			mergedMeta := models.TrackMetadata{
				Title:       &trackTitle,
				Artist:      models.CloneStrPtr(artist),
				AlbumArtist: models.CloneStrPtr(albumArtist),
				Album:       models.CloneStrPtr(c.AlbumTitle),
				Year:        models.CloneIntPtr(c.Year),
				Genre:       models.CloneStrPtr(c.Genre),
				TrackNumber: &tn,
				TotalTracks: &tot,
				DiscNumber:  &disc,
				Duration:    durSec,
				Bitrate:     models.CloneIntPtr(fmtMeta.Bitrate),
				SampleRate:  models.CloneIntPtr(fmtMeta.SampleRate),
				Format:      models.CloneStrPtr(fmtMeta.Format),
				Cue: &models.CueTrackInfo{
					CuePath:     c.CuePath,
					AudioPath:   c.AudioPath,
					TrackNumber: ct.TrackNumber,
					StartSec:    ct.StartSec,
					EndSec:      models.CloneFloat64Ptr(ct.EndSec),
				},
			}

			groupKey := buildAlbumGroupKey(relPath, mergedMeta)
			database.UpsertScannedTrack(db.UpsertScannedTrackInput{
				SourcePath:    virtualSourcePath,
				RelativePath:  relPath,
				FileName:      displayFileName,
				Ext:           ext,
				FileSize:      audioStat.Size(),
				MtimeMs:       combinedMtime,
				Status:        "pending_scrape",
				OriginalMeta:  mergedMeta,
				AlbumGroupKey: groupKey,
			})

			addedOrUpdated++
			processedCount++
			if processedCount%5 == 0 || processedCount == totalItems {
				msg := fmt.Sprintf("已扫描 %d/%d 首 (%s)", processedCount, totalItems, displayFileName)
				hub.UpdateTask(taskID, processedCount, totalItems, msg)
				hub.EmitProgress(models.TaskProgressEvent{
					TaskID:   taskID,
					TaskType: "scan",
					Scope:    &scope,
					Phase:    "progress",
					Current:  processedCount,
					Total:    totalItems,
					Message:  msg,
				})
			}
		}
	}

	// 2. Standalone audio files
	for _, fp := range standalone {
		existingSet[fp] = struct{}{}
		stat, err := os.Stat(fp)
		if err != nil {
			continue
		}
		mtime := fileMtimeMs(stat)
		size := stat.Size()

		if existing := database.GetTrackBySourcePath(fp); existing != nil {
			if existing.FileSize == size && math.Abs(existing.MtimeMs-mtime) < 1.0 {
				skippedUnchanged++
				processedCount++
				continue
			}
		}

		ext := strings.ToLower(filepath.Ext(fp))
		relPath, err := filepath.Rel(sourceDir, fp)
		if err != nil {
			relPath = fp
		}
		relPath = strings.ReplaceAll(relPath, "\\", "/")
		fileName := filepath.Base(fp)

		embedded := tagger.ReadAudioHeaderMeta(fp, ext)
		heuristic := pathmeta.ParseMetadataFromPath(fp, sourceDir)
		mergedMeta := heuristic.MergedWith(embedded)
		groupKey := buildAlbumGroupKey(relPath, mergedMeta)

		database.UpsertScannedTrack(db.UpsertScannedTrackInput{
			SourcePath:    fp,
			RelativePath:  relPath,
			FileName:      fileName,
			Ext:           ext,
			FileSize:      size,
			MtimeMs:       mtime,
			Status:        "pending_scrape",
			OriginalMeta:  mergedMeta,
			AlbumGroupKey: groupKey,
		})

		addedOrUpdated++
		processedCount++
		if processedCount%5 == 0 || processedCount == totalItems {
			msg := fmt.Sprintf("已扫描 %d/%d 首 (%s)", processedCount, totalItems, fileName)
			hub.UpdateTask(taskID, processedCount, totalItems, msg)
			hub.EmitProgress(models.TaskProgressEvent{
				TaskID:   taskID,
				TaskType: "scan",
				Scope:    &scope,
				Phase:    "progress",
				Current:  processedCount,
				Total:    totalItems,
				Message:  msg,
			})
		}
	}

	removedMissing := database.DeleteMissingSourcePaths(existingSet)
	cueNote := ""
	if cueTrackCount > 0 {
		cueNote = fmt.Sprintf("（含 CUE 整轨分轨 %d 首）", cueTrackCount)
	}
	summary := fmt.Sprintf(
		"扫描完成：共发现 %d 首%s，新增/更新 %d 首，跳过未变更 %d 首，移除缺失 %d 首",
		totalItems, cueNote, addedOrUpdated, skippedUnchanged, removedMissing,
	)

	database.FinishTaskHistory(taskID, "completed", summary, totalItems, addedOrUpdated+skippedUnchanged, 0)
	hub.EmitProgress(models.TaskProgressEvent{
		TaskID:   taskID,
		TaskType: "scan",
		Scope:    &scope,
		Phase:    "completed",
		Current:  totalItems,
		Total:    totalItems,
		Message:  summary,
	})

	return models.ScanResult{
		TotalFound:       totalItems,
		AddedOrUpdated:   addedOrUpdated,
		SkippedUnchanged: skippedUnchanged,
		RemovedMissing:   removedMissing,
	}, nil
}
