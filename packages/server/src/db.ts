import fs from 'node:fs';
import path from 'node:path';
import crypto from 'node:crypto';
import { DatabaseSync } from 'node:sqlite';
import {
  DEFAULT_AI_SETTINGS,
  DEFAULT_AUTOMATION_SETTINGS,
  DEFAULT_ENABLED_SOURCES,
  DEFAULT_PATH_TEMPLATE,
  DEFAULT_SOURCE_PRIORITY,
  type AiAuditResult,
  type AiSettings,
  type AppSettings,
  type AutomationSettings,
  type LibraryStats,
  type OrganizeMode,
  type ScrapeCandidate,
  type ScraperSourceId,
  type TaskHistoryItem,
  type TaskLogEntry,
  type TrackMetadata,
  type TrackRecord,
  type TrackStatus,
} from '@sonictag/shared';

const DEFAULT_SETTINGS: AppSettings = {
  sourceDir: '',
  targetDir: '',
  organizeMode: 'copy',
  metadataWriteMode: 'embedded',
  hardlinkPtSafe: true,
  hardlinkWriteSidecar: true,
  copyUseReflink: true,
  embedTagsOnCopyMove: true,
  writeLyricsSidecar: true,
  writeCoverSidecar: true,
  pathTemplate: DEFAULT_PATH_TEMPLATE,
  scrapeFields: {
    title: true,
    artist: true,
    albumArtist: true,
    album: true,
    year: true,
    trackNumber: true,
    discNumber: true,
    genre: true,
    cover: true,
    lyrics: true,
  },
  sourcePriority: [...DEFAULT_SOURCE_PRIORITY],
  enabledSources: [...DEFAULT_ENABLED_SOURCES],
  preferSameAlbumSource: true,
  convertTraditionalToSimplified: true,
  discogsToken: '',
  ai: { ...DEFAULT_AI_SETTINGS },
  automation: {
    ...DEFAULT_AUTOMATION_SETTINGS,
    autoScan: { ...DEFAULT_AUTOMATION_SETTINGS.autoScan },
    autoScrape: { ...DEFAULT_AUTOMATION_SETTINGS.autoScrape },
    autoOrganize: { ...DEFAULT_AUTOMATION_SETTINGS.autoOrganize },
  },
};

function normalizeAiSettings(
  base: AiSettings,
  patch?: Partial<AiSettings>
): AiSettings {
  const apiType =
    patch?.apiType === 'anthropic' ||
    patch?.apiType === 'openai-responses' ||
    patch?.apiType === 'openai'
      ? patch.apiType
      : base.apiType;
  const mode = patch?.mode === 'always' || patch?.mode === 'fallback' ? patch.mode : base.mode;
  return {
    enabled: patch?.enabled ?? base.enabled,
    apiType,
    baseUrl: (patch?.baseUrl ?? base.baseUrl).trim(),
    apiKey: (patch?.apiKey ?? base.apiKey).trim(),
    model: (patch?.model ?? base.model).trim(),
    mode,
  };
}

function normalizeAutomation(
  base: AutomationSettings,
  patch?: Partial<AutomationSettings>
): AutomationSettings {
  const autoScan = {
    ...base.autoScan,
    ...(patch?.autoScan || {}),
  };
  const autoScrape = {
    ...base.autoScrape,
    ...(patch?.autoScrape || {}),
  };
  const autoOrganize = {
    ...base.autoOrganize,
    ...(patch?.autoOrganize || {}),
  };

  const safeNum = (val: unknown, fallback: number): number => {
    const n = Number(val);
    return Number.isFinite(n) ? n : fallback;
  };

  return {
    enabled: Boolean(patch?.enabled ?? base.enabled),
    autoScan: {
      enabled: Boolean(autoScan.enabled),
      mode:
        autoScan.mode === 'watch' || autoScan.mode === 'poll' || autoScan.mode === 'both'
          ? autoScan.mode
          : 'both',
      intervalMinutes: Math.max(1, Math.min(1440, Math.round(safeNum(autoScan.intervalMinutes, 10)))),
      settleDelaySeconds: Math.max(3, Math.min(300, Math.round(safeNum(autoScan.settleDelaySeconds, 15)))),
      runOnStartup: Boolean(autoScan.runOnStartup),
    },
    autoScrape: {
      enabled: Boolean(autoScrape.enabled),
      scope: autoScrape.scope === 'all_pending' ? 'all_pending' : 'new_only',
      maxPerRun: Math.max(0, Math.min(5000, Math.round(safeNum(autoScrape.maxPerRun, 0)))),
      skipFailed: Boolean(autoScrape.skipFailed),
    },
    autoOrganize: {
      enabled: Boolean(autoOrganize.enabled),
      scope: autoOrganize.scope === 'all_pending' ? 'all_pending' : 'new_only',
      minMatchScore: Math.max(0, Math.min(100, Math.round(safeNum(autoOrganize.minMatchScore, 0)))),
      requireCover: Boolean(autoOrganize.requireCover),
      requireLyrics: Boolean(autoOrganize.requireLyrics),
      maxPerRun: Math.max(0, Math.min(5000, Math.round(safeNum(autoOrganize.maxPerRun, 0)))),
    },
  };
}

interface TrackRow {
  id: string;
  source_path: string;
  relative_path: string;
  file_name: string;
  ext: string;
  file_size: number;
  mtime_ms: number;
  status: string;
  original_meta: string;
  scraped_meta: string | null;
  matched_source: string | null;
  album_group_key: string;
  target_path: string | null;
  organized_at: string | null;
  organize_mode: string | null;
  last_error: string | null;
  candidates: string;
  ai_audit: string | null;
  created_at: string;
  updated_at: string;
}

interface TaskRow {
  id: string;
  type: string;
  status: string;
  summary: string;
  processed: number;
  succeeded: number;
  failed: number;
  started_at: string;
  finished_at: string | null;
  details: string | null;
}

export interface StoredAuthConfig {
  passwordHash: string;
  passwordSalt: string;
  updatedAt: string;
}

export class AppDatabase {
  private db: DatabaseSync;

  constructor(dbPath?: string) {
    const resolvedPath =
      dbPath ||
      process.env.SONICTAG_DB_PATH ||
      path.resolve(process.cwd(), 'data', 'sonictag.db');

    if (resolvedPath !== ':memory:') {
      fs.mkdirSync(path.dirname(resolvedPath), { recursive: true });
    }

    this.db = new DatabaseSync(resolvedPath);
    this.initSchema();
  }

  private initSchema(): void {
    this.db.exec(`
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

      -- Ensure unscraped tracks cannot sit in pending_organize
      UPDATE tracks
      SET status = 'pending_scrape'
      WHERE status = 'pending_organize'
        AND scraped_meta IS NULL
        AND matched_source IS NULL;
    `);

    // Migrate existing tracks table to include ai_audit column
    const trackCols = this.db
      .prepare('PRAGMA table_info(tracks)')
      .all() as unknown as Array<{ name: string }>;
    if (!trackCols.some((c) => c.name === 'ai_audit')) {
      this.db.exec(`ALTER TABLE tracks ADD COLUMN ai_audit TEXT`);
    }

    // Migrate existing task_history table to include details column
    const taskCols = this.db
      .prepare('PRAGMA table_info(task_history)')
      .all() as unknown as Array<{ name: string }>;
    if (!taskCols.some((c) => c.name === 'details')) {
      this.db.exec(`ALTER TABLE task_history ADD COLUMN details TEXT NOT NULL DEFAULT '[]'`);
    }

    // Mark any leftover 'running' tasks from a previous crash/restart as failed
    const now = new Date().toISOString();
    this.db
      .prepare(
        `UPDATE task_history
         SET status = 'failed',
             finished_at = COALESCE(finished_at, ?),
             summary = CASE
               WHEN summary LIKE '%服务重启%' THEN summary
               ELSE summary || '（服务重启，任务已中断）'
             END
         WHERE status = 'running'`
      )
      .run(now);
  }

  getSettings(): AppSettings {
    const row = this.db
      .prepare('SELECT value FROM settings WHERE key = ?')
      .get('app_settings') as { value: string } | undefined;

    if (!row) {
      return { ...DEFAULT_SETTINGS };
    }

    try {
      const parsed = JSON.parse(row.value) as Partial<AppSettings>;
      const migratedPathTemplate =
        parsed.pathTemplate?.trim() ||
        [parsed.folderTemplate?.trim(), parsed.fileTemplate?.trim()]
          .filter(Boolean)
          .join('/') ||
        DEFAULT_PATH_TEMPLATE;
      return {
        ...DEFAULT_SETTINGS,
        ...parsed,
        pathTemplate: migratedPathTemplate,
        scrapeFields: {
          ...DEFAULT_SETTINGS.scrapeFields,
          ...(parsed.scrapeFields || {}),
        },
        sourcePriority:
          Array.isArray(parsed.sourcePriority) && parsed.sourcePriority.length > 0
            ? parsed.sourcePriority
            : [...DEFAULT_SOURCE_PRIORITY],
        enabledSources:
          Array.isArray(parsed.enabledSources) && parsed.enabledSources.length > 0
            ? parsed.enabledSources
            : [...DEFAULT_ENABLED_SOURCES],
        ai: normalizeAiSettings(DEFAULT_AI_SETTINGS, parsed.ai),
        automation: normalizeAutomation(DEFAULT_SETTINGS.automation, parsed.automation),
      };
    } catch {
      return { ...DEFAULT_SETTINGS };
    }
  }

  saveSettings(partial: Partial<AppSettings>): AppSettings {
    const current = this.getSettings();
    const merged: AppSettings = {
      ...current,
      ...partial,
      ai: normalizeAiSettings(current.ai, partial.ai),
      automation: normalizeAutomation(current.automation, partial.automation),
    };
    if (!merged.pathTemplate?.trim()) {
      merged.pathTemplate =
        [partial.folderTemplate?.trim(), partial.fileTemplate?.trim()]
          .filter(Boolean)
          .join('/') || DEFAULT_PATH_TEMPLATE;
    }
    // Hardlink mode always uses sidecar metadata to protect PT seeding & original inode
    if (merged.organizeMode === 'hardlink') {
      merged.metadataWriteMode = 'sidecar';
      merged.hardlinkPtSafe = true;
    }
    this.db
      .prepare(
        `INSERT INTO settings (key, value) VALUES (?, ?)
         ON CONFLICT(key) DO UPDATE SET value = excluded.value`
      )
      .run('app_settings', JSON.stringify(merged));
    return merged;
  }

  private mapRow(row: TrackRow): TrackRecord {
    return {
      id: row.id,
      sourcePath: row.source_path,
      relativePath: row.relative_path,
      fileName: row.file_name,
      ext: row.ext,
      fileSize: row.file_size,
      mtimeMs: row.mtime_ms,
      status: row.status as TrackStatus,
      originalMeta: JSON.parse(row.original_meta) as TrackMetadata,
      scrapedMeta: row.scraped_meta ? (JSON.parse(row.scraped_meta) as TrackMetadata) : null,
      matchedSource: (row.matched_source as ScraperSourceId | null) || null,
      albumGroupKey: row.album_group_key,
      targetPath: row.target_path,
      organizedAt: row.organized_at,
      organizeMode: (row.organize_mode as OrganizeMode | null) || null,
      lastError: row.last_error,
      candidates: JSON.parse(row.candidates || '[]') as ScrapeCandidate[],
      aiAudit: row.ai_audit ? (JSON.parse(row.ai_audit) as AiAuditResult) : null,
      createdAt: row.created_at,
      updatedAt: row.updated_at,
    };
  }

  listTracks(filters?: {
    status?: TrackStatus | 'all';
    search?: string;
    source?: ScraperSourceId | 'all';
  }): TrackRecord[] {
    const clauses: string[] = [];
    const params: (string | number)[] = [];

    if (filters?.status && filters.status !== 'all') {
      clauses.push('status = ?');
      params.push(filters.status);
    }

    if (filters?.source && filters.source !== 'all') {
      clauses.push('matched_source = ?');
      params.push(filters.source);
    }

    if (filters?.search && filters.search.trim()) {
      const q = `%${filters.search.trim().toLowerCase()}%`;
      clauses.push(
        '(LOWER(file_name) LIKE ? OR LOWER(relative_path) LIKE ? OR LOWER(original_meta) LIKE ? OR LOWER(COALESCE(scraped_meta, \'\')) LIKE ?)'
      );
      params.push(q, q, q, q);
    }

    const where = clauses.length > 0 ? `WHERE ${clauses.join(' AND ')}` : '';
    const rows = this.db
      .prepare(
        `SELECT * FROM tracks ${where}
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
           file_name ASC`
      )
      .all(...params) as unknown as TrackRow[];

    return rows.map((r) => this.mapRow(r));
  }

  getTrackById(id: string): TrackRecord | null {
    const row = this.db
      .prepare('SELECT * FROM tracks WHERE id = ?')
      .get(id) as unknown as TrackRow | undefined;
    return row ? this.mapRow(row) : null;
  }

  getTrackBySourcePath(sourcePath: string): TrackRecord | null {
    const row = this.db
      .prepare('SELECT * FROM tracks WHERE source_path = ?')
      .get(sourcePath) as unknown as TrackRow | undefined;
    return row ? this.mapRow(row) : null;
  }

  upsertScannedTrack(input: {
    sourcePath: string;
    relativePath: string;
    fileName: string;
    ext: string;
    fileSize: number;
    mtimeMs: number;
    status: TrackStatus;
    originalMeta: TrackMetadata;
    albumGroupKey: string;
  }): TrackRecord {
    const now = new Date().toISOString();
    const existing = this.getTrackBySourcePath(input.sourcePath);
    if (existing) {
      this.db
        .prepare(
          `UPDATE tracks SET
            relative_path = ?,
            file_name = ?,
            ext = ?,
            file_size = ?,
            mtime_ms = ?,
            original_meta = ?,
            album_group_key = ?,
            status = CASE WHEN status = 'organized' THEN status ELSE ? END,
            updated_at = ?
           WHERE id = ?`
        )
        .run(
          input.relativePath,
          input.fileName,
          input.ext,
          input.fileSize,
          input.mtimeMs,
          JSON.stringify(input.originalMeta),
          input.albumGroupKey,
          input.status,
          now,
          existing.id
        );
      return this.getTrackById(existing.id)!;
    }

    const id = crypto.randomUUID();
    this.db
      .prepare(
        `INSERT INTO tracks (
          id, source_path, relative_path, file_name, ext, file_size, mtime_ms,
          status, original_meta, scraped_meta, matched_source, album_group_key,
          target_path, organized_at, organize_mode, last_error, candidates,
          created_at, updated_at
        ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, NULL, ?, NULL, NULL, NULL, NULL, '[]', ?, ?)`
      )
      .run(
        id,
        input.sourcePath,
        input.relativePath,
        input.fileName,
        input.ext,
        input.fileSize,
        input.mtimeMs,
        input.status,
        JSON.stringify(input.originalMeta),
        input.albumGroupKey,
        now,
        now
      );

    return this.getTrackById(id)!;
  }

  updateTrackScrapeResult(
    id: string,
    payload: {
      status: TrackStatus;
      scrapedMeta: TrackMetadata | null;
      matchedSource: ScraperSourceId | null;
      candidates: ScrapeCandidate[];
      lastError?: string | null;
    }
  ): TrackRecord | null {
    const now = new Date().toISOString();
    this.db
      .prepare(
        `UPDATE tracks SET
          status = ?,
          scraped_meta = ?,
          matched_source = ?,
          candidates = ?,
          last_error = ?,
          updated_at = ?
         WHERE id = ?`
      )
      .run(
        payload.status,
        payload.scrapedMeta ? JSON.stringify(payload.scrapedMeta) : null,
        payload.matchedSource,
        JSON.stringify(payload.candidates),
        payload.lastError ?? null,
        now,
        id
      );
    return this.getTrackById(id);
  }

  updateTrackOrganizeResult(
    id: string,
    payload: {
      status: TrackStatus;
      targetPath: string | null;
      organizeMode: OrganizeMode | null;
      organizedAt: string | null;
      lastError?: string | null;
    }
  ): TrackRecord | null {
    const now = new Date().toISOString();
    this.db
      .prepare(
        `UPDATE tracks SET
          status = ?,
          target_path = ?,
          organize_mode = ?,
          organized_at = ?,
          last_error = ?,
          updated_at = ?
         WHERE id = ?`
      )
      .run(
        payload.status,
        payload.targetPath,
        payload.organizeMode,
        payload.organizedAt,
        payload.lastError ?? null,
        now,
        id
      );
    return this.getTrackById(id);
  }

  updateTrackAiAudit(id: string, audit: AiAuditResult | null): TrackRecord | null {
    const now = new Date().toISOString();
    this.db
      .prepare('UPDATE tracks SET ai_audit = ?, updated_at = ? WHERE id = ?')
      .run(audit ? JSON.stringify(audit) : null, now, id);
    return this.getTrackById(id);
  }

  deleteMissingSourcePaths(existingPaths: Set<string>): number {
    const rows = this.db
      .prepare("SELECT id, source_path, status, organize_mode FROM tracks")
      .all() as unknown as Array<{
      id: string;
      source_path: string;
      status: string;
      organize_mode: string | null;
    }>;

    let removed = 0;
    const delStmt = this.db.prepare('DELETE FROM tracks WHERE id = ?');
    for (const row of rows) {
      // Keep records that were moved during organize
      if (row.status === 'organized' && row.organize_mode === 'move') {
        continue;
      }
      if (!existingPaths.has(row.source_path)) {
        delStmt.run(row.id);
        removed++;
      }
    }
    return removed;
  }

  getLibraryStats(): LibraryStats {
    const rows = this.db
      .prepare('SELECT status, COUNT(*) as cnt FROM tracks GROUP BY status')
      .all() as unknown as Array<{ status: string; cnt: number }>;

    const stats: LibraryStats = {
      total: 0,
      pendingScrape: 0,
      pendingOrganize: 0,
      organized: 0,
      error: 0,
    };

    for (const row of rows) {
      stats.total += row.cnt;
      if (row.status === 'pending_scrape') stats.pendingScrape = row.cnt;
      else if (row.status === 'pending_organize') stats.pendingOrganize = row.cnt;
      else if (row.status === 'organized') stats.organized = row.cnt;
      else if (row.status === 'error') stats.error = row.cnt;
    }

    return stats;
  }

  getAlbumPreferredSource(albumGroupKey: string): ScraperSourceId | null {
    const row = this.db
      .prepare('SELECT preferred_source FROM album_sources WHERE album_group_key = ?')
      .get(albumGroupKey) as { preferred_source: string } | undefined;
    return (row?.preferred_source as ScraperSourceId) || null;
  }

  getMaxDiscForAlbumGroup(albumGroupKey: string): number {
    const rows = this.db
      .prepare('SELECT original_meta, scraped_meta FROM tracks WHERE album_group_key = ?')
      .all(albumGroupKey) as Array<{ original_meta: string; scraped_meta: string | null }>;
    let maxDisc = 1;
    for (const r of rows) {
      try {
        const orig = JSON.parse(r.original_meta) as { discNumber?: number };
        const scr = r.scraped_meta ? (JSON.parse(r.scraped_meta) as { discNumber?: number }) : null;
        const d = scr?.discNumber || orig?.discNumber || 1;
        if (d > maxDisc) maxDisc = d;
      } catch {
        // ignore malformed row
      }
    }
    return maxDisc;
  }

  getMajorityCoverUrlForAlbumGroup(albumGroupKey: string): string | undefined {
    const rows = this.db
      .prepare('SELECT original_meta, scraped_meta FROM tracks WHERE album_group_key = ?')
      .all(albumGroupKey) as Array<{ original_meta: string; scraped_meta: string | null }>;
    const counts = new Map<string, number>();
    for (const r of rows) {
      try {
        const orig = JSON.parse(r.original_meta) as { coverUrl?: string };
        const scr = r.scraped_meta ? (JSON.parse(r.scraped_meta) as { coverUrl?: string }) : null;
        const url = (scr?.coverUrl || orig?.coverUrl || '').trim();
        if (!url) continue;
        counts.set(url, (counts.get(url) || 0) + 1);
      } catch {
        // ignore malformed row
      }
    }
    if (counts.size === 0) return undefined;
    return Array.from(counts.entries()).sort((a, b) => {
      if (b[1] !== a[1]) return b[1] - a[1];
      const aArchive = a[0].includes('coverartarchive.org') ? 1 : 0;
      const bArchive = b[0].includes('coverartarchive.org') ? 1 : 0;
      return aArchive - bArchive;
    })[0]?.[0];
  }

  setAlbumPreferredSource(albumGroupKey: string, sourceId: ScraperSourceId): void {
    const now = new Date().toISOString();
    this.db
      .prepare(
        `INSERT INTO album_sources (album_group_key, preferred_source, updated_at)
         VALUES (?, ?, ?)
         ON CONFLICT(album_group_key) DO UPDATE SET
           preferred_source = excluded.preferred_source,
           updated_at = excluded.updated_at`
      )
      .run(albumGroupKey, sourceId, now);
  }

  createTaskHistory(type: TaskHistoryItem['type'], summary: string): TaskHistoryItem {
    const id = crypto.randomUUID();
    const now = new Date().toISOString();
    this.db
      .prepare(
        `INSERT INTO task_history (id, type, status, summary, processed, succeeded, failed, started_at, finished_at, details)
         VALUES (?, ?, 'running', ?, 0, 0, 0, ?, NULL, '[]')`
      )
      .run(id, type, summary, now);
    return {
      id,
      type,
      status: 'running',
      summary,
      processed: 0,
      succeeded: 0,
      failed: 0,
      startedAt: now,
      finishedAt: null,
      details: [],
    };
  }

  appendTaskLogEntry(taskId: string, entry: Omit<TaskLogEntry, 'id' | 'timestamp'> & { id?: string; timestamp?: string }): void {
    const row = this.db
      .prepare('SELECT details FROM task_history WHERE id = ?')
      .get(taskId) as { details: string | null } | undefined;
    if (!row) return;

    let current: TaskLogEntry[] = [];
    try {
      current = row.details ? (JSON.parse(row.details) as TaskLogEntry[]) : [];
    } catch {
      current = [];
    }

    current.push({
      ...entry,
      id: entry.id || crypto.randomUUID(),
      timestamp: entry.timestamp || new Date().toISOString(),
    });

    // Keep up to 500 detailed entries per task to bound DB row size
    if (current.length > 500) {
      current = current.slice(-500);
    }

    this.db
      .prepare('UPDATE task_history SET details = ? WHERE id = ?')
      .run(JSON.stringify(current), taskId);
  }

  finishTaskHistory(
    id: string,
    payload: {
      status: 'completed' | 'failed';
      summary: string;
      processed: number;
      succeeded: number;
      failed: number;
    }
  ): void {
    const now = new Date().toISOString();
    this.db
      .prepare(
        `UPDATE task_history SET
          status = ?,
          summary = ?,
          processed = ?,
          succeeded = ?,
          failed = ?,
          finished_at = ?
         WHERE id = ?`
      )
      .run(
        payload.status,
        payload.summary,
        payload.processed,
        payload.succeeded,
        payload.failed,
        now,
        id
      );
  }

  listTaskHistory(limit = 30): TaskHistoryItem[] {
    const rows = this.db
      .prepare('SELECT * FROM task_history ORDER BY started_at DESC LIMIT ?')
      .all(limit) as unknown as TaskRow[];

    return rows.map((r) => {
      let details: TaskLogEntry[] = [];
      try {
        details = r.details ? (JSON.parse(r.details) as TaskLogEntry[]) : [];
      } catch {
        details = [];
      }
      return {
        id: r.id,
        type: r.type as TaskHistoryItem['type'],
        status: r.status as TaskHistoryItem['status'],
        summary: r.summary,
        processed: r.processed,
        succeeded: r.succeeded,
        failed: r.failed,
        startedAt: r.started_at,
        finishedAt: r.finished_at,
        details,
      };
    });
  }

  clearTaskHistory(): number {
    const res = this.db
      .prepare("DELETE FROM task_history WHERE status != 'running'")
      .run();
    return Number(res.changes || 0);
  }

  // ---- Auth Config & Sessions ----

  getAuthConfig(): StoredAuthConfig | null {
    const row = this.db
      .prepare('SELECT value FROM settings WHERE key = ?')
      .get('auth_config') as { value: string } | undefined;
    if (!row) return null;
    try {
      const parsed = JSON.parse(row.value) as Partial<StoredAuthConfig>;
      if (parsed.passwordHash && parsed.passwordSalt) {
        return {
          passwordHash: parsed.passwordHash,
          passwordSalt: parsed.passwordSalt,
          updatedAt: parsed.updatedAt || new Date().toISOString(),
        };
      }
      return null;
    } catch {
      return null;
    }
  }

  saveAuthConfig(config: StoredAuthConfig): void {
    this.db
      .prepare(
        `INSERT INTO settings (key, value) VALUES (?, ?)
         ON CONFLICT(key) DO UPDATE SET value = excluded.value`
      )
      .run('auth_config', JSON.stringify(config));
  }

  createAuthSession(tokenHash: string, expiresAt: string): void {
    const now = new Date().toISOString();
    // Prune expired sessions opportunistically
    this.db.prepare('DELETE FROM auth_sessions WHERE expires_at <= ?').run(now);
    this.db
      .prepare(
        'INSERT INTO auth_sessions (token_hash, created_at, expires_at) VALUES (?, ?, ?)'
      )
      .run(tokenHash, now, expiresAt);
  }

  hasValidAuthSession(tokenHash: string): boolean {
    const now = new Date().toISOString();
    const row = this.db
      .prepare('SELECT 1 FROM auth_sessions WHERE token_hash = ? AND expires_at > ?')
      .get(tokenHash, now);
    return Boolean(row);
  }

  deleteAuthSession(tokenHash: string): void {
    this.db.prepare('DELETE FROM auth_sessions WHERE token_hash = ?').run(tokenHash);
  }

  clearAllAuthSessions(): void {
    this.db.prepare('DELETE FROM auth_sessions').run();
  }

  close(): void {
    this.db.close();
  }
}
