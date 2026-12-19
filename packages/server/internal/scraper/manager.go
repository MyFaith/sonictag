package scraper

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/MyFaith/sonictag/packages/server/internal/ai"
	"github.com/MyFaith/sonictag/packages/server/internal/chinese"
	"github.com/MyFaith/sonictag/packages/server/internal/db"
	"github.com/MyFaith/sonictag/packages/server/internal/events"
	"github.com/MyFaith/sonictag/packages/server/internal/models"
	"github.com/MyFaith/sonictag/packages/server/internal/pathmeta"
)

var (
	cjkHanRe      = regexp.MustCompile(`[\p{Han}]`)
	syncedLrcRe   = regexp.MustCompile(`\[\d{2}:\d{2}`)
	mixedFolderRe = regexp.MustCompile(`(?i)合集|拼盘|杂锦|串烧|车载|抖音|热歌|金曲榜|排行榜|歌单|\b(?:various\s*artists|va|compilation|top\s*\d+)\b`)
	parenAnyRe    = regexp.MustCompile(`[()（）\[\]【】]`)
)

func isCJKSource(id string) bool {
	return id == "netease" || id == "qq" || id == "kugou" || id == "kuwo" || id == "migu"
}

func isIntlSource(id string) bool {
	return id == "musicbrainz" || id == "itunes" || id == "deezer" || id == "discogs"
}

func hasCJKText(parts []string) bool {
	for _, p := range parts {
		if cjkHanRe.MatchString(p) {
			return true
		}
	}
	return false
}

func resolveOrderedSources(settings models.AppSettings, albumPreferred, explicitPreferred string, isChinese *bool) []string {
	enabled := map[string]struct{}{}
	for _, s := range settings.EnabledSources {
		enabled[s] = struct{}{}
	}
	var ordered []string
	for _, id := range settings.SourcePriority {
		if _, ok := enabled[id]; ok {
			ordered = append(ordered, id)
		}
	}

	if isChinese != nil {
		if *isChinese {
			var cjk, rest []string
			for _, id := range ordered {
				if isCJKSource(id) {
					cjk = append(cjk, id)
				} else {
					rest = append(rest, id)
				}
			}
			ordered = append(cjk, rest...)
		} else {
			var intl, rest []string
			for _, id := range ordered {
				if isIntlSource(id) {
					intl = append(intl, id)
				} else {
					rest = append(rest, id)
				}
			}
			ordered = append(intl, rest...)
		}
	}

	if explicitPreferred != "" && IsValidProvider(explicitPreferred) {
		out := []string{explicitPreferred}
		for _, id := range ordered {
			if id != explicitPreferred {
				out = append(out, id)
			}
		}
		return out
	}
	if albumPreferred != "" {
		if _, ok := enabled[albumPreferred]; ok {
			out := []string{albumPreferred}
			for _, id := range ordered {
				if id != albumPreferred {
					out = append(out, id)
				}
			}
			return out
		}
	}
	return ordered
}

func candidateToMetadata(c models.ScrapeCandidate, orig models.TrackMetadata, fields models.ScrapeFieldsConfig) models.TrackMetadata {
	base := orig.Clone()
	if fields.Title && c.Title != "" {
		t := c.Title
		base.Title = &t
	}
	if fields.Artist && c.Artist != "" {
		a := c.Artist
		base.Artist = &a
	}
	if fields.AlbumArtist {
		if c.AlbumArtist != nil && *c.AlbumArtist != "" {
			base.AlbumArtist = models.CloneStrPtr(c.AlbumArtist)
		} else if c.Artist != "" {
			a := c.Artist
			base.AlbumArtist = &a
		}
	}
	if fields.Album && c.Album != nil {
		base.Album = models.CloneStrPtr(c.Album)
	}
	if fields.Year && c.Year != nil {
		base.Year = models.CloneIntPtr(c.Year)
	}
	if fields.TrackNumber {
		if c.TrackNumber != nil {
			base.TrackNumber = models.CloneIntPtr(c.TrackNumber)
		}
		if c.TotalTracks != nil {
			base.TotalTracks = models.CloneIntPtr(c.TotalTracks)
		}
	}
	if fields.DiscNumber && c.DiscNumber != nil {
		base.DiscNumber = models.CloneIntPtr(c.DiscNumber)
	}
	if fields.Genre && c.Genre != nil {
		base.Genre = models.CloneStrPtr(c.Genre)
	}
	if fields.Cover && c.CoverURL != nil {
		base.CoverURL = models.CloneStrPtr(c.CoverURL)
	}
	if fields.Lyrics && c.Lyrics != nil {
		base.Lyrics = models.CloneStrPtr(c.Lyrics)
	}
	if base.Duration == nil {
		base.Duration = models.CloneIntPtr(c.Duration)
	}
	return base
}

func buildScrapedFieldDetails(
	c models.ScrapeCandidate,
	sm models.TrackMetadata,
	fields models.ScrapeFieldsConfig,
	primarySourceName, lyricsSourceName string,
) []models.TaskLogFieldDetail {
	var details []models.TaskLogFieldDetail
	keep := "保留原标签"
	srcOrKeep := func(cond bool) *string {
		if cond {
			s := primarySourceName
			return &s
		}
		return &keep
	}

	if fields.Title && sm.Title != nil {
		details = append(details, models.TaskLogFieldDetail{Field: "title", Label: "歌曲标题", Value: *sm.Title, Source: srcOrKeep(c.Title != "")})
	}
	if fields.Artist && sm.Artist != nil {
		details = append(details, models.TaskLogFieldDetail{Field: "artist", Label: "艺术家", Value: *sm.Artist, Source: srcOrKeep(c.Artist != "")})
	}
	if fields.AlbumArtist && sm.AlbumArtist != nil {
		details = append(details, models.TaskLogFieldDetail{Field: "albumArtist", Label: "专辑艺术家", Value: *sm.AlbumArtist, Source: srcOrKeep(c.AlbumArtist != nil || c.Artist != "")})
	}
	if fields.Album && sm.Album != nil {
		details = append(details, models.TaskLogFieldDetail{Field: "album", Label: "专辑名", Value: *sm.Album, Source: srcOrKeep(c.Album != nil)})
	}
	if fields.Year && sm.Year != nil {
		details = append(details, models.TaskLogFieldDetail{Field: "year", Label: "发行年份", Value: strconv.Itoa(*sm.Year), Source: srcOrKeep(c.Year != nil)})
	}
	if fields.TrackNumber && sm.TrackNumber != nil {
		val := strconv.Itoa(*sm.TrackNumber)
		if sm.TotalTracks != nil {
			val = fmt.Sprintf("%d/%d", *sm.TrackNumber, *sm.TotalTracks)
		}
		details = append(details, models.TaskLogFieldDetail{Field: "trackNumber", Label: "音轨号", Value: val, Source: srcOrKeep(c.TrackNumber != nil)})
	}
	if fields.DiscNumber && sm.DiscNumber != nil {
		details = append(details, models.TaskLogFieldDetail{Field: "discNumber", Label: "碟片号", Value: strconv.Itoa(*sm.DiscNumber), Source: srcOrKeep(c.DiscNumber != nil)})
	}
	if fields.Genre && sm.Genre != nil {
		details = append(details, models.TaskLogFieldDetail{Field: "genre", Label: "流派", Value: *sm.Genre, Source: srcOrKeep(c.Genre != nil)})
	}
	if fields.Cover {
		val := "未获取到封面"
		var src *string
		if sm.CoverURL != nil {
			val = "已获取封面"
		}
		if c.CoverURL != nil {
			s := primarySourceName
			src = &s
		}
		details = append(details, models.TaskLogFieldDetail{Field: "cover", Label: "专辑封面", Value: val, Source: src})
	}
	if fields.Lyrics {
		lrcText := strings.TrimSpace(models.DerefStr(sm.Lyrics))
		lrcLen := len([]rune(lrcText))
		val := "未获取到歌词"
		var src *string
		if lrcLen > 0 {
			kind := "纯文本歌词"
			if syncedLrcRe.MatchString(lrcText) {
				kind = "同步歌词"
			}
			val = fmt.Sprintf("%s (%d 字)", kind, lrcLen)
			s := lyricsSourceName
			if s == "" {
				s = primarySourceName
			}
			src = &s
		}
		details = append(details, models.TaskLogFieldDetail{Field: "lyrics", Label: "歌词", Value: val, Source: src})
	}
	return details
}

func isAlbumMatch(expected, candidate string) bool {
	if strings.TrimSpace(expected) == "" || strings.TrimSpace(candidate) == "" {
		return false
	}
	return TokenSimilarity(expected, candidate) >= 0.65
}

func IsMixedOrCompilationFolder(groupTracks []models.TrackRecord) bool {
	if len(groupTracks) < 2 {
		return false
	}
	dir := pathmeta.PosixDirname(groupTracks[0].RelativePath)
	if dir != "" && dir != "." && mixedFolderRe.MatchString(dir) {
		return true
	}

	var distinctAlbums []string
	for _, t := range groupTracks {
		rawAlb := strings.TrimSpace(models.DerefStr(t.OriginalMeta.Album))
		if rawAlb == "" || pathmeta.IsPlaceholderAlbum(&rawAlb) {
			continue
		}
		matched := false
		for _, ex := range distinctAlbums {
			if isAlbumMatch(ex, rawAlb) {
				matched = true
				break
			}
		}
		if !matched {
			distinctAlbums = append(distinctAlbums, rawAlb)
			if len(distinctAlbums) >= 2 {
				return true
			}
		}
	}

	seen := map[[2]int]int{}
	for _, t := range groupTracks {
		if t.OriginalMeta.TrackNumber != nil && *t.OriginalMeta.TrackNumber > 0 {
			disc := 1
			if t.OriginalMeta.DiscNumber != nil {
				disc = *t.OriginalMeta.DiscNumber
			}
			seen[[2]int{disc, *t.OriginalMeta.TrackNumber}]++
		}
	}
	dups := 0
	for _, c := range seen {
		if c >= 2 {
			dups++
		}
	}
	return dups >= 2
}

func getBatchAlbumGroupKey(t models.TrackRecord) string {
	dir := pathmeta.PosixDirname(t.RelativePath)
	if dir != "" && dir != "." {
		var segs []string
		for _, p := range strings.Split(dir, "/") {
			if p != "" {
				segs = append(segs, p)
			}
		}
		if len(segs) >= 2 && pathmeta.IsDiscSubdir(segs[len(segs)-1]) {
			return "dir::" + strings.ToLower(strings.Join(segs[:len(segs)-1], "/"))
		}
		return "dir::" + strings.ToLower(dir)
	}
	return t.AlbumGroupKey
}

func appendScoredResults(
	allCandidates *[]models.ScrapeCandidate,
	seenIDs map[string]struct{},
	albumPreferred, sourceID string,
	results []models.ScrapeCandidate,
) (*int, *models.ScrapeCandidate) {
	var topScore *int
	var bestCand *models.ScrapeCandidate
	for _, cand := range results {
		if albumPreferred == sourceID && cand.Score >= 65 {
			if cand.Score+6 > 100 {
				cand.Score = 100
			} else {
				cand.Score += 6
			}
			cand.MatchReason += " · 同专辑源优先"
		}
		if topScore == nil || cand.Score > *topScore {
			s := cand.Score
			topScore = &s
			cp := cand.Clone()
			bestCand = &cp
		}
		if _, dup := seenIDs[cand.ID]; !dup {
			seenIDs[cand.ID] = struct{}{}
			*allCandidates = append(*allCandidates, cand)
		}
	}
	return topScore, bestCand
}

type QueryOverride struct {
	Title  *string
	Artist *string
	Album  *string
}

type ScrapeTrackOptions struct {
	PreferredSource          string
	QueryOverride            *QueryOverride
	SearchWithAlbum          bool
	OnlyUpdateIfAlbumMatches string
	CollectAllCandidates     bool
	PartOfBatch              bool
	ParentTaskID             string
	AiDebug                  *models.TaskLogAiDebug
	SkipAlbumAffinity        bool
}

func ScrapeSingleTrack(
	database *db.AppDatabase,
	hub *events.EventHub,
	trackID string,
	opts ScrapeTrackOptions,
) (*models.TrackRecord, error) {
	track := database.GetTrackByID(trackID)
	if track == nil {
		return nil, fmt.Errorf("未找到音轨: %s", trackID)
	}
	if !opts.PartOfBatch && hub.IsTrackBusy(trackID) {
		return nil, fmt.Errorf("该曲目正在刮削或整理中，请勿重复提交")
	}

	settings := database.GetSettings()
	albumPreferred := ""
	if !opts.SkipAlbumAffinity {
		albumPreferred = database.GetAlbumPreferredSource(track.AlbumGroupKey)
	}
	baseSources := resolveOrderedSources(settings, albumPreferred, opts.PreferredSource, nil)
	if len(baseSources) == 0 {
		return nil, fmt.Errorf("请至少在设置中启用一个刮削源")
	}

	var singleTask *models.TaskHistoryItem
	scope := "single"
	if !opts.PartOfBatch {
		t := database.CreateTaskHistory("scrape", "单曲刮削: "+track.FileName)
		singleTask = &t
		startMsg := "正在刮削: " + track.FileName
		hub.StartTask(t.ID, "scrape", scope, []string{track.ID}, 0, 1, startMsg)
		hub.EmitProgress(models.TaskProgressEvent{
			TaskID:   t.ID,
			TaskType: "scrape",
			Scope:    &scope,
			Phase:    "started",
			Current:  0,
			Total:    1,
			Message:  startMsg,
			TrackID:  &track.ID,
			TrackIDs: []string{track.ID},
		})
	}

	logTaskID := opts.ParentTaskID
	if singleTask != nil {
		logTaskID = singleTask.ID
	}

	updated, err := scrapeSingleInner(database, hub, track, settings, albumPreferred, opts, singleTask, logTaskID)
	if singleTask != nil {
		if err != nil {
			msg := err.Error()
			database.AppendTaskLogEntry(singleTask.ID, models.TaskLogEntry{
				TrackID:  &track.ID,
				FileName: track.FileName,
				Status:   "failed",
				Message:  &msg,
			})
			database.FinishTaskHistory(singleTask.ID, "failed", fmt.Sprintf("单曲刮削失败: %s - %s", track.FileName, msg), 1, 0, 1)
			hub.EmitProgress(models.TaskProgressEvent{
				TaskID:   singleTask.ID,
				TaskType: "scrape",
				Scope:    &scope,
				Phase:    "failed",
				Current:  1,
				Total:    1,
				Message:  "刮削失败: " + msg,
				TrackID:  &track.ID,
			})
		}
		hub.FinishTask(singleTask.ID)
	}
	return updated, err
}

func scrapeSingleInner(
	database *db.AppDatabase,
	hub *events.EventHub,
	track *models.TrackRecord,
	settings models.AppSettings,
	albumPreferred string,
	opts ScrapeTrackOptions,
	singleTask *models.TaskHistoryItem,
	logTaskID string,
) (*models.TrackRecord, error) {
	hasOverride := opts.QueryOverride != nil && (strings.TrimSpace(models.DerefStr(opts.QueryOverride.Title)) != "" ||
		strings.TrimSpace(models.DerefStr(opts.QueryOverride.Artist)) != "" ||
		strings.TrimSpace(models.DerefStr(opts.QueryOverride.Album)) != "")

	effMeta := pathmeta.ResolveEffectiveQueryMeta(track.RelativePath, track.FileName, track.OriginalMeta)
	var baseArtist *string
	if hasOverride {
		if t := strings.TrimSpace(models.DerefStr(opts.QueryOverride.Artist)); t != "" {
			baseArtist = &t
		}
	} else {
		baseArtist = effMeta.Artist
	}
	artistAliases := ResolveDynamicArtistAliases(baseArtist)

	query := ScrapeQuery{
		Title:           effMeta.Title,
		Artist:          baseArtist,
		ArtistAliases:   artistAliases,
		Album:           effMeta.Album,
		Duration:        track.OriginalMeta.Duration,
		SearchWithAlbum: opts.SearchWithAlbum,
	}
	if hasOverride {
		if t := strings.TrimSpace(models.DerefStr(opts.QueryOverride.Title)); t != "" {
			query.Title = t
		}
		if t := strings.TrimSpace(models.DerefStr(opts.QueryOverride.Album)); t != "" {
			query.Album = &t
		} else {
			query.Album = nil
		}
	}

	var allCandidates []models.ScrapeCandidate
	seenIDs := map[string]struct{}{}
	var triedSources []models.TaskLogSourceAttempt
	var errs []string
	aiDebug := opts.AiDebug

	// AI 'always' mode for single track
	if !opts.PartOfBatch && settings.Ai.Enabled && settings.Ai.Mode == "always" && settings.Ai.APIKey != "" {
		folderHint := pathmeta.PosixDirname(track.RelativePath)
		if folderHint == "." {
			folderHint = ""
		}
		trackForAI := *track
		if hasOverride {
			tt := query.Title
			trackForAI.OriginalMeta.Title = &tt
			if query.Artist != nil {
				trackForAI.OriginalMeta.Artist = models.CloneStrPtr(query.Artist)
			}
			if query.Album != nil {
				trackForAI.OriginalMeta.Album = models.CloneStrPtr(query.Album)
			}
		}
		outcome := ai.ResolveTracksWithAi(settings.Ai, []models.TrackRecord{trackForAI}, folderHint)
		var parsedQ *models.TaskLogAiParsedQuery
		if outcome.Result != nil && len(outcome.Result.Tracks) > 0 {
			h := outcome.Result.Tracks[0]
			ht := h.Title
			ha := h.Artist
			if ha == nil {
				ha = outcome.Result.Artist
			}
			halb := h.Album
			if halb == nil {
				halb = outcome.Result.Album
			}
			parsedQ = &models.TaskLogAiParsedQuery{Title: &ht, Artist: ha, Album: halb}
			if h.Title != "" {
				query.Title = h.Title
			}
			if h.Artist != nil {
				query.Artist = h.Artist
			}
			if h.Album != nil {
				query.Album = h.Album
			}
		}
		modeCopy := settings.Ai.Mode
		modelCopy := outcome.Debug.Model
		epCopy := outcome.Debug.Endpoint
		durCopy := outcome.Debug.DurationMs
		aiDebug = &models.TaskLogAiDebug{
			Used:        true,
			Mode:        &modeCopy,
			Model:       &modelCopy,
			Endpoint:    &epCopy,
			DurationMs:  &durCopy,
			RawReply:    outcome.Debug.RawReply,
			ParsedQuery: parsedQ,
			Error:       outcome.Debug.Error,
		}
	}

	cjkParts := []string{query.Title, models.DerefStr(query.Artist), models.DerefStr(query.Album)}
	cjkParts = append(cjkParts, query.ArtistAliases...)
	isChinese := hasCJKText(cjkParts)
	sources := resolveOrderedSources(settings, albumPreferred, opts.PreferredSource, &isChinese)
	ctx := ScraperContext{DiscogsToken: settings.DiscogsToken}

	for _, sourceID := range sources {
		inPrimary := isIntlSource(sourceID)
		if isChinese {
			inPrimary = isCJKSource(sourceID)
		}
		if !opts.CollectAllCandidates && opts.PreferredSource == "" && !inPrimary {
			hasPrimary := false
			for _, c := range allCandidates {
				cPrim := isIntlSource(c.SourceID)
				if isChinese {
					cPrim = isCJKSource(c.SourceID)
				}
				if cPrim && c.Score >= 70 && (query.Album == nil || c.Album == nil || isAlbumMatch(*query.Album, *c.Album)) {
					hasPrimary = true
					break
				}
			}
			if hasPrimary {
				break
			}
		}

		sourceName := models.GetSourceDisplayName(sourceID)
		results, err := SearchProvider(sourceID, query, ctx)
		if err != nil {
			errText := err.Error()
			triedSources = append(triedSources, models.TaskLogSourceAttempt{
				SourceID:   sourceID,
				SourceName: sourceName,
				Hits:       0,
				Error:      &errText,
			})
			errs = append(errs, sourceName+": "+errText)
			continue
		}
		topScore, bestCand := appendScoredResults(&allCandidates, seenIDs, albumPreferred, sourceID, results)
		triedSources = append(triedSources, models.TaskLogSourceAttempt{
			SourceID:   sourceID,
			SourceName: sourceName,
			Hits:       len(results),
			TopScore:   topScore,
		})
		albumOK := query.Album == nil || bestCand == nil || bestCand.Album == nil || isAlbumMatch(*query.Album, *bestCand.Album)
		if !opts.CollectAllCandidates && bestCand != nil && bestCand.Score >= 82 && albumOK {
			break
		}
	}

	hasScoreAtLeast := func(min int) bool {
		for _, c := range allCandidates {
			if c.Score >= min {
				return true
			}
		}
		return false
	}

	// Dynamic artist alias fallback
	if len(artistAliases) > 0 && !hasScoreAtLeast(78) {
		aq := query
		al := artistAliases[0]
		aq.Artist = &al
		for i := 0; i < len(sources) && i < 2; i++ {
			if results, err := SearchProvider(sources[i], aq, ctx); err == nil {
				appendScoredResults(&allCandidates, seenIDs, albumPreferred, sources[i], results)
			}
		}
	}

	// Targeted album fallback
	hasAlbMatch := func() bool {
		if query.Album == nil {
			return false
		}
		for _, c := range allCandidates {
			if c.Album != nil && isAlbumMatch(*query.Album, *c.Album) {
				return true
			}
		}
		return false
	}
	if query.Album != nil && !query.SearchWithAlbum && !hasAlbMatch() {
		aq := query
		aq.SearchWithAlbum = true
		for i := 0; i < len(sources) && i < 2; i++ {
			if results, err := SearchProvider(sources[i], aq, ctx); err == nil {
				appendScoredResults(&allCandidates, seenIDs, albumPreferred, sources[i], results)
				if hasAlbMatch() {
					break
				}
			}
		}
	}

	// No-album fallback
	if query.Album != nil && opts.OnlyUpdateIfAlbumMatches == "" && !hasScoreAtLeast(60) {
		nq := query
		nq.Album = nil
		nq.SearchWithAlbum = false
		for i := 0; i < len(sources) && i < 2; i++ {
			if results, err := SearchProvider(sources[i], nq, ctx); err == nil {
				appendScoredResults(&allCandidates, seenIDs, albumPreferred, sources[i], results)
			}
		}
	}

	// AI fallback for single track
	if !opts.PartOfBatch && settings.Ai.Enabled && settings.Ai.Mode == "fallback" && settings.Ai.APIKey != "" && !hasScoreAtLeast(75) {
		folderHint := pathmeta.PosixDirname(track.RelativePath)
		if folderHint == "." {
			folderHint = ""
		}
		trackForAI := *track
		if hasOverride {
			tt := query.Title
			trackForAI.OriginalMeta.Title = &tt
			if query.Artist != nil {
				trackForAI.OriginalMeta.Artist = models.CloneStrPtr(query.Artist)
			}
			if query.Album != nil {
				trackForAI.OriginalMeta.Album = models.CloneStrPtr(query.Album)
			}
		}
		outcome := ai.ResolveTracksWithAi(settings.Ai, []models.TrackRecord{trackForAI}, folderHint)
		var parsedQ *models.TaskLogAiParsedQuery
		var hint *ai.AiTrackHint
		if outcome.Result != nil && len(outcome.Result.Tracks) > 0 {
			hc := outcome.Result.Tracks[0]
			hint = &hc
			ht := hc.Title
			ha := hc.Artist
			if ha == nil {
				ha = outcome.Result.Artist
			}
			halb := hc.Album
			if halb == nil {
				halb = outcome.Result.Album
			}
			parsedQ = &models.TaskLogAiParsedQuery{Title: &ht, Artist: ha, Album: halb}
		}
		modeCopy := settings.Ai.Mode
		modelCopy := outcome.Debug.Model
		epCopy := outcome.Debug.Endpoint
		durCopy := outcome.Debug.DurationMs
		aiDebug = &models.TaskLogAiDebug{
			Used:        true,
			Mode:        &modeCopy,
			Model:       &modelCopy,
			Endpoint:    &epCopy,
			DurationMs:  &durCopy,
			RawReply:    outcome.Debug.RawReply,
			ParsedQuery: parsedQ,
			Error:       outcome.Debug.Error,
		}
		if hint != nil {
			aq := ScrapeQuery{
				Title:           hint.Title,
				Artist:          hint.Artist,
				Album:           hint.Album,
				Duration:        query.Duration,
				SearchWithAlbum: hint.Album != nil || query.Album != nil,
			}
			if aq.Artist == nil {
				aq.Artist = query.Artist
			}
			if aq.Album == nil {
				aq.Album = query.Album
			}
			for i := 0; i < len(sources) && i < 3; i++ {
				if results, err := SearchProvider(sources[i], aq, ctx); err == nil {
					appendScoredResults(&allCandidates, seenIDs, albumPreferred, sources[i], results)
				}
			}
		}
	}

	prioMap := map[string]int{}
	for i, s := range sources {
		prioMap[s] = i
	}
	getPrio := func(id string) int {
		if p, ok := prioMap[id]; ok {
			return p
		}
		return 99
	}
	sort.SliceStable(allCandidates, func(i, j int) bool {
		if allCandidates[i].Score != allCandidates[j].Score {
			return allCandidates[i].Score > allCandidates[j].Score
		}
		return getPrio(allCandidates[i].SourceID) < getPrio(allCandidates[j].SourceID)
	})

	if opts.OnlyUpdateIfAlbumMatches != "" {
		matched := len(allCandidates) > 0 && isAlbumMatch(opts.OnlyUpdateIfAlbumMatches, models.DerefStr(allCandidates[0].Album))
		if !matched {
			cp := *track
			return &cp, nil
		}
	}

	const minAcceptableScore = 55
	bestOK := len(allCandidates) > 0 && allCandidates[0].Score >= minAcceptableScore
	scope := "single"

	if !bestOK {
		errMsg := "未找到匹配的元数据结果"
		if len(allCandidates) > 0 {
			errMsg = fmt.Sprintf("未找到高匹配度结果（最高仅 %d 分：%s，低于 %d 分阈值）", allCandidates[0].Score, allCandidates[0].Title, minAcceptableScore)
		} else if len(errs) > 0 {
			n := len(errs)
			if n > 2 {
				n = 2
			}
			errMsg = fmt.Sprintf("所有刮削源均未匹配 (%s)", strings.Join(errs[:n], "; "))
		}
		kept := allCandidates
		if len(kept) > 15 {
			kept = kept[:15]
		}
		nextStatus := "pending_scrape"
		if track.Status == "organized" {
			nextStatus = "organized"
		}
		updated := database.UpdateTrackScrapeResult(track.ID, nextStatus, track.ScrapedMeta, track.MatchedSource, kept, &errMsg)
		if updated == nil {
			return nil, fmt.Errorf("更新曲目失败")
		}
		if logTaskID != "" {
			database.AppendTaskLogEntry(logTaskID, models.TaskLogEntry{
				TrackID:      &track.ID,
				FileName:     track.FileName,
				Status:       "failed",
				TriedSources: triedSources,
				AiDebug:      aiDebug,
				Message:      &errMsg,
			})
		}
		if singleTask != nil {
			database.FinishTaskHistory(singleTask.ID, "completed", "单曲刮削未匹配: "+track.FileName, 1, 0, 1)
			hub.EmitProgress(models.TaskProgressEvent{
				TaskID:   singleTask.ID,
				TaskType: "scrape",
				Scope:    &scope,
				Phase:    "completed",
				Current:  1,
				Total:    1,
				Message:  "未匹配: " + track.FileName,
				TrackID:  &track.ID,
			})
		}
		return updated, nil
	}

	best := &allCandidates[0]
	if track.AlbumGroupKey != "" && !opts.SkipAlbumAffinity {
		database.SetAlbumPreferredSource(track.AlbumGroupKey, best.SourceID)
	}
	primarySourceName := models.GetSourceDisplayName(best.SourceID)
	lyricsSourceName := ""
	if best.Lyrics != nil && strings.TrimSpace(*best.Lyrics) != "" {
		lyricsSourceName = primarySourceName
	}

	if settings.ScrapeFields.Lyrics && best.Lyrics == nil {
		if resolved := ResolveLyricsWithSource(*best, allCandidates); resolved != nil {
			l := resolved.Lyrics
			best.Lyrics = &l
			lyricsSourceName = resolved.SourceName
		}
	}

	limit := len(allCandidates)
	if limit > 15 {
		limit = 15
	}
	finalCandidates := make([]models.ScrapeCandidate, limit)
	for i := 0; i < limit; i++ {
		if settings.ConvertTraditionalToSimplified {
			finalCandidates[i] = chinese.ConvertCandidateToSimplified(allCandidates[i])
		} else {
			finalCandidates[i] = allCandidates[i]
		}
	}
	finalBest := finalCandidates[0]

	rawMeta := candidateToMetadata(finalBest, track.OriginalMeta, settings.ScrapeFields)
	scrapedMeta := rawMeta
	if settings.ConvertTraditionalToSimplified {
		scrapedMeta = chinese.ConvertMetadataToSimplified(rawMeta)
	}

	srcID := finalBest.SourceID
	updated := database.UpdateTrackScrapeResult(track.ID, "pending_organize", &scrapedMeta, &srcID, finalCandidates, nil)
	if updated == nil {
		return nil, fmt.Errorf("更新曲目刮削结果失败")
	}

	fieldDetails := buildScrapedFieldDetails(finalBest, scrapedMeta, settings.ScrapeFields, primarySourceName, lyricsSourceName)
	if logTaskID != "" {
		msg := finalBest.MatchReason
		if settings.ConvertTraditionalToSimplified {
			msg += " · 已转简体"
		}
		var lrcSrcPtr *string
		if settings.ScrapeFields.Lyrics && scrapedMeta.Lyrics != nil && lyricsSourceName != "" {
			ls := lyricsSourceName
			lrcSrcPtr = &ls
		}
		scoreCopy := finalBest.Score
		database.AppendTaskLogEntry(logTaskID, models.TaskLogEntry{
			TrackID:          &track.ID,
			FileName:         track.FileName,
			Status:           "succeeded",
			SourceID:         &srcID,
			SourceName:       &primarySourceName,
			LyricsSourceName: lrcSrcPtr,
			MatchScore:       &scoreCopy,
			TriedSources:     triedSources,
			AiDebug:          aiDebug,
			Fields:           fieldDetails,
			Message:          &msg,
		})
	}

	if singleTask != nil {
		doneMsg := fmt.Sprintf("单曲刮削完成: %s → %s", track.FileName, primarySourceName)
		database.FinishTaskHistory(singleTask.ID, "completed", doneMsg, 1, 1, 0)
		hub.EmitProgress(models.TaskProgressEvent{
			TaskID:   singleTask.ID,
			TaskType: "scrape",
			Scope:    &scope,
			Phase:    "completed",
			Current:  1,
			Total:    1,
			Message:  doneMsg,
			TrackID:  &track.ID,
		})
	}
	return updated, nil
}

func ApplyTrackCandidate(database *db.AppDatabase, trackID, candidateID string) (*models.TrackRecord, error) {
	track := database.GetTrackByID(trackID)
	if track == nil {
		return nil, fmt.Errorf("未找到音轨: %s", trackID)
	}
	var found *models.ScrapeCandidate
	for _, c := range track.Candidates {
		if c.ID == candidateID {
			cp := c.Clone()
			found = &cp
			break
		}
	}
	if found == nil {
		return nil, fmt.Errorf("未找到候选匹配项: %s", candidateID)
	}

	settings := database.GetSettings()
	if track.AlbumGroupKey != "" {
		database.SetAlbumPreferredSource(track.AlbumGroupKey, found.SourceID)
	}
	if settings.ScrapeFields.Lyrics && found.Lyrics == nil {
		if resolved := ResolveLyricsWithSource(*found, track.Candidates); resolved != nil {
			l := resolved.Lyrics
			found.Lyrics = &l
		}
	}

	effCand := *found
	if settings.ConvertTraditionalToSimplified {
		effCand = chinese.ConvertCandidateToSimplified(effCand)
	}
	rawMeta := candidateToMetadata(effCand, track.OriginalMeta, settings.ScrapeFields)
	scrapedMeta := rawMeta
	if settings.ConvertTraditionalToSimplified {
		scrapedMeta = chinese.ConvertMetadataToSimplified(rawMeta)
	}
	srcID := effCand.SourceID
	updated := database.UpdateTrackScrapeResult(track.ID, "pending_organize", &scrapedMeta, &srcID, track.Candidates, nil)
	if updated == nil {
		return nil, fmt.Errorf("更新曲目失败")
	}
	return updated, nil
}

func UpdateTrackMetadataManual(database *db.AppDatabase, trackID string, patch models.TrackMetadata) (*models.TrackRecord, error) {
	track := database.GetTrackByID(trackID)
	if track == nil {
		return nil, fmt.Errorf("未找到音轨: %s", trackID)
	}
	base := track.OriginalMeta
	if track.ScrapedMeta != nil {
		base = *track.ScrapedMeta
	}
	merged := base.MergedWith(patch)
	updated := database.UpdateTrackScrapeResult(track.ID, "pending_organize", &merged, track.MatchedSource, track.Candidates, nil)
	if updated == nil {
		return nil, fmt.Errorf("更新曲目元数据失败")
	}
	return updated, nil
}

func ScrapeBatchTracks(database *db.AppDatabase, hub *events.EventHub, trackIDs []string) (models.BatchResult, error) {
	var rawTargets []models.TrackRecord
	if len(trackIDs) > 0 {
		for _, id := range trackIDs {
			if t := database.GetTrackByID(id); t != nil {
				rawTargets = append(rawTargets, *t)
			}
		}
	} else {
		rawTargets = database.ListTracks(db.TrackListFilters{Status: "pending_scrape"})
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

	sort.SliceStable(targets, func(i, j int) bool { return targets[i].AlbumGroupKey < targets[j].AlbumGroupKey })
	total := len(targets)
	targetIDs := make([]string, total)
	for i, t := range targets {
		targetIDs[i] = t.ID
	}

	task := database.CreateTaskHistory("scrape", fmt.Sprintf("批量刮削 %d 首音乐", total))
	startMsg := fmt.Sprintf("开始批量刮削 %d 首音乐", total)
	scope := "batch"
	hub.StartTask(task.ID, "scrape", scope, targetIDs, 0, total, startMsg)
	hub.EmitProgress(models.TaskProgressEvent{
		TaskID:   task.ID,
		TaskType: "scrape",
		Scope:    &scope,
		Phase:    "started",
		Current:  0,
		Total:    total,
		Message:  startMsg,
		TrackIDs: targetIDs,
	})
	defer hub.FinishTask(task.ID)

	batchSettings := database.GetSettings()
	succeeded := 0
	failed := 0
	aiPreHints := map[string]*QueryOverride{}
	aiPreDebugs := map[string]*models.TaskLogAiDebug{}
	preAlignedIDs := map[string]struct{}{}

	folderGroups := map[string][]models.TrackRecord{}
	var folderOrder []string
	for _, t := range targets {
		k := getBatchAlbumGroupKey(t)
		if _, exists := folderGroups[k]; !exists {
			folderOrder = append(folderOrder, k)
		}
		folderGroups[k] = append(folderGroups[k], t)
	}

	mixedKeys := map[string]struct{}{}
	for k, g := range folderGroups {
		if IsMixedOrCompilationFolder(g) {
			mixedKeys[k] = struct{}{}
		}
	}

	// AI 'always' mode pre-resolution
	if batchSettings.Ai.Enabled && batchSettings.Ai.Mode == "always" && batchSettings.Ai.APIKey != "" {
		for _, k := range folderOrder {
			group := folderGroups[k]
			dir := pathmeta.PosixDirname(group[0].RelativePath)
			if dir == "." {
				dir = ""
			}
			outcome := ai.ResolveTracksWithAi(batchSettings.Ai, group, dir)
			matchedIdx := map[int]*QueryOverride{}
			if outcome.Result != nil {
				for _, item := range outcome.Result.Tracks {
					tt := item.Title
					art := item.Artist
					if art == nil {
						art = outcome.Result.Artist
					}
					alb := item.Album
					if alb == nil {
						alb = outcome.Result.Album
					}
					matchedIdx[item.Index] = &QueryOverride{Title: &tt, Artist: art, Album: alb}
				}
			}
			for idx, t := range group {
				pq := matchedIdx[idx]
				if pq != nil {
					aiPreHints[t.ID] = pq
				}
				var pqLog *models.TaskLogAiParsedQuery
				if pq != nil {
					pqLog = &models.TaskLogAiParsedQuery{Title: pq.Title, Artist: pq.Artist, Album: pq.Album}
				}
				modeCopy := batchSettings.Ai.Mode
				modelCopy := outcome.Debug.Model
				epCopy := outcome.Debug.Endpoint
				durCopy := outcome.Debug.DurationMs
				aiPreDebugs[t.ID] = &models.TaskLogAiDebug{
					Used:        true,
					Mode:        &modeCopy,
					Model:       &modelCopy,
					Endpoint:    &epCopy,
					DurationMs:  &durCopy,
					RawReply:    outcome.Debug.RawReply,
					ParsedQuery: pqLog,
					Error:       outcome.Debug.Error,
				}
			}
		}
	}

	// Phase 1: Whole-Album-First for placeholder-titled folders
	for _, k := range folderOrder {
		group := folderGroups[k]
		if len(group) < 2 {
			continue
		}
		if _, isMixed := mixedKeys[k]; isMixed {
			continue
		}
		placeholderCount := 0
		for _, t := range group {
			if pathmeta.IsPlaceholderTitle(t.OriginalMeta.Title) {
				placeholderCount++
			}
		}
		if placeholderCount < (len(group)+1)/2 {
			continue
		}
		first := group[0]
		firstHint := aiPreHints[first.ID]
		firstEff := pathmeta.ResolveEffectiveQueryMeta(first.RelativePath, first.FileName, first.OriginalMeta)
		expectedAlbum := ""
		if firstHint != nil && strings.TrimSpace(models.DerefStr(firstHint.Album)) != "" {
			expectedAlbum = strings.TrimSpace(*firstHint.Album)
		} else if firstEff.Album != nil {
			expectedAlbum = *firstEff.Album
		}
		if expectedAlbum == "" {
			continue
		}

		rawArtist := ""
		if firstHint != nil && strings.TrimSpace(models.DerefStr(firstHint.Artist)) != "" {
			rawArtist = strings.TrimSpace(*firstHint.Artist)
		} else if first.OriginalMeta.AlbumArtist != nil && !pathmeta.IsPlaceholderArtist(first.OriginalMeta.AlbumArtist) {
			rawArtist = strings.TrimSpace(*first.OriginalMeta.AlbumArtist)
		} else if firstEff.Artist != nil {
			rawArtist = *firstEff.Artist
		}

		var expectedArtists []string
		if rawArtist != "" {
			expectedArtists = append(expectedArtists, rawArtist)
			ra := rawArtist
			expectedArtists = append(expectedArtists, ResolveDynamicArtistAliases(&ra)...)
		}
		cjkCheck := append([]string{expectedAlbum}, expectedArtists...)
		isChinese := hasCJKText(cjkCheck)
		albumSources := resolveOrderedSources(batchSettings, "", "", &isChinese)

		if aligned := FindBestAlbumTracklistMatch(group, expectedAlbum, expectedArtists, albumSources); aligned != nil {
			minNeeded := int(math.Ceil(float64(len(group)) * 0.65))
			if minNeeded < 2 {
				minNeeded = 2
			}
			if len(aligned.Matches) >= minNeeded {
				applyAlignedGroup(database, task.ID, batchSettings, group, aligned, aiPreDebugs, preAlignedIDs, &succeeded)
			}
		}
	}

	// Phase 2: Per-track scraping
	for i, t := range targets {
		if _, done := preAlignedIDs[t.ID]; done {
			msg := fmt.Sprintf("整专对齐 (%d/%d): %s", i+1, total, t.FileName)
			hub.UpdateTask(task.ID, i+1, total, msg)
			hub.EmitProgress(models.TaskProgressEvent{
				TaskID:   task.ID,
				TaskType: "scrape",
				Scope:    &scope,
				Phase:    "progress",
				Current:  i + 1,
				Total:    total,
				Message:  msg,
				TrackID:  &t.ID,
			})
			continue
		}

		preHint := aiPreHints[t.ID]
		searchWithAlb := preHint != nil && preHint.Album != nil
		updated, err := ScrapeSingleTrack(database, hub, t.ID, ScrapeTrackOptions{
			PartOfBatch:       true,
			ParentTaskID:      task.ID,
			SkipAlbumAffinity: true,
			QueryOverride:     preHint,
			SearchWithAlbum:   searchWithAlb,
			AiDebug:           aiPreDebugs[t.ID],
		})
		if err != nil {
			failed++
			msg := fmt.Sprintf("刮削失败 (%d/%d): %s - %v", i+1, total, t.FileName, err)
			hub.UpdateTask(task.ID, i+1, total, msg)
			hub.EmitProgress(models.TaskProgressEvent{
				TaskID:   task.ID,
				TaskType: "scrape",
				Scope:    &scope,
				Phase:    "progress",
				Current:  i + 1,
				Total:    total,
				Message:  msg,
				TrackID:  &t.ID,
			})
			continue
		}
		matchedName := " (未匹配)"
		if updated.MatchedSource != nil && *updated.MatchedSource != "" {
			succeeded++
			matchedName = " → " + models.GetSourceDisplayName(*updated.MatchedSource)
		} else {
			failed++
		}
		msg := fmt.Sprintf("刮削 (%d/%d): %s%s", i+1, total, t.FileName, matchedName)
		hub.UpdateTask(task.ID, i+1, total, msg)
		hub.EmitProgress(models.TaskProgressEvent{
			TaskID:   task.ID,
			TaskType: "scrape",
			Scope:    &scope,
			Phase:    "progress",
			Current:  i + 1,
			Total:    total,
			Message:  msg,
			TrackID:  &t.ID,
		})
	}

	// Phase 3: AI fallback for unmatched tracks
	if batchSettings.Ai.Enabled && batchSettings.Ai.Mode == "fallback" && batchSettings.Ai.APIKey != "" {
		for _, k := range folderOrder {
			group := folderGroups[k]
			var unmatched []models.TrackRecord
			for _, t := range group {
				refreshed := database.GetTrackByID(t.ID)
				if refreshed == nil {
					cp := t
					refreshed = &cp
				}
				if refreshed.MatchedSource == nil {
					unmatched = append(unmatched, *refreshed)
				}
			}
			if len(unmatched) == 0 {
				continue
			}
			dir := pathmeta.PosixDirname(group[0].RelativePath)
			if dir == "." {
				dir = ""
			}
			outcome := ai.ResolveTracksWithAi(batchSettings.Ai, unmatched, dir)
			if outcome.Result == nil {
				continue
			}
			for _, item := range outcome.Result.Tracks {
				if item.Index < 0 || item.Index >= len(unmatched) {
					continue
				}
				target := unmatched[item.Index]
				tt := item.Title
				art := item.Artist
				if art == nil {
					art = outcome.Result.Artist
				}
				alb := item.Album
				if alb == nil {
					alb = outcome.Result.Album
				}
				pq := &QueryOverride{Title: &tt, Artist: art, Album: alb}
				modeCopy := batchSettings.Ai.Mode
				modelCopy := outcome.Debug.Model
				epCopy := outcome.Debug.Endpoint
				durCopy := outcome.Debug.DurationMs
				retried, err := ScrapeSingleTrack(database, hub, target.ID, ScrapeTrackOptions{
					PartOfBatch:       true,
					ParentTaskID:      task.ID,
					SkipAlbumAffinity: true,
					SearchWithAlbum:   alb != nil,
					QueryOverride:     pq,
					AiDebug: &models.TaskLogAiDebug{
						Used:        true,
						Mode:        &modeCopy,
						Model:       &modelCopy,
						Endpoint:    &epCopy,
						DurationMs:  &durCopy,
						RawReply:    outcome.Debug.RawReply,
						ParsedQuery: &models.TaskLogAiParsedQuery{Title: pq.Title, Artist: pq.Artist, Album: pq.Album},
						Error:       outcome.Debug.Error,
					},
				})
				if err == nil && retried != nil && retried.MatchedSource != nil {
					succeeded++
					if failed > 0 {
						failed--
					}
				}
			}
		}
	}

	// Phase 4: Same-album edition unification
	var refreshedAll []models.TrackRecord
	for _, t := range targets {
		refreshed := database.GetTrackByID(t.ID)
		if refreshed == nil {
			cp := t
			refreshed = &cp
		}
		if refreshed.ScrapedMeta != nil && strings.TrimSpace(models.DerefStr(refreshed.ScrapedMeta.Album)) != "" {
			refreshedAll = append(refreshedAll, *refreshed)
		}
	}

	var clusters [][]models.TrackRecord
	for _, t := range refreshedAll {
		tAlb := strings.TrimSpace(*t.ScrapedMeta.Album)
		tArt := strings.TrimSpace(models.DerefStr(t.ScrapedMeta.AlbumArtist))
		if tArt == "" {
			tArt = strings.TrimSpace(models.DerefStr(t.ScrapedMeta.Artist))
		}
		placed := false
		for ci := range clusters {
			rep := clusters[ci][0]
			repAlb := strings.TrimSpace(*rep.ScrapedMeta.Album)
			repArt := strings.TrimSpace(models.DerefStr(rep.ScrapedMeta.AlbumArtist))
			if repArt == "" {
				repArt = strings.TrimSpace(models.DerefStr(rep.ScrapedMeta.Artist))
			}
			albMatch := NormalizeText(tAlb) == NormalizeText(repAlb) || BilingualSimilarity(tAlb, repAlb) >= 0.85
			artMatch := tArt == "" || repArt == "" || BilingualSimilarity(tArt, repArt) >= 0.6
			if albMatch && artMatch {
				clusters[ci] = append(clusters[ci], t)
				placed = true
				break
			}
		}
		if !placed {
			clusters = append(clusters, []models.TrackRecord{t})
		}
	}

	for _, cluster := range clusters {
		if len(cluster) < 2 {
			continue
		}
		scoreRep := func(t models.TrackRecord) float64 {
			alb := strings.TrimSpace(models.DerefStr(t.ScrapedMeta.Album))
			s := 0.0
			if len(t.Candidates) > 0 && t.Candidates[0].Year != nil {
				s += 40
			}
			if t.ScrapedMeta.Year != nil {
				s += 15
			}
			if t.ScrapedMeta.CoverURL != nil {
				s += 20
			}
			if t.ScrapedMeta.AlbumArtist != nil {
				s += 10
			}
			if !parenAnyRe.MatchString(alb) {
				s += 25
			}
			s -= math.Min(20, float64(len([]rune(alb)))*0.2)
			return s
		}
		canonical := cluster[0]
		bestS := scoreRep(canonical)
		for _, t := range cluster[1:] {
			if sc := scoreRep(t); sc > bestS {
				bestS = sc
				canonical = t
			}
		}
		canMeta := canonical.ScrapedMeta
		canArt := canMeta.AlbumArtist
		if canArt == nil {
			canArt = canMeta.Artist
		}
		for _, t := range cluster {
			sm := t.ScrapedMeta
			next := sm.Clone()
			if canMeta.Album != nil {
				next.Album = models.CloneStrPtr(canMeta.Album)
			}
			if canArt != nil {
				next.AlbumArtist = models.CloneStrPtr(canArt)
			}
			if canMeta.Year != nil {
				next.Year = models.CloneIntPtr(canMeta.Year)
			}
			if canMeta.CoverURL != nil {
				next.CoverURL = models.CloneStrPtr(canMeta.CoverURL)
			}
			if !next.EqualCore(*sm) {
				database.UpdateTrackScrapeResult(t.ID, t.Status, &next, t.MatchedSource, t.Candidates, t.LastError)
			}
		}
	}

	summary := fmt.Sprintf("批量刮削完成：共 %d 首，成功 %d 首，未匹配/失败 %d 首", total, succeeded, failed)
	database.FinishTaskHistory(task.ID, "completed", summary, total, succeeded, failed)
	hub.EmitProgress(models.TaskProgressEvent{
		TaskID:   task.ID,
		TaskType: "scrape",
		Scope:    &scope,
		Phase:    "completed",
		Current:  total,
		Total:    total,
		Message:  summary,
	})
	return models.BatchResult{Total: total, Succeeded: succeeded, Failed: failed}, nil
}

func applyAlignedGroup(
	database *db.AppDatabase,
	taskID string,
	batchSettings models.AppSettings,
	group []models.TrackRecord,
	aligned *AlignedAlbumMatch,
	aiPreDebugs map[string]*models.TaskLogAiDebug,
	preAlignedIDs map[string]struct{},
	succeeded *int,
) {
	sourceName := models.GetSourceDisplayName(aligned.Release.SourceID)
	for _, t := range group {
		cand, ok := aligned.Matches[t.ID]
		if !ok {
			continue
		}
		mergedCands := []models.ScrapeCandidate{cand}
		for _, old := range t.Candidates {
			if old.ID != cand.ID && len(mergedCands) < 15 {
				mergedCands = append(mergedCands, old)
			}
		}
		database.UpdateTrackScrapeResult(t.ID, t.Status, t.ScrapedMeta, t.MatchedSource, mergedCands, nil)
		updated, err := ApplyTrackCandidate(database, t.ID, cand.ID)
		if err != nil || updated == nil {
			continue
		}
		preAlignedIDs[t.ID] = struct{}{}
		*succeeded++
		var fields []models.TaskLogFieldDetail
		if updated.ScrapedMeta != nil {
			fields = buildScrapedFieldDetails(cand, *updated.ScrapedMeta, batchSettings.ScrapeFields, sourceName, "")
		}
		srcID := aligned.Release.SourceID
		scoreCopy := cand.Score
		msg := fmt.Sprintf("整专匹配: %s · %s (%d分)", sourceName, aligned.Release.AlbumTitle, cand.Score)
		database.AppendTaskLogEntry(taskID, models.TaskLogEntry{
			TrackID:    &updated.ID,
			FileName:   updated.FileName,
			Status:     "succeeded",
			SourceID:   &srcID,
			SourceName: &sourceName,
			MatchScore: &scoreCopy,
			AiDebug:    aiPreDebugs[t.ID],
			Fields:     fields,
			Message:    &msg,
		})
	}
}
