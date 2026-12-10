import fs from 'node:fs';
import path from 'node:path';
import type { AutomationRuntimeStatus, TrackRecord } from '@sonictag/shared';
import type { AppDatabase } from '../db.js';
import { activeTasks } from './activeTasks.js';
import { AUDIO_EXTENSIONS, runIncrementalScan } from './scanner.js';
import { scrapeBatchTracks } from './scraper/manager.js';
import { organizeBatchTracks } from './organizer.js';

function isMediaOrCueFilename(filename: string | null): boolean {
  if (!filename) return true; // Some platforms emit null filename on directory changes
  const ext = path.extname(filename).toLowerCase();
  if (!ext) return true; // Could be a newly created subdirectory
  return ext === '.cue' || AUDIO_EXTENSIONS.has(ext);
}

function getTrackScore(track: TrackRecord): number {
  if (track.candidates && track.candidates.length > 0) {
    return track.candidates[0].score;
  }
  // Manually edited or matched track without candidates list is treated as 100
  return track.scrapedMeta ? 100 : 0;
}

function trackHasCover(track: TrackRecord): boolean {
  return Boolean(
    track.scrapedMeta?.coverUrl ||
      track.originalMeta.coverUrl ||
      track.originalMeta.hasEmbeddedCover
  );
}

function trackHasLyrics(track: TrackRecord): boolean {
  return Boolean(track.scrapedMeta?.lyrics?.trim() || track.originalMeta.lyrics?.trim());
}

export class AutomationManager {
  private db: AppDatabase;
  private watcher: fs.FSWatcher | null = null;
  private watchDir: string | null = null;
  private pollTimer: ReturnType<typeof setInterval> | null = null;
  private debounceTimer: ReturnType<typeof setTimeout> | null = null;
  private startupTimer: ReturnType<typeof setTimeout> | null = null;

  private running = false;
  private lastRunAt: string | null = null;
  private lastResult: string | null = null;
  private nextScheduledAt: string | null = null;
  private started = false;

  constructor(db: AppDatabase) {
    this.db = db;
  }

  start(): void {
    this.started = true;
    this.reload();

    const settings = this.db.getSettings();
    if (
      settings.automation.enabled &&
      settings.automation.autoScan.enabled &&
      settings.automation.autoScan.runOnStartup &&
      settings.sourceDir
    ) {
      this.startupTimer = setTimeout(() => {
        this.startupTimer = null;
        void this.triggerPipeline('启动自动检测');
      }, 2000);
    }
  }

  stop(): void {
    this.started = false;
    this.clearTimersAndWatcher();
  }

  private clearTimersAndWatcher(): void {
    if (this.watcher) {
      try {
        this.watcher.close();
      } catch {
        // ignore close errors
      }
      this.watcher = null;
    }
    this.watchDir = null;

    if (this.pollTimer) {
      clearInterval(this.pollTimer);
      this.pollTimer = null;
    }
    if (this.debounceTimer) {
      clearTimeout(this.debounceTimer);
      this.debounceTimer = null;
    }
    if (this.startupTimer) {
      clearTimeout(this.startupTimer);
      this.startupTimer = null;
    }
    this.nextScheduledAt = null;
  }

  reload(): void {
    this.clearTimersAndWatcher();
    if (!this.started) return;

    const settings = this.db.getSettings();
    const auto = settings.automation;
    if (!auto.enabled) {
      return;
    }

    const canWatchOrPoll = auto.autoScan.enabled && Boolean(settings.sourceDir);
    if (!canWatchOrPoll) {
      return;
    }

    const { mode, intervalMinutes, settleDelaySeconds } = auto.autoScan;

    // 1. Setup filesystem watcher when mode is 'watch' or 'both'
    if ((mode === 'watch' || mode === 'both') && fs.existsSync(settings.sourceDir)) {
      try {
        this.watcher = fs.watch(
          settings.sourceDir,
          { recursive: true },
          (_eventType, filename) => {
            if (!isMediaOrCueFilename(typeof filename === 'string' ? filename : null)) {
              return;
            }
            this.scheduleDebouncedRun(settleDelaySeconds, '检测到源目录文件变更');
          }
        );
        this.watcher.on('error', () => {
          // Swallow watcher errors to avoid crashing server; poll fallback keeps running if enabled
          if (this.watcher) {
            try {
              this.watcher.close();
            } catch {
              // ignore
            }
            this.watcher = null;
            this.watchDir = null;
          }
        });
        this.watchDir = settings.sourceDir;
      } catch {
        this.watcher = null;
        this.watchDir = null;
      }
    }

    // 2. Setup periodic poll timer when mode is 'poll' or 'both'
    if (mode === 'poll' || mode === 'both') {
      const intervalMs = Math.max(1, intervalMinutes) * 60 * 1000;
      this.nextScheduledAt = new Date(Date.now() + intervalMs).toISOString();
      this.pollTimer = setInterval(() => {
        this.nextScheduledAt = new Date(Date.now() + intervalMs).toISOString();
        void this.triggerPipeline('定时轮询检测');
      }, intervalMs);
    }
  }

  private scheduleDebouncedRun(delaySec: number, reason: string): void {
    if (this.debounceTimer) {
      clearTimeout(this.debounceTimer);
    }
    this.debounceTimer = setTimeout(() => {
      this.debounceTimer = null;
      void this.triggerPipeline(reason);
    }, Math.max(3, delaySec) * 1000);
  }

  getStatus(): AutomationRuntimeStatus {
    const settings = this.db.getSettings();
    return {
      enabled: settings.automation.enabled,
      running: this.running,
      watching: Boolean(this.watcher),
      watchDir: this.watchDir,
      lastRunAt: this.lastRunAt,
      lastResult: this.lastResult,
      nextScheduledAt: this.nextScheduledAt,
    };
  }

  async runNow(): Promise<AutomationRuntimeStatus> {
    await this.triggerPipeline('手动立即执行', { ignoreMasterSwitch: false });
    return this.getStatus();
  }

  async triggerPipeline(
    reason: string,
    options: { ignoreMasterSwitch?: boolean } = {}
  ): Promise<void> {
    const settings = this.db.getSettings();
    const auto = settings.automation;

    if (!options.ignoreMasterSwitch && !auto.enabled) {
      return;
    }

    if (this.running || activeTasks.list().some((t) => t.scope === 'batch')) {
      this.lastRunAt = new Date().toISOString();
      this.lastResult = `${reason}：已有任务正在运行，跳过本次执行`;
      return;
    }

    if (!auto.autoScan.enabled && !auto.autoScrape.enabled && !auto.autoOrganize.enabled) {
      this.lastRunAt = new Date().toISOString();
      this.lastResult = `${reason}：未启用任何自动化步骤`;
      return;
    }

    this.running = true;
    const summaryParts: string[] = [];

    try {
      let newlyAddedIds: string[] = [];
      let scrapedTargetIds: string[] = [];

      // Step 1: Auto Scan
      if (auto.autoScan.enabled) {
        if (!settings.sourceDir) {
          summaryParts.push('跳过扫描（未配置源目录）');
        } else {
          const beforeIds = new Set(this.db.listTracks().map((t) => t.id));
          const scanRes = await runIncrementalScan(this.db);
          const afterTracks = this.db.listTracks();
          newlyAddedIds = afterTracks
            .filter((t) => !beforeIds.has(t.id) && t.status === 'pending_scrape')
            .map((t) => t.id);

          summaryParts.push(
            newlyAddedIds.length > 0
              ? `扫描新增 ${newlyAddedIds.length} 首`
              : `扫描完成（共 ${scanRes.totalFound} 首，无新曲）`
          );
        }
      }

      // Step 2: Auto Scrape
      if (auto.autoScrape.enabled) {
        let scrapeTargets: string[] = [];
        if (auto.autoScrape.scope === 'new_only') {
          scrapeTargets = newlyAddedIds;
        } else {
          const allTracks = this.db.listTracks();
          scrapeTargets = allTracks
            .filter((t) => {
              if (t.status === 'pending_scrape') return true;
              if (!auto.autoScrape.skipFailed && t.status === 'error' && !t.scrapedMeta) {
                return true;
              }
              return false;
            })
            .map((t) => t.id);
        }

        if (auto.autoScrape.maxPerRun > 0 && scrapeTargets.length > auto.autoScrape.maxPerRun) {
          scrapeTargets = scrapeTargets.slice(0, auto.autoScrape.maxPerRun);
        }

        if (scrapeTargets.length > 0) {
          scrapedTargetIds = [...scrapeTargets];
          const scrapeRes = await scrapeBatchTracks(this.db, scrapeTargets);
          summaryParts.push(`刮削成功 ${scrapeRes.succeeded}/${scrapeRes.total}`);
        } else {
          summaryParts.push('无需刮削');
        }
      }

      // Step 3: Auto Organize
      if (auto.autoOrganize.enabled) {
        if (!settings.targetDir) {
          summaryParts.push('跳过整理（未配置整理目录）');
        } else {
          const sessionIds = new Set<string>([...newlyAddedIds, ...scrapedTargetIds]);
          const allPendingOrganize = this.db.listTracks({ status: 'pending_organize' });
          const pendingOrganize =
            auto.autoOrganize.scope === 'new_only'
              ? allPendingOrganize.filter((t) => sessionIds.has(t.id))
              : allPendingOrganize;
          let skippedByRule = 0;
          const eligible: string[] = [];

          for (const track of pendingOrganize) {
            const score = getTrackScore(track);
            if (score < auto.autoOrganize.minMatchScore) {
              skippedByRule++;
              continue;
            }
            if (auto.autoOrganize.requireCover && !trackHasCover(track)) {
              skippedByRule++;
              continue;
            }
            if (auto.autoOrganize.requireLyrics && !trackHasLyrics(track)) {
              skippedByRule++;
              continue;
            }
            eligible.push(track.id);
          }

          const limited =
            auto.autoOrganize.maxPerRun > 0
              ? eligible.slice(0, auto.autoOrganize.maxPerRun)
              : eligible;

          if (limited.length > 0) {
            const orgRes = await organizeBatchTracks(this.db, limited);
            summaryParts.push(
              `整理成功 ${orgRes.succeeded}/${orgRes.total}` +
                (skippedByRule > 0 ? `（${skippedByRule} 首未达自动整理条件跳过）` : '')
            );
          } else if (skippedByRule > 0) {
            summaryParts.push(`整理跳过 ${skippedByRule} 首（未达匹配分/条件）`);
          } else {
            summaryParts.push('无需整理');
          }
        }
      }

      this.lastRunAt = new Date().toISOString();
      this.lastResult = `${reason}：${summaryParts.join(' · ')}`;
    } catch (err) {
      this.lastRunAt = new Date().toISOString();
      this.lastResult = `${reason}失败：${err instanceof Error ? err.message : String(err)}`;
    } finally {
      this.running = false;
    }
  }
}
