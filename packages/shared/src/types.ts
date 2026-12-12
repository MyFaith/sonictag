export type TrackStatus =
  | 'pending_scrape'
  | 'pending_organize'
  | 'organized'
  | 'error';

export type OrganizeMode = 'copy' | 'move' | 'hardlink';

export type MetadataWriteMode = 'sidecar' | 'embedded';

export interface ScrapeFieldsConfig {
  title: boolean;
  artist: boolean;
  albumArtist: boolean;
  album: boolean;
  year: boolean;
  trackNumber: boolean;
  discNumber: boolean;
  genre: boolean;
  /** Album cover art (sidecar cover.jpg or embedded APIC) */
  cover: boolean;
  /** Synced / plain lyrics (sidecar .lrc or embedded USLT) */
  lyrics: boolean;
}

export type ScraperSourceId =
  | 'netease'
  | 'qq'
  | 'kugou'
  | 'kuwo'
  | 'migu'
  | 'musicbrainz'
  | 'itunes'
  | 'deezer'
  | 'discogs';

export interface CueTrackInfo {
  cuePath: string;
  audioPath: string;
  trackNumber: number;
  startSec: number;
  endSec?: number;
}

export interface TrackMetadata {
  title?: string;
  artist?: string;
  albumArtist?: string;
  album?: string;
  year?: number;
  trackNumber?: number;
  totalTracks?: number;
  discNumber?: number;
  totalDiscs?: number;
  genre?: string;
  coverUrl?: string;
  lyrics?: string;
  duration?: number;
  bitrate?: number;
  sampleRate?: number;
  format?: string;
  hasEmbeddedCover?: boolean;
  /** Present when this track is a virtual split entry from a monolithic audio + .cue image */
  cue?: CueTrackInfo;
}

export interface ScrapeCandidate {
  id: string;
  sourceId: ScraperSourceId;
  sourceTrackId: string;
  score: number;
  matchReason: string;
  title: string;
  artist: string;
  albumArtist?: string;
  album?: string;
  year?: number;
  trackNumber?: number;
  totalTracks?: number;
  discNumber?: number;
  genre?: string;
  coverUrl?: string;
  lyrics?: string;
  duration?: number;
}

export interface AiAuditFieldCheck {
  field:
    | 'fileName'
    | 'title'
    | 'artist'
    | 'albumArtist'
    | 'album'
    | 'year'
    | 'trackNumber'
    | 'discNumber'
    | 'genre'
    | 'cover'
    | 'lyrics';
  label: string;
  status: 'ok' | 'warn' | 'error';
  detail: string;
}

export interface AiAuditResult {
  /** 0 - 100 accuracy score */
  accuracy: number;
  /** Short verdict label such as 高度准确 / 存在疑点 / 明显错配 */
  verdict: string;
  /** Overall summary from AI */
  summary: string;
  /** Field-level check details (filename, tags, cover, lyrics) */
  checks: AiAuditFieldCheck[];
  /** Actionable issues found */
  issues: string[];
  /** Cover URL probe status captured during audit */
  coverAccessible?: boolean | null;
  /** Snapshot hash of original + target metadata/paths to detect staleness */
  snapshotHash: string;
  /** Model used for this check */
  model?: string;
  /** ISO timestamp */
  checkedAt: string;
}

export interface TrackRecord {
  id: string;
  sourcePath: string;
  relativePath: string;
  fileName: string;
  ext: string;
  fileSize: number;
  mtimeMs: number;
  status: TrackStatus;
  originalMeta: TrackMetadata;
  scrapedMeta: TrackMetadata | null;
  matchedSource: ScraperSourceId | null;
  albumGroupKey: string;
  targetPath: string | null;
  organizedAt: string | null;
  organizeMode: OrganizeMode | null;
  lastError: string | null;
  candidates: ScrapeCandidate[];
  aiAudit?: AiAuditResult | null;
  createdAt: string;
  updatedAt: string;
}

export interface AuditTrackItem extends TrackRecord {
  targetRelativePath: string;
  currentSnapshotHash: string;
  isAuditStale: boolean;
  /** Tag keys that genuinely differ after considering convertTraditionalToSimplified */
  changedTagFields?: string[];
}

export interface AutomationSettings {
  /** Master switch for automation */
  enabled: boolean;
  /** Step 1: Automatically detect new tracks added to sourceDir */
  autoScan: {
    enabled: boolean;
    /** 'watch': fs.watch realtime; 'poll': periodic interval; 'both': realtime + periodic fallback */
    mode: 'watch' | 'poll' | 'both';
    /** Periodic scan interval in minutes (minimum 1) */
    intervalMinutes: number;
    /** Debounce wait in seconds after file system events before scanning */
    settleDelaySeconds: number;
    /** Trigger a scan once when the server starts */
    runOnStartup: boolean;
  };
  /** Step 2: Automatically scrape metadata for pending tracks */
  autoScrape: {
    enabled: boolean;
    /** 'new_only': only newly scanned tracks; 'all_pending': all pending_scrape tracks */
    scope: 'new_only' | 'all_pending';
    /** Max tracks to scrape per automation run (0 = unlimited) */
    maxPerRun: number;
    /** Skip tracks that previously ended in error state */
    skipFailed: boolean;
  };
  /** Step 3: Automatically organize scraped tracks into targetDir */
  autoOrganize: {
    enabled: boolean;
    /** 'new_only': only tracks scanned/scraped in this run; 'all_pending': all pending_organize tracks */
    scope: 'new_only' | 'all_pending';
    /** Minimum top candidate match score (0-100) required for auto-organize */
    minMatchScore: number;
    /** Only auto-organize tracks that have cover artwork */
    requireCover: boolean;
    /** Only auto-organize tracks that have lyrics */
    requireLyrics: boolean;
    /** Max tracks to organize per automation run (0 = unlimited) */
    maxPerRun: number;
  };
}

export const DEFAULT_AUTOMATION_SETTINGS: AutomationSettings = {
  enabled: false,
  autoScan: {
    enabled: false,
    mode: 'both',
    intervalMinutes: 10,
    settleDelaySeconds: 15,
    runOnStartup: false,
  },
  autoScrape: {
    enabled: false,
    scope: 'new_only',
    maxPerRun: 50,
    skipFailed: true,
  },
  autoOrganize: {
    enabled: false,
    scope: 'new_only',
    minMatchScore: 80,
    requireCover: false,
    requireLyrics: false,
    maxPerRun: 50,
  },
};

export interface AutomationRuntimeStatus {
  enabled: boolean;
  running: boolean;
  watching: boolean;
  watchDir: string | null;
  lastRunAt: string | null;
  lastResult: string | null;
  nextScheduledAt: string | null;
}

export type AiApiType = 'openai' | 'anthropic' | 'openai-responses';
export type AiAssistMode = 'fallback' | 'always';

export interface AiSettings {
  enabled: boolean;
  apiType: AiApiType;
  baseUrl: string;
  apiKey: string;
  model: string;
  mode: AiAssistMode;
}

export const DEFAULT_AI_SETTINGS: AiSettings = {
  enabled: false,
  apiType: 'openai',
  baseUrl: 'https://api.openai.com/v1',
  apiKey: '',
  model: 'gpt-4o-mini',
  mode: 'fallback',
};

export interface AppSettings {
  sourceDir: string;
  targetDir: string;
  organizeMode: OrganizeMode;
  /**
   * How scraped metadata is persisted during organize:
   * - 'sidecar': Do NOT modify audio file bytes; write external .nfo / .lrc / cover.jpg sidecar files (100% PT seeding safe).
   * - 'embedded': Embed tags/cover/lyrics directly inside the target audio file.
   */
  metadataWriteMode: MetadataWriteMode;
  /**
   * Extra safety guard: when organizeMode === 'hardlink', prevent modifying audio file bytes
   * unless explicitly disabled by user.
   */
  hardlinkPtSafe: boolean;
  /** Write .lrc, cover.jpg, and .nfo sidecar files when in sidecar mode */
  hardlinkWriteSidecar: boolean;
  /** Try Copy-on-Write (COPYFILE_FICLONE) on APFS/Btrfs/XFS before full copy */
  copyUseReflink: boolean;
  /** Embed scraped tags & cover into audio file during copy/move (legacy alias for metadataWriteMode === 'embedded') */
  embedTagsOnCopyMove: boolean;
  /** Save synced/plain lyrics as .lrc next to organized audio file */
  writeLyricsSidecar: boolean;
  /** Save album cover as cover.jpg in the album folder */
  writeCoverSidecar: boolean;
  /** Unified relative path template under targetDir (use / for subfolders, last segment is filename without extension) */
  pathTemplate: string;
  /** @deprecated Legacy folder template kept only for automatic migration */
  folderTemplate?: string;
  /** @deprecated Legacy file template kept only for automatic migration */
  fileTemplate?: string;
  /** Which metadata fields to scrape and write during organize */
  scrapeFields: ScrapeFieldsConfig;
  /** Ordered list of scraper sources by priority */
  sourcePriority: ScraperSourceId[];
  /** Enabled scraper sources */
  enabledSources: ScraperSourceId[];
  /** Prefer reusing the same scraper source for tracks belonging to the same album */
  preferSameAlbumSource: boolean;
  /** Automatically convert scraped Traditional Chinese fields & lyrics to Simplified Chinese */
  convertTraditionalToSimplified: boolean;
  /** Optional Discogs personal access token for higher rate limits */
  discogsToken: string;
  /** Optional AI assistant settings for normalizing/translating track queries before scraping */
  ai: AiSettings;
  /** Automation pipeline settings (auto-scan, auto-scrape, auto-organize) */
  automation: AutomationSettings;
}

export interface LibraryStats {
  total: number;
  pendingScrape: number;
  pendingOrganize: number;
  organized: number;
  error: number;
}

export interface TaskProgressEvent {
  taskId: string;
  type: 'scan' | 'scrape' | 'organize' | 'audit';
  scope?: 'single' | 'batch';
  phase: 'started' | 'progress' | 'completed' | 'failed';
  current: number;
  total: number;
  message: string;
  trackId?: string;
  trackIds?: string[];
  timestamp: string;
}

export interface ActiveTaskState {
  taskId: string;
  type: 'scan' | 'scrape' | 'organize' | 'audit';
  scope: 'single' | 'batch';
  trackIds: string[];
  current: number;
  total: number;
  message: string;
  startedAt: string;
}

export interface TaskLogFieldDetail {
  field: string;
  label: string;
  value: string;
  source?: string;
}

export interface TaskLogSourceAttempt {
  sourceId: ScraperSourceId;
  sourceName: string;
  hits: number;
  topScore?: number;
  error?: string;
}

export interface TaskLogAiDebug {
  used: boolean;
  mode?: AiAssistMode;
  model?: string;
  endpoint?: string;
  durationMs?: number;
  rawReply?: string;
  parsedQuery?: {
    title?: string;
    artist?: string;
    album?: string;
  };
  error?: string;
}

export interface TaskLogEntry {
  id: string;
  timestamp: string;
  trackId?: string;
  fileName: string;
  status: 'succeeded' | 'failed' | 'skipped';
  sourceId?: ScraperSourceId;
  sourceName?: string;
  lyricsSourceName?: string;
  matchScore?: number;
  triedSources?: TaskLogSourceAttempt[];
  aiDebug?: TaskLogAiDebug;
  fields?: TaskLogFieldDetail[];
  targetPath?: string;
  organizeMode?: OrganizeMode;
  metadataWriteMode?: MetadataWriteMode;
  writtenFiles?: string[];
  message?: string;
}

export interface TaskHistoryItem {
  id: string;
  type: 'scan' | 'scrape' | 'organize' | 'audit';
  status: 'running' | 'completed' | 'failed';
  summary: string;
  processed: number;
  succeeded: number;
  failed: number;
  startedAt: string;
  finishedAt: string | null;
  details: TaskLogEntry[];
}

export interface DirectoryEntry {
  name: string;
  path: string;
  isDirectory: boolean;
}

export type EnvCheckStatus = 'ok' | 'warn' | 'missing';

export interface EnvCheckItem {
  id: string;
  name: string;
  category: 'runtime' | 'binary' | 'library';
  required: boolean;
  status: EnvCheckStatus;
  version: string | null;
  path?: string | null;
  description: string;
  /** Project features powered by this tool */
  features: string[];
  /** Features that will be disabled / unavailable when not installed */
  unavailableImpact: string[];
  detail?: string;
}

export interface EnvironmentInfo {
  checkedAt: string;
  platform: string;
  arch: string;
  nodeVersion: string;
  capabilities: {
    ffmpeg: boolean;
  };
  checks: EnvCheckItem[];
}

export interface AuthStatus {
  needsPasswordSetup: boolean;
  authenticated: boolean;
  passwordUpdatedAt: string | null;
}
