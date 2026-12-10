import fs from 'node:fs/promises';
import path from 'node:path';
import { parseFile } from 'music-metadata';
import type { TrackMetadata, TrackStatus } from '@sonictag/shared';
import type { AppDatabase } from '../db.js';
import { eventHub } from './events.js';
import { activeTasks } from './activeTasks.js';
import { parseSingleFileCue, type ParsedSingleFileCue } from './cue.js';

export const AUDIO_EXTENSIONS = new Set([
  '.flac',
  '.mp3',
  '.m4a',
  '.aac',
  '.ogg',
  '.opus',
  '.wav',
  '.aiff',
  '.alac',
  '.wma',
  '.ape',
  '.wv',
  '.dsf',
  '.dff',
]);

const IGNORED_DIRS = new Set(['.git', 'node_modules', '@eaDir', '#recycle', '.Trash']);

async function walkMediaFiles(rootDir: string): Promise<{
  audioFiles: string[];
  cueFiles: string[];
}> {
  const audioFiles: string[] = [];
  const cueFiles: string[] = [];

  async function walk(dir: string): Promise<void> {
    let entries;
    try {
      entries = await fs.readdir(dir, { withFileTypes: true });
    } catch {
      return;
    }

    for (const entry of entries) {
      if (entry.name.startsWith('.') || IGNORED_DIRS.has(entry.name)) {
        continue;
      }
      const fullPath = path.join(dir, entry.name);
      if (entry.isDirectory()) {
        await walk(fullPath);
      } else if (entry.isFile()) {
        const ext = path.extname(entry.name).toLowerCase();
        if (ext === '.cue') {
          cueFiles.push(fullPath);
        } else if (AUDIO_EXTENSIONS.has(ext)) {
          audioFiles.push(fullPath);
        }
      }
    }
  }

  await walk(rootDir);
  return { audioFiles, cueFiles };
}

/**
 * Fallback heuristic parser when embedded tags are missing.
 */
function parseFromFileName(filePath: string, sourceDir: string): Partial<TrackMetadata> {
  const ext = path.extname(filePath);
  const baseName = path.basename(filePath, ext).trim();
  const relDir = path.dirname(path.relative(sourceDir, filePath));
  const dirParts = relDir === '.' ? [] : relDir.split(path.sep).filter(Boolean);

  let trackNumber: number | undefined;
  let cleaned = baseName;

  // Match leading track number: "01 - Title", "01. Title", "1-02 Title"
  const trackMatch = cleaned.match(/^(?:\d+[-.])?(\d{1,2})\s*[-._\s]\s*(.+)$/);
  if (trackMatch) {
    trackNumber = parseInt(trackMatch[1], 10);
    cleaned = trackMatch[2].trim();
  }

  let artist: string | undefined;
  let title: string = cleaned;

  // Match "Artist - Title"
  const dashSplit = cleaned.split(/\s+-\s+/);
  if (dashSplit.length >= 2) {
    artist = dashSplit[0].trim();
    title = dashSplit.slice(1).join(' - ').trim();
  }

  const album = dirParts.length >= 1 ? dirParts[dirParts.length - 1] : undefined;
  if (!artist && dirParts.length >= 2) {
    artist = dirParts[dirParts.length - 2];
  }

  return {
    title: title || baseName,
    artist,
    album,
    trackNumber,
  };
}

/**
 * Newly scanned tracks always start as `pending_scrape` until scraped.
 * Only scraped tracks can transition to `pending_organize` and be organized.
 */
export function classifyInitialStatus(_meta: TrackMetadata, _hasEmbeddedTags: boolean): TrackStatus {
  return 'pending_scrape';
}

function buildAlbumGroupKey(relativePath: string, meta: TrackMetadata): string {
  const dir = path.dirname(relativePath).toLowerCase();
  const album = (meta.album || '').trim().toLowerCase();
  const albumArtist = (meta.albumArtist || meta.artist || '').trim().toLowerCase();
  if (album && albumArtist) {
    return `${albumArtist}::${album}`;
  }
  if (dir && dir !== '.') {
    return `dir::${dir}`;
  }
  return `single::${relativePath.toLowerCase()}`;
}

export interface ScanResult {
  totalFound: number;
  addedOrUpdated: number;
  skippedUnchanged: number;
  removedMissing: number;
}

export async function runIncrementalScan(db: AppDatabase): Promise<ScanResult> {
  const settings = db.getSettings();
  if (!settings.sourceDir) {
    throw new Error('请先在设置页面配置源目录（Source Directory）');
  }

  const stat = await fs.stat(settings.sourceDir).catch(() => null);
  if (!stat || !stat.isDirectory()) {
    throw new Error(`源目录不存在或不可访问: ${settings.sourceDir}`);
  }

  if (activeTasks.hasBatchTask('scan')) {
    throw new Error('扫描任务正在进行中，请稍候');
  }

  const task = db.createTaskHistory('scan', `扫描目录 ${settings.sourceDir}`);
  activeTasks.start({
    taskId: task.id,
    type: 'scan',
    scope: 'batch',
    trackIds: [],
    current: 0,
    total: 0,
    message: `正在扫描目录: ${settings.sourceDir}`,
  });
  eventHub.emitProgress({
    taskId: task.id,
    type: 'scan',
    scope: 'batch',
    phase: 'started',
    current: 0,
    total: 0,
    message: `正在扫描目录: ${settings.sourceDir}`,
  });

  try {
    const { audioFiles, cueFiles } = await walkMediaFiles(settings.sourceDir);

    // 1. Parse single-file monolithic CUE sheets (e.g. Album.wav + Album.cue)
    const singleFileCues: ParsedSingleFileCue[] = [];
    const cueHandledAudioPaths = new Set<string>();
    for (const cuePath of cueFiles) {
      try {
        const parsedCue = await parseSingleFileCue(cuePath);
        if (parsedCue) {
          singleFileCues.push(parsedCue);
          cueHandledAudioPaths.add(path.resolve(parsedCue.audioPath));
        }
      } catch {
        // Ignore malformed CUE files
      }
    }

    // Exclude monolithic audio images already expanded via their CUE sheet
    const standaloneFiles = audioFiles.filter(
      (f) => !cueHandledAudioPaths.has(path.resolve(f))
    );

    const cueTrackCount = singleFileCues.reduce((sum, c) => sum + c.tracks.length, 0);
    const totalItems = standaloneFiles.length + cueTrackCount;

    const existingSet = new Set<string>();
    let addedOrUpdated = 0;
    let skippedUnchanged = 0;
    let processedCount = 0;

    // 2. Process CUE-expanded virtual tracks first
    for (const cue of singleFileCues) {
      const audioStat = await fs.stat(cue.audioPath);
      const cueStat = await fs.stat(cue.cuePath);
      const combinedMtime = Math.max(audioStat.mtimeMs, cueStat.mtimeMs);
      const ext = path.extname(cue.audioPath).toLowerCase();
      const relDir = path.dirname(path.relative(settings.sourceDir, cue.audioPath));

      let audioFormatMeta: {
        duration?: number;
        bitrate?: number;
        sampleRate?: number;
        format: string;
      } | null = null;

      for (const ct of cue.tracks) {
        const trackTag = String(ct.trackNumber).padStart(2, '0');
        const virtualSourcePath = `${cue.audioPath}#track=${trackTag}`;
        existingSet.add(virtualSourcePath);

        const existing = db.getTrackBySourcePath(virtualSourcePath);
        if (
          existing &&
          existing.fileSize === audioStat.size &&
          Math.abs(existing.mtimeMs - combinedMtime) < 1 &&
          existing.originalMeta.cue?.cuePath === cue.cuePath
        ) {
          skippedUnchanged++;
          processedCount++;
          continue;
        }

        // Parse monolithic audio container header once per album
        if (!audioFormatMeta) {
          try {
            const parsed = await parseFile(cue.audioPath, { duration: true });
            audioFormatMeta = {
              duration: parsed.format.duration,
              bitrate: parsed.format.bitrate
                ? Math.round(parsed.format.bitrate / 1000)
                : undefined,
              sampleRate: parsed.format.sampleRate,
              format: ext.replace(/^\./, '').toUpperCase(),
            };
          } catch {
            audioFormatMeta = {
              format: ext.replace(/^\./, '').toUpperCase(),
            };
          }
        }

        const durationSec =
          ct.endSec !== undefined
            ? Math.max(1, Math.round(ct.endSec - ct.startSec))
            : audioFormatMeta.duration
              ? Math.max(1, Math.round(audioFormatMeta.duration - ct.startSec))
              : undefined;

        const trackTitle = ct.title || `Track ${trackTag}`;
        const displayFileName = `${trackTag} - ${trackTitle}${ext}`;
        const relativePath =
          relDir && relDir !== '.' ? path.join(relDir, displayFileName) : displayFileName;

        const mergedMeta: TrackMetadata = {
          title: trackTitle,
          artist: ct.artist || cue.albumArtist,
          albumArtist: cue.albumArtist || ct.artist,
          album: cue.albumTitle,
          year: cue.year,
          genre: cue.genre,
          trackNumber: ct.trackNumber,
          totalTracks: cue.tracks.length,
          discNumber: 1,
          duration: durationSec,
          bitrate: audioFormatMeta.bitrate,
          sampleRate: audioFormatMeta.sampleRate,
          format: audioFormatMeta.format,
          cue: {
            cuePath: cue.cuePath,
            audioPath: cue.audioPath,
            trackNumber: ct.trackNumber,
            startSec: ct.startSec,
            endSec: ct.endSec,
          },
        };

        const status = classifyInitialStatus(mergedMeta, true);
        const albumGroupKey = buildAlbumGroupKey(relativePath, mergedMeta);

        db.upsertScannedTrack({
          sourcePath: virtualSourcePath,
          relativePath,
          fileName: displayFileName,
          ext,
          fileSize: audioStat.size,
          mtimeMs: combinedMtime,
          status,
          originalMeta: mergedMeta,
          albumGroupKey,
        });

        addedOrUpdated++;
        processedCount++;

        if (processedCount % 5 === 0 || processedCount === totalItems) {
          const msg = `已扫描 ${processedCount}/${totalItems} 首 (${displayFileName})`;
          activeTasks.update(task.id, {
            current: processedCount,
            total: totalItems,
            message: msg,
          });
          eventHub.emitProgress({
            taskId: task.id,
            type: 'scan',
            scope: 'batch',
            phase: 'progress',
            current: processedCount,
            total: totalItems,
            message: msg,
          });
        }
      }
    }

    // 3. Process standalone audio files
    for (let i = 0; i < standaloneFiles.length; i++) {
      const filePath = standaloneFiles[i];
      existingSet.add(filePath);
      const fileStat = await fs.stat(filePath);
      const existing = db.getTrackBySourcePath(filePath);

      // Incremental check: skip if mtime & size are identical
      if (
        existing &&
        existing.fileSize === fileStat.size &&
        Math.abs(existing.mtimeMs - fileStat.mtimeMs) < 1
      ) {
        skippedUnchanged++;
        processedCount++;
        continue;
      }

      const ext = path.extname(filePath).toLowerCase();
      const relativePath = path.relative(settings.sourceDir, filePath);
      const fileName = path.basename(filePath);

      let meta: TrackMetadata = {};
      let hasEmbeddedTags = false;

      try {
        const parsed = await parseFile(filePath, { duration: true });
        const c = parsed.common;
        const f = parsed.format;
        hasEmbeddedTags = Boolean(c.title || c.artist || c.album);

        meta = {
          title: c.title?.trim(),
          artist: c.artist?.trim(),
          albumArtist: c.albumartist?.trim(),
          album: c.album?.trim(),
          year: c.year,
          trackNumber: c.track?.no ?? undefined,
          totalTracks: c.track?.of ?? undefined,
          discNumber: c.disk?.no ?? undefined,
          totalDiscs: c.disk?.of ?? undefined,
          genre: c.genre?.[0]?.trim(),
          duration: f.duration ? Math.round(f.duration) : undefined,
          bitrate: f.bitrate ? Math.round(f.bitrate / 1000) : undefined,
          sampleRate: f.sampleRate,
          format: ext.replace(/^\./, '').toUpperCase(),
          hasEmbeddedCover: Boolean(c.picture && c.picture.length > 0),
        };
      } catch {
        // Fallback if audio header cannot be parsed
        meta = {
          format: ext.replace(/^\./, '').toUpperCase(),
        };
      }

      const heuristic = parseFromFileName(filePath, settings.sourceDir);
      const mergedMeta: TrackMetadata = {
        ...heuristic,
        ...Object.fromEntries(
          Object.entries(meta).filter(([, v]) => v !== undefined && v !== '')
        ),
      };

      const status = classifyInitialStatus(mergedMeta, hasEmbeddedTags);
      const albumGroupKey = buildAlbumGroupKey(relativePath, mergedMeta);

      db.upsertScannedTrack({
        sourcePath: filePath,
        relativePath,
        fileName,
        ext,
        fileSize: fileStat.size,
        mtimeMs: fileStat.mtimeMs,
        status,
        originalMeta: mergedMeta,
        albumGroupKey,
      });

      addedOrUpdated++;
      processedCount++;

      if (processedCount % 5 === 0 || processedCount === totalItems) {
        const msg = `已扫描 ${processedCount}/${totalItems} 首 (${fileName})`;
        activeTasks.update(task.id, {
          current: processedCount,
          total: totalItems,
          message: msg,
        });
        eventHub.emitProgress({
          taskId: task.id,
          type: 'scan',
          scope: 'batch',
          phase: 'progress',
          current: processedCount,
          total: totalItems,
          message: msg,
        });
      }
    }

    const removedMissing = db.deleteMissingSourcePaths(existingSet);
    const summary = `扫描完成：共发现 ${totalItems} 首${cueTrackCount > 0 ? `（含 CUE 整轨分轨 ${cueTrackCount} 首）` : ''}，新增/更新 ${addedOrUpdated} 首，跳过未变更 ${skippedUnchanged} 首，移除缺失 ${removedMissing} 首`;

    db.finishTaskHistory(task.id, {
      status: 'completed',
      summary,
      processed: totalItems,
      succeeded: addedOrUpdated + skippedUnchanged,
      failed: 0,
    });

    eventHub.emitProgress({
      taskId: task.id,
      type: 'scan',
      scope: 'batch',
      phase: 'completed',
      current: totalItems,
      total: totalItems,
      message: summary,
    });
    activeTasks.finish(task.id);

    return {
      totalFound: totalItems,
      addedOrUpdated,
      skippedUnchanged,
      removedMissing,
    };
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err);
    db.finishTaskHistory(task.id, {
      status: 'failed',
      summary: `扫描失败: ${message}`,
      processed: 0,
      succeeded: 0,
      failed: 1,
    });
    eventHub.emitProgress({
      taskId: task.id,
      type: 'scan',
      scope: 'batch',
      phase: 'failed',
      current: 0,
      total: 0,
      message: `扫描失败: ${message}`,
    });
    activeTasks.finish(task.id);
    throw err;
  }
}
