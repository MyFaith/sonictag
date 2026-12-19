package models

const DefaultPathTemplate = "{albumArtist}/{album} ({year})/{discPrefix}{track2} - {title}"

type SourceDef struct {
	ID   string
	Name string
}

var AllScraperSources = []SourceDef{
	{ID: "netease", Name: "网易云音乐"},
	{ID: "qq", Name: "QQ音乐"},
	{ID: "kugou", Name: "酷狗音乐"},
	{ID: "kuwo", Name: "酷我音乐"},
	{ID: "migu", Name: "咪咕音乐"},
	{ID: "itunes", Name: "Apple Music / iTunes"},
	{ID: "musicbrainz", Name: "MusicBrainz"},
	{ID: "deezer", Name: "Deezer"},
	{ID: "discogs", Name: "Discogs"},
}

func DefaultSourcePriority() []string {
	out := make([]string, len(AllScraperSources))
	for i, s := range AllScraperSources {
		out[i] = s.ID
	}
	return out
}

func DefaultEnabledSources() []string {
	return []string{"netease", "qq", "kugou", "kuwo", "itunes"}
}

func GetSourceDisplayName(sourceID string) string {
	for _, s := range AllScraperSources {
		if s.ID == sourceID {
			return s.Name
		}
	}
	return sourceID
}

// Helper pointer builders.
func StrPtr(s string) *string { return &s }
func IntPtr(i int) *int       { return &i }
func BoolPtr(b bool) *bool    { return &b }
func Float64Ptr(f float64) *float64 {
	return &f
}

func CloneStrPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func CloneIntPtr(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func CloneBoolPtr(p *bool) *bool {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func CloneFloat64Ptr(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func DerefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

type CueTrackInfo struct {
	CuePath     string   `json:"cuePath"`
	AudioPath   string   `json:"audioPath"`
	TrackNumber int      `json:"trackNumber"`
	StartSec    float64  `json:"startSec"`
	EndSec      *float64 `json:"endSec,omitempty"`
}

func (c *CueTrackInfo) Clone() *CueTrackInfo {
	if c == nil {
		return nil
	}
	return &CueTrackInfo{
		CuePath:     c.CuePath,
		AudioPath:   c.AudioPath,
		TrackNumber: c.TrackNumber,
		StartSec:    c.StartSec,
		EndSec:      CloneFloat64Ptr(c.EndSec),
	}
}

type TrackMetadata struct {
	Title            *string       `json:"title,omitempty"`
	Artist           *string       `json:"artist,omitempty"`
	AlbumArtist      *string       `json:"albumArtist,omitempty"`
	Album            *string       `json:"album,omitempty"`
	Year             *int          `json:"year,omitempty"`
	TrackNumber      *int          `json:"trackNumber,omitempty"`
	TotalTracks      *int          `json:"totalTracks,omitempty"`
	DiscNumber       *int          `json:"discNumber,omitempty"`
	TotalDiscs       *int          `json:"totalDiscs,omitempty"`
	Genre            *string       `json:"genre,omitempty"`
	CoverURL         *string       `json:"coverUrl,omitempty"`
	Lyrics           *string       `json:"lyrics,omitempty"`
	Duration         *int          `json:"duration,omitempty"`
	Bitrate          *int          `json:"bitrate,omitempty"`
	SampleRate       *int          `json:"sampleRate,omitempty"`
	Format           *string       `json:"format,omitempty"`
	HasEmbeddedCover *bool         `json:"hasEmbeddedCover,omitempty"`
	Cue              *CueTrackInfo `json:"cue,omitempty"`
}

func (m TrackMetadata) Clone() TrackMetadata {
	return TrackMetadata{
		Title:            CloneStrPtr(m.Title),
		Artist:           CloneStrPtr(m.Artist),
		AlbumArtist:      CloneStrPtr(m.AlbumArtist),
		Album:            CloneStrPtr(m.Album),
		Year:             CloneIntPtr(m.Year),
		TrackNumber:      CloneIntPtr(m.TrackNumber),
		TotalTracks:      CloneIntPtr(m.TotalTracks),
		DiscNumber:       CloneIntPtr(m.DiscNumber),
		TotalDiscs:       CloneIntPtr(m.TotalDiscs),
		Genre:            CloneStrPtr(m.Genre),
		CoverURL:         CloneStrPtr(m.CoverURL),
		Lyrics:           CloneStrPtr(m.Lyrics),
		Duration:         CloneIntPtr(m.Duration),
		Bitrate:          CloneIntPtr(m.Bitrate),
		SampleRate:       CloneIntPtr(m.SampleRate),
		Format:           CloneStrPtr(m.Format),
		HasEmbeddedCover: CloneBoolPtr(m.HasEmbeddedCover),
		Cue:              m.Cue.Clone(),
	}
}

func pickStr(overlay, base *string) *string {
	if overlay != nil {
		return CloneStrPtr(overlay)
	}
	return CloneStrPtr(base)
}

func pickInt(overlay, base *int) *int {
	if overlay != nil {
		return CloneIntPtr(overlay)
	}
	return CloneIntPtr(base)
}

func pickBool(overlay, base *bool) *bool {
	if overlay != nil {
		return CloneBoolPtr(overlay)
	}
	return CloneBoolPtr(base)
}

func (m TrackMetadata) MergedWith(overlay TrackMetadata) TrackMetadata {
	cue := m.Cue.Clone()
	if overlay.Cue != nil {
		cue = overlay.Cue.Clone()
	}
	return TrackMetadata{
		Title:            pickStr(overlay.Title, m.Title),
		Artist:           pickStr(overlay.Artist, m.Artist),
		AlbumArtist:      pickStr(overlay.AlbumArtist, m.AlbumArtist),
		Album:            pickStr(overlay.Album, m.Album),
		Year:             pickInt(overlay.Year, m.Year),
		TrackNumber:      pickInt(overlay.TrackNumber, m.TrackNumber),
		TotalTracks:      pickInt(overlay.TotalTracks, m.TotalTracks),
		DiscNumber:       pickInt(overlay.DiscNumber, m.DiscNumber),
		TotalDiscs:       pickInt(overlay.TotalDiscs, m.TotalDiscs),
		Genre:            pickStr(overlay.Genre, m.Genre),
		CoverURL:         pickStr(overlay.CoverURL, m.CoverURL),
		Lyrics:           pickStr(overlay.Lyrics, m.Lyrics),
		Duration:         pickInt(overlay.Duration, m.Duration),
		Bitrate:          pickInt(overlay.Bitrate, m.Bitrate),
		SampleRate:       pickInt(overlay.SampleRate, m.SampleRate),
		Format:           pickStr(overlay.Format, m.Format),
		HasEmbeddedCover: pickBool(overlay.HasEmbeddedCover, m.HasEmbeddedCover),
		Cue:              cue,
	}
}

func strPtrEq(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func intPtrEq(a, b *int) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func (m TrackMetadata) EqualCore(other TrackMetadata) bool {
	return strPtrEq(m.Title, other.Title) &&
		strPtrEq(m.Artist, other.Artist) &&
		strPtrEq(m.AlbumArtist, other.AlbumArtist) &&
		strPtrEq(m.Album, other.Album) &&
		intPtrEq(m.Year, other.Year) &&
		intPtrEq(m.TrackNumber, other.TrackNumber) &&
		intPtrEq(m.TotalTracks, other.TotalTracks) &&
		intPtrEq(m.DiscNumber, other.DiscNumber) &&
		intPtrEq(m.TotalDiscs, other.TotalDiscs) &&
		strPtrEq(m.Genre, other.Genre) &&
		strPtrEq(m.CoverURL, other.CoverURL) &&
		strPtrEq(m.Lyrics, other.Lyrics)
}

type ScrapeCandidate struct {
	ID            string  `json:"id"`
	SourceID      string  `json:"sourceId"`
	SourceTrackID string  `json:"sourceTrackId"`
	Score         int     `json:"score"`
	MatchReason   string  `json:"matchReason"`
	Title         string  `json:"title"`
	Artist        string  `json:"artist"`
	AlbumArtist   *string `json:"albumArtist,omitempty"`
	Album         *string `json:"album,omitempty"`
	Year          *int    `json:"year,omitempty"`
	TrackNumber   *int    `json:"trackNumber,omitempty"`
	TotalTracks   *int    `json:"totalTracks,omitempty"`
	DiscNumber    *int    `json:"discNumber,omitempty"`
	Genre         *string `json:"genre,omitempty"`
	CoverURL      *string `json:"coverUrl,omitempty"`
	Lyrics        *string `json:"lyrics,omitempty"`
	Duration      *int    `json:"duration,omitempty"`
}

func (c ScrapeCandidate) Clone() ScrapeCandidate {
	return ScrapeCandidate{
		ID:            c.ID,
		SourceID:      c.SourceID,
		SourceTrackID: c.SourceTrackID,
		Score:         c.Score,
		MatchReason:   c.MatchReason,
		Title:         c.Title,
		Artist:        c.Artist,
		AlbumArtist:   CloneStrPtr(c.AlbumArtist),
		Album:         CloneStrPtr(c.Album),
		Year:          CloneIntPtr(c.Year),
		TrackNumber:   CloneIntPtr(c.TrackNumber),
		TotalTracks:   CloneIntPtr(c.TotalTracks),
		DiscNumber:    CloneIntPtr(c.DiscNumber),
		Genre:         CloneStrPtr(c.Genre),
		CoverURL:      CloneStrPtr(c.CoverURL),
		Lyrics:        CloneStrPtr(c.Lyrics),
		Duration:      CloneIntPtr(c.Duration),
	}
}

type AiAuditFieldCheck struct {
	Field  string `json:"field"`
	Label  string `json:"label"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

type AiAuditResult struct {
	Accuracy        int                 `json:"accuracy"`
	Verdict         string              `json:"verdict"`
	Summary         string              `json:"summary"`
	Checks          []AiAuditFieldCheck `json:"checks"`
	Issues          []string            `json:"issues"`
	CoverAccessible *bool               `json:"coverAccessible,omitempty"`
	SnapshotHash    string              `json:"snapshotHash"`
	Model           *string             `json:"model,omitempty"`
	CheckedAt       string              `json:"checkedAt"`
}

type TrackRecord struct {
	ID            string            `json:"id"`
	SourcePath    string            `json:"sourcePath"`
	RelativePath  string            `json:"relativePath"`
	FileName      string            `json:"fileName"`
	Ext           string            `json:"ext"`
	FileSize      int64             `json:"fileSize"`
	MtimeMs       float64           `json:"mtimeMs"`
	Status        string            `json:"status"`
	OriginalMeta  TrackMetadata     `json:"originalMeta"`
	ScrapedMeta   *TrackMetadata    `json:"scrapedMeta"`
	MatchedSource *string           `json:"matchedSource"`
	AlbumGroupKey string            `json:"albumGroupKey"`
	TargetPath    *string           `json:"targetPath"`
	OrganizedAt   *string           `json:"organizedAt"`
	OrganizeMode  *string           `json:"organizeMode"`
	LastError     *string           `json:"lastError"`
	Candidates    []ScrapeCandidate `json:"candidates"`
	AiAudit       *AiAuditResult    `json:"aiAudit"`
	CreatedAt     string            `json:"createdAt"`
	UpdatedAt     string            `json:"updatedAt"`
}

type AuditTrackItem struct {
	TrackRecord
	TargetRelativePath  string   `json:"targetRelativePath"`
	CurrentSnapshotHash string   `json:"currentSnapshotHash"`
	IsAuditStale        bool     `json:"isAuditStale"`
	ChangedTagFields    []string `json:"changedTagFields"`
}

type ScrapeFieldsConfig struct {
	Title       bool `json:"title"`
	Artist      bool `json:"artist"`
	AlbumArtist bool `json:"albumArtist"`
	Album       bool `json:"album"`
	Year        bool `json:"year"`
	TrackNumber bool `json:"trackNumber"`
	DiscNumber  bool `json:"discNumber"`
	Genre       bool `json:"genre"`
	Cover       bool `json:"cover"`
	Lyrics      bool `json:"lyrics"`
}

func DefaultScrapeFieldsConfig() ScrapeFieldsConfig {
	return ScrapeFieldsConfig{
		Title:       true,
		Artist:      true,
		AlbumArtist: true,
		Album:       true,
		Year:        true,
		TrackNumber: true,
		DiscNumber:  true,
		Genre:       true,
		Cover:       true,
		Lyrics:      true,
	}
}

type AutoScanSettings struct {
	Enabled            bool   `json:"enabled"`
	Mode               string `json:"mode"`
	IntervalMinutes    int64  `json:"intervalMinutes"`
	SettleDelaySeconds int64  `json:"settleDelaySeconds"`
	RunOnStartup       bool   `json:"runOnStartup"`
}

func DefaultAutoScanSettings() AutoScanSettings {
	return AutoScanSettings{
		Enabled:            false,
		Mode:               "both",
		IntervalMinutes:    10,
		SettleDelaySeconds: 15,
		RunOnStartup:       false,
	}
}

type AutoScrapeSettings struct {
	Enabled    bool   `json:"enabled"`
	Scope      string `json:"scope"`
	MaxPerRun  int64  `json:"maxPerRun"`
	SkipFailed bool   `json:"skipFailed"`
}

func DefaultAutoScrapeSettings() AutoScrapeSettings {
	return AutoScrapeSettings{
		Enabled:    false,
		Scope:      "new_only",
		MaxPerRun:  50,
		SkipFailed: true,
	}
}

type AutoOrganizeSettings struct {
	Enabled       bool   `json:"enabled"`
	Scope         string `json:"scope"`
	MinMatchScore int64  `json:"minMatchScore"`
	RequireCover  bool   `json:"requireCover"`
	RequireLyrics bool   `json:"requireLyrics"`
	MaxPerRun     int64  `json:"maxPerRun"`
}

func DefaultAutoOrganizeSettings() AutoOrganizeSettings {
	return AutoOrganizeSettings{
		Enabled:       false,
		Scope:         "new_only",
		MinMatchScore: 80,
		RequireCover:  false,
		RequireLyrics: false,
		MaxPerRun:     50,
	}
}

type AutomationSettings struct {
	Enabled      bool                 `json:"enabled"`
	AutoScan     AutoScanSettings     `json:"autoScan"`
	AutoScrape   AutoScrapeSettings   `json:"autoScrape"`
	AutoOrganize AutoOrganizeSettings `json:"autoOrganize"`
}

func DefaultAutomationSettings() AutomationSettings {
	return AutomationSettings{
		Enabled:      false,
		AutoScan:     DefaultAutoScanSettings(),
		AutoScrape:   DefaultAutoScrapeSettings(),
		AutoOrganize: DefaultAutoOrganizeSettings(),
	}
}

type AutomationRuntimeStatus struct {
	Enabled         bool    `json:"enabled"`
	Running         bool    `json:"running"`
	Watching        bool    `json:"watching"`
	WatchDir        *string `json:"watchDir"`
	LastRunAt       *string `json:"lastRunAt"`
	LastResult      *string `json:"lastResult"`
	NextScheduledAt *string `json:"nextScheduledAt"`
}

type AiSettings struct {
	Enabled bool   `json:"enabled"`
	APIType string `json:"apiType"`
	BaseURL string `json:"baseUrl"`
	APIKey  string `json:"apiKey"`
	Model   string `json:"model"`
	Mode    string `json:"mode"`
}

func DefaultAiSettings() AiSettings {
	return AiSettings{
		Enabled: false,
		APIType: "openai",
		BaseURL: "https://api.openai.com/v1",
		APIKey:  "",
		Model:   "gpt-4o-mini",
		Mode:    "fallback",
	}
}

type AppSettings struct {
	SourceDir                       string             `json:"sourceDir"`
	TargetDir                       string             `json:"targetDir"`
	OrganizeMode                    string             `json:"organizeMode"`
	MetadataWriteMode               string             `json:"metadataWriteMode"`
	HardlinkPtSafe                  bool               `json:"hardlinkPtSafe"`
	HardlinkWriteSidecar            bool               `json:"hardlinkWriteSidecar"`
	CopyUseReflink                  bool               `json:"copyUseReflink"`
	EmbedTagsOnCopyMove             bool               `json:"embedTagsOnCopyMove"`
	WriteLyricsSidecar              bool               `json:"writeLyricsSidecar"`
	WriteCoverSidecar               bool               `json:"writeCoverSidecar"`
	PathTemplate                    string             `json:"pathTemplate"`
	FolderTemplate                  *string            `json:"folderTemplate,omitempty"`
	FileTemplate                    *string            `json:"fileTemplate,omitempty"`
	ScrapeFields                    ScrapeFieldsConfig `json:"scrapeFields"`
	SourcePriority                  []string           `json:"sourcePriority"`
	EnabledSources                  []string           `json:"enabledSources"`
	PreferSameAlbumSource           bool               `json:"preferSameAlbumSource"`
	ConvertTraditionalToSimplified  bool               `json:"convertTraditionalToSimplified"`
	DiscogsToken                    string             `json:"discogsToken"`
	Ai                              AiSettings         `json:"ai"`
	Automation                      AutomationSettings `json:"automation"`
}

func DefaultAppSettings() AppSettings {
	return AppSettings{
		SourceDir:                      "",
		TargetDir:                      "",
		OrganizeMode:                   "copy",
		MetadataWriteMode:              "embedded",
		HardlinkPtSafe:                 true,
		HardlinkWriteSidecar:           true,
		CopyUseReflink:                 true,
		EmbedTagsOnCopyMove:            true,
		WriteLyricsSidecar:             true,
		WriteCoverSidecar:              true,
		PathTemplate:                   DefaultPathTemplate,
		ScrapeFields:                   DefaultScrapeFieldsConfig(),
		SourcePriority:                 DefaultSourcePriority(),
		EnabledSources:                 DefaultEnabledSources(),
		PreferSameAlbumSource:          true,
		ConvertTraditionalToSimplified: true,
		DiscogsToken:                   "",
		Ai:                             DefaultAiSettings(),
		Automation:                     DefaultAutomationSettings(),
	}
}

type LibraryStats struct {
	Total           int64 `json:"total"`
	PendingScrape   int64 `json:"pendingScrape"`
	PendingOrganize int64 `json:"pendingOrganize"`
	Organized       int64 `json:"organized"`
	Error           int64 `json:"error"`
}

type TaskProgressEvent struct {
	TaskID    string   `json:"taskId"`
	TaskType  string   `json:"type"`
	Scope     *string  `json:"scope,omitempty"`
	Phase     string   `json:"phase"`
	Current   int      `json:"current"`
	Total     int      `json:"total"`
	Message   string   `json:"message"`
	TrackID   *string  `json:"trackId,omitempty"`
	TrackIDs  []string `json:"trackIds,omitempty"`
	Timestamp string   `json:"timestamp"`
}

type ActiveTaskState struct {
	TaskID    string   `json:"taskId"`
	TaskType  string   `json:"type"`
	Scope     string   `json:"scope"`
	TrackIDs  []string `json:"trackIds"`
	Current   int      `json:"current"`
	Total     int      `json:"total"`
	Message   string   `json:"message"`
	StartedAt string   `json:"startedAt"`
}

type TaskLogFieldDetail struct {
	Field  string  `json:"field"`
	Label  string  `json:"label"`
	Value  string  `json:"value"`
	Source *string `json:"source,omitempty"`
}

type TaskLogSourceAttempt struct {
	SourceID   string  `json:"sourceId"`
	SourceName string  `json:"sourceName"`
	Hits       int     `json:"hits"`
	TopScore   *int    `json:"topScore,omitempty"`
	Error      *string `json:"error,omitempty"`
}

type TaskLogAiParsedQuery struct {
	Title  *string `json:"title,omitempty"`
	Artist *string `json:"artist,omitempty"`
	Album  *string `json:"album,omitempty"`
}

type TaskLogAiDebug struct {
	Used        bool                  `json:"used"`
	Mode        *string               `json:"mode,omitempty"`
	Model       *string               `json:"model,omitempty"`
	Endpoint    *string               `json:"endpoint,omitempty"`
	DurationMs  *int64                `json:"durationMs,omitempty"`
	RawReply    *string               `json:"rawReply,omitempty"`
	ParsedQuery *TaskLogAiParsedQuery `json:"parsedQuery,omitempty"`
	Error       *string               `json:"error,omitempty"`
}

type TaskLogEntry struct {
	ID                string                 `json:"id"`
	Timestamp         string                 `json:"timestamp"`
	TrackID           *string                `json:"trackId,omitempty"`
	FileName          string                 `json:"fileName"`
	Status            string                 `json:"status"`
	SourceID          *string                `json:"sourceId,omitempty"`
	SourceName        *string                `json:"sourceName,omitempty"`
	LyricsSourceName  *string                `json:"lyricsSourceName,omitempty"`
	MatchScore        *int                   `json:"matchScore,omitempty"`
	TriedSources      []TaskLogSourceAttempt `json:"triedSources,omitempty"`
	AiDebug           *TaskLogAiDebug        `json:"aiDebug,omitempty"`
	Fields            []TaskLogFieldDetail   `json:"fields,omitempty"`
	TargetPath        *string                `json:"targetPath,omitempty"`
	OrganizeMode      *string                `json:"organizeMode,omitempty"`
	MetadataWriteMode *string                `json:"metadataWriteMode,omitempty"`
	WrittenFiles      []string               `json:"writtenFiles,omitempty"`
	Message           *string                `json:"message,omitempty"`
}

type TaskHistoryItem struct {
	ID         string         `json:"id"`
	TaskType   string         `json:"type"`
	Status     string         `json:"status"`
	Summary    string         `json:"summary"`
	Processed  int64          `json:"processed"`
	Succeeded  int64          `json:"succeeded"`
	Failed     int64          `json:"failed"`
	StartedAt  string         `json:"startedAt"`
	FinishedAt *string        `json:"finishedAt"`
	Details    []TaskLogEntry `json:"details"`
}

type DirectoryEntry struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	IsDirectory bool   `json:"isDirectory"`
}

type EnvCheckItem struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Category          string   `json:"category"`
	Required          bool     `json:"required"`
	Status            string   `json:"status"`
	Version           *string  `json:"version"`
	Path              *string  `json:"path,omitempty"`
	Description       string   `json:"description"`
	Features          []string `json:"features"`
	UnavailableImpact []string `json:"unavailableImpact"`
	Detail            *string  `json:"detail,omitempty"`
}

type EnvironmentCapabilities struct {
	FFmpeg bool `json:"ffmpeg"`
}

type EnvironmentInfo struct {
	CheckedAt    string                  `json:"checkedAt"`
	Platform     string                  `json:"platform"`
	Arch         string                  `json:"arch"`
	NodeVersion  string                  `json:"nodeVersion"`
	Capabilities EnvironmentCapabilities `json:"capabilities"`
	Checks       []EnvCheckItem          `json:"checks"`
}

type AuthStatus struct {
	NeedsPasswordSetup bool    `json:"needsPasswordSetup"`
	Authenticated      bool    `json:"authenticated"`
	PasswordUpdatedAt  *string `json:"passwordUpdatedAt"`
}

type StoredAuthConfig struct {
	PasswordHash string `json:"passwordHash"`
	PasswordSalt string `json:"passwordSalt"`
	UpdatedAt    string `json:"updatedAt"`
}

type RenderedTargetPath struct {
	FolderSegments []string `json:"folderSegments"`
	FileName       string   `json:"fileName"`
	RelativePath   string   `json:"relativePath"`
}

type ScanResult struct {
	TotalFound       int `json:"totalFound"`
	AddedOrUpdated   int `json:"addedOrUpdated"`
	SkippedUnchanged int `json:"skippedUnchanged"`
	RemovedMissing   int `json:"removedMissing"`
}

type BatchResult struct {
	Total     int `json:"total"`
	Succeeded int `json:"succeeded"`
	Failed    int `json:"failed"`
}
