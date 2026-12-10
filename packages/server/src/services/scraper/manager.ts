import {
  SCRAPER_SOURCE_MAP,
  type AppSettings,
  type ScrapeCandidate,
  type ScraperSourceId,
  type TaskLogFieldDetail,
  type TaskLogSourceAttempt,
  type TrackMetadata,
  type TrackRecord,
} from '@sonictag/shared';
import type { AppDatabase } from '../../db.js';
import { eventHub } from '../events.js';
import { activeTasks } from '../activeTasks.js';
import type { ScrapeQuery, ScraperProvider } from './base.js';
import { neteaseScraper } from './netease.js';
import { qqScraper } from './qq.js';
import { kugouScraper } from './kugou.js';
import { kuwoScraper } from './kuwo.js';
import { miguScraper } from './migu.js';
import { musicbrainzScraper } from './musicbrainz.js';
import { itunesScraper } from './itunes.js';
import { deezerScraper } from './deezer.js';
import { discogsScraper } from './discogs.js';
import { resolveLyricsWithSource } from './lyrics.js';
import {
  convertCandidateToSimplified,
  convertMetadataToSimplified,
} from './chinese.js';

const PROVIDERS: Record<ScraperSourceId, ScraperProvider> = {
  netease: neteaseScraper,
  qq: qqScraper,
  kugou: kugouScraper,
  kuwo: kuwoScraper,
  migu: miguScraper,
  musicbrainz: musicbrainzScraper,
  itunes: itunesScraper,
  deezer: deezerScraper,
  discogs: discogsScraper,
};

function resolveOrderedSources(
  settings: AppSettings,
  albumPreferredSource: ScraperSourceId | null,
  explicitPreferredSource?: ScraperSourceId
): ScraperSourceId[] {
  const enabled = new Set(settings.enabledSources);
  const ordered = settings.sourcePriority.filter((id) => enabled.has(id));

  // If user explicitly picked a source for this scrape, put it first
  if (explicitPreferredSource && PROVIDERS[explicitPreferredSource]) {
    return [
      explicitPreferredSource,
      ...ordered.filter((id) => id !== explicitPreferredSource),
    ];
  }

  // Same-album source affinity: prioritize the source already matched for this album
  if (
    settings.preferSameAlbumSource &&
    albumPreferredSource &&
    enabled.has(albumPreferredSource)
  ) {
    return [
      albumPreferredSource,
      ...ordered.filter((id) => id !== albumPreferredSource),
    ];
  }

  return ordered;
}

function candidateToMetadata(
  candidate: ScrapeCandidate,
  original: TrackMetadata,
  fields: AppSettings['scrapeFields']
): TrackMetadata {
  const base: TrackMetadata = { ...original };
  if (fields.title) base.title = candidate.title || original.title;
  if (fields.artist) base.artist = candidate.artist || original.artist;
  if (fields.albumArtist) {
    base.albumArtist = candidate.albumArtist || candidate.artist || original.albumArtist;
  }
  if (fields.album) base.album = candidate.album || original.album;
  if (fields.year) base.year = candidate.year ?? original.year;
  if (fields.trackNumber) {
    base.trackNumber = candidate.trackNumber ?? original.trackNumber;
    base.totalTracks = candidate.totalTracks ?? original.totalTracks;
  }
  if (fields.discNumber) base.discNumber = candidate.discNumber ?? original.discNumber;
  if (fields.genre) base.genre = candidate.genre || original.genre;
  if (fields.cover) base.coverUrl = candidate.coverUrl || original.coverUrl;
  if (fields.lyrics) base.lyrics = candidate.lyrics || original.lyrics;
  base.duration = original.duration ?? candidate.duration;
  return base;
}

function getSourceDisplayName(sourceId: ScraperSourceId): string {
  return SCRAPER_SOURCE_MAP[sourceId]?.name || sourceId;
}

function buildScrapedFieldDetails(
  candidate: ScrapeCandidate,
  scrapedMeta: TrackMetadata,
  fields: AppSettings['scrapeFields'],
  primarySourceName: string,
  lyricsSourceName?: string
): TaskLogFieldDetail[] {
  const details: TaskLogFieldDetail[] = [];

  if (fields.title && scrapedMeta.title) {
    details.push({
      field: 'title',
      label: '歌曲标题',
      value: scrapedMeta.title,
      source: candidate.title ? primarySourceName : '保留原标签',
    });
  }
  if (fields.artist && scrapedMeta.artist) {
    details.push({
      field: 'artist',
      label: '艺术家',
      value: scrapedMeta.artist,
      source: candidate.artist ? primarySourceName : '保留原标签',
    });
  }
  if (fields.albumArtist && scrapedMeta.albumArtist) {
    details.push({
      field: 'albumArtist',
      label: '专辑艺术家',
      value: scrapedMeta.albumArtist,
      source:
        candidate.albumArtist || candidate.artist ? primarySourceName : '保留原标签',
    });
  }
  if (fields.album && scrapedMeta.album) {
    details.push({
      field: 'album',
      label: '专辑名',
      value: scrapedMeta.album,
      source: candidate.album ? primarySourceName : '保留原标签',
    });
  }
  if (fields.year && scrapedMeta.year) {
    details.push({
      field: 'year',
      label: '发行年份',
      value: String(scrapedMeta.year),
      source: candidate.year != null ? primarySourceName : '保留原标签',
    });
  }
  if (fields.trackNumber && scrapedMeta.trackNumber) {
    details.push({
      field: 'trackNumber',
      label: '音轨号',
      value: scrapedMeta.totalTracks
        ? `${scrapedMeta.trackNumber}/${scrapedMeta.totalTracks}`
        : String(scrapedMeta.trackNumber),
      source: candidate.trackNumber != null ? primarySourceName : '保留原标签',
    });
  }
  if (fields.discNumber && scrapedMeta.discNumber) {
    details.push({
      field: 'discNumber',
      label: '碟片号',
      value: String(scrapedMeta.discNumber),
      source: candidate.discNumber != null ? primarySourceName : '保留原标签',
    });
  }
  if (fields.genre && scrapedMeta.genre) {
    details.push({
      field: 'genre',
      label: '流派',
      value: scrapedMeta.genre,
      source: candidate.genre ? primarySourceName : '保留原标签',
    });
  }
  if (fields.cover) {
    details.push({
      field: 'cover',
      label: '专辑封面',
      value: scrapedMeta.coverUrl ? '已获取封面' : '未获取到封面',
      source: candidate.coverUrl ? primarySourceName : undefined,
    });
  }
  if (fields.lyrics) {
    const lrcLen = scrapedMeta.lyrics?.trim().length || 0;
    const isSynced = Boolean(scrapedMeta.lyrics && /\[\d{2}:\d{2}/.test(scrapedMeta.lyrics));
    details.push({
      field: 'lyrics',
      label: '歌词',
      value:
        lrcLen > 0
          ? `${isSynced ? '同步歌词' : '纯文本歌词'} (${lrcLen} 字)`
          : '未获取到歌词',
      source: lrcLen > 0 ? lyricsSourceName || primarySourceName : undefined,
    });
  }

  return details;
}

export interface ScrapeTrackOptions {
  preferredSource?: ScraperSourceId;
  queryOverride?: Partial<ScrapeQuery>;
  /** When true, query multiple sources to collect richer candidate choices for manual review */
  collectAllCandidates?: boolean;
  /** Internal flag when invoked inside scrapeBatchTracks so we don't nest task records */
  partOfBatch?: boolean;
  /** Parent batch task ID so per-track detailed logs are recorded under the batch task */
  parentTaskId?: string;
}

export async function scrapeSingleTrack(
  db: AppDatabase,
  trackId: string,
  options: ScrapeTrackOptions = {}
): Promise<TrackRecord> {
  const track = db.getTrackById(trackId);
  if (!track) {
    throw new Error(`未找到音轨: ${trackId}`);
  }

  if (!options.partOfBatch && activeTasks.isTrackBusy(trackId)) {
    throw new Error('该曲目正在刮削或整理中，请勿重复提交');
  }

  const settings = db.getSettings();
  const albumPreferred = db.getAlbumPreferredSource(track.albumGroupKey);
  const sources = resolveOrderedSources(
    settings,
    albumPreferred,
    options.preferredSource
  );

  if (sources.length === 0) {
    throw new Error('请至少在设置中启用一个刮削源');
  }

  const singleTask = !options.partOfBatch
    ? db.createTaskHistory('scrape', `单曲刮削: ${track.fileName}`)
    : null;
  const logTaskId = singleTask?.id || options.parentTaskId;

  if (singleTask) {
    const startMsg = `正在刮削: ${track.fileName}`;
    activeTasks.start({
      taskId: singleTask.id,
      type: 'scrape',
      scope: 'single',
      trackIds: [track.id],
      current: 0,
      total: 1,
      message: startMsg,
    });
    eventHub.emitProgress({
      taskId: singleTask.id,
      type: 'scrape',
      scope: 'single',
      phase: 'started',
      current: 0,
      total: 1,
      trackId: track.id,
      trackIds: [track.id],
      message: startMsg,
    });
  }

  try {
    const hasOverride = Boolean(options.queryOverride);
    const query: ScrapeQuery = hasOverride
      ? {
          title:
            options.queryOverride?.title?.trim() ||
            track.originalMeta.title ||
            track.fileName,
          artist: options.queryOverride?.artist?.trim() || undefined,
          album: options.queryOverride?.album?.trim() || undefined,
          duration: track.originalMeta.duration,
        }
      : {
          title: track.originalMeta.title || track.fileName,
          artist: track.originalMeta.artist,
          album: track.originalMeta.album,
          duration: track.originalMeta.duration,
        };

    const allCandidates: ScrapeCandidate[] = [];
    const triedSources: TaskLogSourceAttempt[] = [];
    const errors: string[] = [];

    for (const sourceId of sources) {
      const provider = PROVIDERS[sourceId];
      if (!provider) continue;
      const sourceName = getSourceDisplayName(sourceId);

      try {
        const results = await provider.search(query, {
          discogsToken: settings.discogsToken,
        });

        let topScore: number | undefined;
        for (const cand of results) {
          const isAlbumAffinity =
            settings.preferSameAlbumSource &&
            albumPreferred === sourceId &&
            cand.score >= 65;
          const adjustedScore = isAlbumAffinity
            ? Math.min(100, cand.score + 6)
            : cand.score;

          if (topScore === undefined || adjustedScore > topScore) {
            topScore = adjustedScore;
          }

          allCandidates.push({
            ...cand,
            score: adjustedScore,
            matchReason: isAlbumAffinity
              ? `${cand.matchReason} · 同专辑源优先`
              : cand.matchReason,
          });
        }

        triedSources.push({
          sourceId,
          sourceName,
          hits: results.length,
          topScore,
        });

        const bestFromThisSource = results[0];
        if (!options.collectAllCandidates && bestFromThisSource && bestFromThisSource.score >= 82) {
          break;
        }
      } catch (err) {
        const errText = err instanceof Error ? err.message : String(err);
        triedSources.push({
          sourceId,
          sourceName,
          hits: 0,
          error: errText,
        });
        errors.push(`${sourceName}: ${errText}`);
      }
    }

    const priorityIndex = new Map<ScraperSourceId, number>(
      sources.map((s, idx) => [s, idx])
    );
    allCandidates.sort((a, b) => {
      if (b.score !== a.score) return b.score - a.score;
      return (priorityIndex.get(a.sourceId) ?? 99) - (priorityIndex.get(b.sourceId) ?? 99);
    });

    const best = allCandidates[0];
    if (!best) {
      const errMsg =
        errors.length > 0
          ? `所有刮削源均未匹配 (${errors.slice(0, 2).join('; ')})`
          : '未找到匹配的元数据结果';
      const updated = db.updateTrackScrapeResult(track.id, {
        status: track.status === 'organized' ? 'organized' : 'pending_scrape',
        scrapedMeta: track.scrapedMeta,
        matchedSource: track.matchedSource,
        candidates: [],
        lastError: errMsg,
      });

      if (logTaskId) {
        db.appendTaskLogEntry(logTaskId, {
          trackId: track.id,
          fileName: track.fileName,
          status: 'failed',
          triedSources,
          message: errMsg,
        });
      }

      if (singleTask) {
        db.finishTaskHistory(singleTask.id, {
          status: 'completed',
          summary: `单曲刮削未匹配: ${track.fileName}`,
          processed: 1,
          succeeded: 0,
          failed: 1,
        });
        eventHub.emitProgress({
          taskId: singleTask.id,
          type: 'scrape',
          scope: 'single',
          phase: 'completed',
          current: 1,
          total: 1,
          trackId: track.id,
          message: `未匹配: ${track.fileName}`,
        });
      }
      return updated!;
    }

    if (settings.preferSameAlbumSource && track.albumGroupKey) {
      db.setAlbumPreferredSource(track.albumGroupKey, best.sourceId);
    }

    // Enrich lyrics if enabled and not yet present on the winning candidate
    const primarySourceName = getSourceDisplayName(best.sourceId);
    let lyricsSourceName: string | undefined = best.lyrics?.trim()
      ? primarySourceName
      : undefined;

    if (settings.scrapeFields.lyrics && !best.lyrics) {
      const resolved = await resolveLyricsWithSource(best);
      if (resolved) {
        best.lyrics = resolved.lyrics;
        lyricsSourceName = resolved.sourceName;
      }
    }

    const finalCandidates = settings.convertTraditionalToSimplified
      ? allCandidates.slice(0, 15).map(convertCandidateToSimplified)
      : allCandidates.slice(0, 15);
    const finalBest = finalCandidates[0] || best;

    const rawScrapedMeta = candidateToMetadata(
      finalBest,
      track.originalMeta,
      settings.scrapeFields
    );
    const scrapedMeta = settings.convertTraditionalToSimplified
      ? convertMetadataToSimplified(rawScrapedMeta)
      : rawScrapedMeta;

    const updated = db.updateTrackScrapeResult(track.id, {
      status: 'pending_organize',
      scrapedMeta,
      matchedSource: best.sourceId,
      candidates: finalCandidates,
      lastError: null,
    });

    const fieldDetails = buildScrapedFieldDetails(
      finalBest,
      scrapedMeta,
      settings.scrapeFields,
      primarySourceName,
      lyricsSourceName
    );

    if (logTaskId) {
      db.appendTaskLogEntry(logTaskId, {
        trackId: track.id,
        fileName: track.fileName,
        status: 'succeeded',
        sourceId: best.sourceId,
        sourceName: primarySourceName,
        lyricsSourceName:
          settings.scrapeFields.lyrics && scrapedMeta.lyrics
            ? lyricsSourceName
            : undefined,
        matchScore: best.score,
        triedSources,
        fields: fieldDetails,
        message: settings.convertTraditionalToSimplified
          ? `${finalBest.matchReason} · 已转简体`
          : finalBest.matchReason,
      });
    }

    if (singleTask) {
      const doneMsg = `单曲刮削完成: ${track.fileName} → ${primarySourceName}`;
      db.finishTaskHistory(singleTask.id, {
        status: 'completed',
        summary: doneMsg,
        processed: 1,
        succeeded: 1,
        failed: 0,
      });
      eventHub.emitProgress({
        taskId: singleTask.id,
        type: 'scrape',
        scope: 'single',
        phase: 'completed',
        current: 1,
        total: 1,
        trackId: track.id,
        message: doneMsg,
      });
    }

    return updated!;
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err);
    if (logTaskId) {
      db.appendTaskLogEntry(logTaskId, {
        trackId: track.id,
        fileName: track.fileName,
        status: 'failed',
        message: msg,
      });
    }
    if (singleTask) {
      db.finishTaskHistory(singleTask.id, {
        status: 'failed',
        summary: `单曲刮削失败: ${track.fileName} - ${msg}`,
        processed: 1,
        succeeded: 0,
        failed: 1,
      });
      eventHub.emitProgress({
        taskId: singleTask.id,
        type: 'scrape',
        scope: 'single',
        phase: 'failed',
        current: 1,
        total: 1,
        trackId: track.id,
        message: `刮削失败: ${msg}`,
      });
    }
    throw err;
  } finally {
    if (singleTask) {
      activeTasks.finish(singleTask.id);
    }
  }
}

export async function applyTrackCandidate(
  db: AppDatabase,
  trackId: string,
  candidateId: string
): Promise<TrackRecord> {
  const track = db.getTrackById(trackId);
  if (!track) {
    throw new Error(`未找到音轨: ${trackId}`);
  }

  const candidate = track.candidates.find((c) => c.id === candidateId);
  if (!candidate) {
    throw new Error(`未找到候选匹配项: ${candidateId}`);
  }

  const settings = db.getSettings();
  if (settings.preferSameAlbumSource && track.albumGroupKey) {
    db.setAlbumPreferredSource(track.albumGroupKey, candidate.sourceId);
  }

  if (settings.scrapeFields.lyrics && !candidate.lyrics) {
    const resolved = await resolveLyricsWithSource(candidate);
    if (resolved) {
      candidate.lyrics = resolved.lyrics;
    }
  }

  const effectiveCandidate = settings.convertTraditionalToSimplified
    ? convertCandidateToSimplified(candidate)
    : candidate;

  const rawScrapedMeta = candidateToMetadata(
    effectiveCandidate,
    track.originalMeta,
    settings.scrapeFields
  );
  const scrapedMeta = settings.convertTraditionalToSimplified
    ? convertMetadataToSimplified(rawScrapedMeta)
    : rawScrapedMeta;

  const updated = db.updateTrackScrapeResult(track.id, {
    status: 'pending_organize',
    scrapedMeta,
    matchedSource: effectiveCandidate.sourceId,
    candidates: track.candidates,
    lastError: null,
  });

  return updated!;
}

export function updateTrackMetadataManual(
  db: AppDatabase,
  trackId: string,
  metaPatch: Partial<TrackMetadata>
): TrackRecord {
  const track = db.getTrackById(trackId);
  if (!track) {
    throw new Error(`未找到音轨: ${trackId}`);
  }

  const merged: TrackMetadata = {
    ...(track.scrapedMeta || track.originalMeta),
    ...metaPatch,
  };

  const updated = db.updateTrackScrapeResult(track.id, {
    status: 'pending_organize',
    scrapedMeta: merged,
    matchedSource: track.matchedSource,
    candidates: track.candidates,
    lastError: null,
  });

  return updated!;
}

export interface BatchScrapeResult {
  total: number;
  succeeded: number;
  failed: number;
}

export async function scrapeBatchTracks(
  db: AppDatabase,
  trackIds?: string[]
): Promise<BatchScrapeResult> {
  if (activeTasks.hasBatchTask('scrape')) {
    throw new Error('批量刮削任务正在进行中，请勿重复提交');
  }

  const targets = trackIds?.length
    ? trackIds
        .map((id) => db.getTrackById(id))
        .filter((t): t is TrackRecord => Boolean(t))
    : db.listTracks({ status: 'pending_scrape' });

  // Sort by albumGroupKey so tracks from the same album are scraped sequentially,
  // ensuring the first track establishes the album's preferred source for all siblings.
  targets.sort((a, b) => a.albumGroupKey.localeCompare(b.albumGroupKey));

  const targetIds = targets.map((t) => t.id);
  const task = db.createTaskHistory('scrape', `批量刮削 ${targets.length} 首音乐`);
  const startMsg = `开始批量刮削 ${targets.length} 首音乐`;

  activeTasks.start({
    taskId: task.id,
    type: 'scrape',
    scope: 'batch',
    trackIds: targetIds,
    current: 0,
    total: targets.length,
    message: startMsg,
  });

  eventHub.emitProgress({
    taskId: task.id,
    type: 'scrape',
    scope: 'batch',
    phase: 'started',
    current: 0,
    total: targets.length,
    trackIds: targetIds,
    message: startMsg,
  });

  let succeeded = 0;
  let failed = 0;

  try {
    for (let i = 0; i < targets.length; i++) {
      const track = targets[i];
      try {
        const updated = await scrapeSingleTrack(db, track.id, {
          partOfBatch: true,
          parentTaskId: task.id,
        });
        if (updated.matchedSource) {
          succeeded++;
        } else {
          failed++;
        }
        const matchedName = updated.matchedSource
          ? getSourceDisplayName(updated.matchedSource)
          : '';
        const msg = `刮削 (${i + 1}/${targets.length}): ${track.fileName}${matchedName ? ` → ${matchedName}` : ' (未匹配)'}`;
        activeTasks.update(task.id, { current: i + 1, total: targets.length, message: msg });
        eventHub.emitProgress({
          taskId: task.id,
          type: 'scrape',
          scope: 'batch',
          phase: 'progress',
          current: i + 1,
          total: targets.length,
          trackId: track.id,
          message: msg,
        });
      } catch (err) {
        failed++;
        const msg = `刮削失败 (${i + 1}/${targets.length}): ${track.fileName} - ${err instanceof Error ? err.message : String(err)}`;
        activeTasks.update(task.id, { current: i + 1, total: targets.length, message: msg });
        eventHub.emitProgress({
          taskId: task.id,
          type: 'scrape',
          scope: 'batch',
          phase: 'progress',
          current: i + 1,
          total: targets.length,
          trackId: track.id,
          message: msg,
        });
      }
    }

    const summary = `批量刮削完成：共 ${targets.length} 首，成功 ${succeeded} 首，未匹配/失败 ${failed} 首`;
    db.finishTaskHistory(task.id, {
      status: 'completed',
      summary,
      processed: targets.length,
      succeeded,
      failed,
    });

    eventHub.emitProgress({
      taskId: task.id,
      type: 'scrape',
      scope: 'batch',
      phase: 'completed',
      current: targets.length,
      total: targets.length,
      message: summary,
    });

    return { total: targets.length, succeeded, failed };
  } finally {
    activeTasks.finish(task.id);
  }
}
