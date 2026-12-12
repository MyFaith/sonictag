import path from 'node:path';
import {
  SCRAPER_SOURCE_MAP,
  type AppSettings,
  type ScrapeCandidate,
  type ScraperSourceId,
  type TaskLogAiDebug,
  type TaskLogFieldDetail,
  type TaskLogSourceAttempt,
  type TrackMetadata,
  type TrackRecord,
} from '@sonictag/shared';
import type { AppDatabase } from '../../db.js';
import { eventHub } from '../events.js';
import { activeTasks } from '../activeTasks.js';
import {
  bilingualSimilarity,
  normalizeText,
  tokenSimilarity,
  type ScrapeQuery,
  type ScraperProvider,
} from './base.js';
import { resolveDynamicArtistAliases } from './artistAlias.js';
import { findBestAlbumTracklistMatch } from './albumSearch.js';
import { resolveTracksWithAi } from '../ai.js';
import {
  inferAlbumFromRelativePath,
  inferArtistFromRelativePath,
  isDiscSubdir,
  isPlaceholderAlbum,
  isPlaceholderArtist,
  isPlaceholderTitle,
  resolveEffectiveQueryMeta,
} from '../pathMeta.js';
export { inferAlbumFromRelativePath, inferArtistFromRelativePath };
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

const CJK_SOURCES = new Set<ScraperSourceId>(['netease', 'qq', 'kugou', 'kuwo', 'migu']);
const INTL_SOURCES = new Set<ScraperSourceId>(['musicbrainz', 'itunes', 'deezer', 'discogs']);

function hasCjkText(...parts: Array<string | undefined>): boolean {
  return parts.some((p) => Boolean(p && /[\u4e00-\u9fff\u3400-\u4dbf]/.test(p)));
}

function resolveOrderedSources(
  settings: AppSettings,
  albumPreferredSource: ScraperSourceId | null,
  explicitPreferredSource?: ScraperSourceId,
  isChineseTrack?: boolean
): ScraperSourceId[] {
  const enabled = new Set(settings.enabledSources);
  let ordered = settings.sourcePriority.filter((id) => enabled.has(id));

  if (isChineseTrack === true) {
    ordered = [
      ...ordered.filter((id) => CJK_SOURCES.has(id)),
      ...ordered.filter((id) => !CJK_SOURCES.has(id)),
    ];
  } else if (isChineseTrack === false) {
    ordered = [
      ...ordered.filter((id) => INTL_SOURCES.has(id)),
      ...ordered.filter((id) => !INTL_SOURCES.has(id)),
    ];
  }

  // If user explicitly picked a source for this scrape, put it first
  if (explicitPreferredSource && PROVIDERS[explicitPreferredSource]) {
    return [
      explicitPreferredSource,
      ...ordered.filter((id) => id !== explicitPreferredSource),
    ];
  }

  // Same-album source affinity: prioritize the source already matched for this album
  if (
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

function isAlbumMatch(expectedAlbum?: string, candidateAlbum?: string): boolean {
  if (!expectedAlbum?.trim() || !candidateAlbum?.trim()) return false;
  return tokenSimilarity(expectedAlbum, candidateAlbum) >= 0.65;
}

const MIXED_FOLDER_NAME_RE =
  /合集|拼盘|杂锦|串烧|车载|抖音|热歌|金曲榜|排行榜|歌单|\b(?:various\s*artists|va|compilation|top\s*\d+)\b/i;

/**
 * Detect whether a folder group is actually a mixed/compilation dump of multiple
 * distinct albums rather than a single coherent album release.
 */
export function isMixedOrCompilationFolder(groupTracks: TrackRecord[]): boolean {
  if (groupTracks.length < 2) return false;

  // 1. Folder name explicitly suggests a compilation/mixed playlist
  const dir = path.posix.dirname(groupTracks[0].relativePath.replace(/\\/g, '/'));
  if (dir && dir !== '.' && MIXED_FOLDER_NAME_RE.test(dir)) {
    return true;
  }

  // 2. Original embedded metadata already contains >= 2 distinct non-placeholder albums
  const distinctAlbums: string[] = [];
  for (const t of groupTracks) {
    const rawAlb = t.originalMeta.album?.trim();
    if (!rawAlb || isPlaceholderAlbum(rawAlb)) continue;
    if (!distinctAlbums.some((existing) => isAlbumMatch(existing, rawAlb))) {
      distinctAlbums.push(rawAlb);
      if (distinctAlbums.length >= 2) return true;
    }
  }

  // 3. Multiple duplicate track numbers on the same disc (strong multi-album signature)
  const seenDiscTrack = new Map<string, number>();
  for (const t of groupTracks) {
    const trk = t.originalMeta.trackNumber;
    if (!trk || trk <= 0) continue;
    const disc = t.originalMeta.discNumber || 1;
    const key = `${disc}:${trk}`;
    seenDiscTrack.set(key, (seenDiscTrack.get(key) || 0) + 1);
  }
  let duplicateTrackSlots = 0;
  for (const cnt of seenDiscTrack.values()) {
    if (cnt >= 2) duplicateTrackSlots++;
  }
  if (duplicateTrackSlots >= 2) {
    return true;
  }

  return false;
}

function getBatchAlbumGroupKey(track: TrackRecord): string {
  const dir = path.posix.dirname(track.relativePath.replace(/\\/g, '/'));
  if (dir && dir !== '.') {
    const segments = dir.split('/').filter(Boolean);
    if (segments.length >= 2 && isDiscSubdir(segments[segments.length - 1])) {
      return `dir::${segments.slice(0, -1).join('/').toLowerCase()}`;
    }
    return `dir::${dir.toLowerCase()}`;
  }
  return track.albumGroupKey;
}

export interface ScrapeTrackOptions {
  preferredSource?: ScraperSourceId;
  queryOverride?: Partial<ScrapeQuery>;
  /** When true, include album in search keywords for targeted matching */
  searchWithAlbum?: boolean;
  /** When set, only persist the scrape result if the winning candidate matches this album */
  onlyUpdateIfAlbumMatches?: string;
  /** When true, query multiple sources to collect richer candidate choices for manual review */
  collectAllCandidates?: boolean;
  /** Internal flag when invoked inside scrapeBatchTracks so we don't nest task records */
  partOfBatch?: boolean;
  /** Parent batch task ID so per-track detailed logs are recorded under the batch task */
  parentTaskId?: string;
  /** Optional AI debug metadata passed from batch AI resolution */
  aiDebug?: TaskLogAiDebug;
  /** When true, skip reading/writing album-level source affinity (for mixed/compilation folders) */
  skipAlbumAffinity?: boolean;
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
  const albumPreferred = options.skipAlbumAffinity
    ? null
    : db.getAlbumPreferredSource(track.albumGroupKey);
  const baseEnabledSources = resolveOrderedSources(
    settings,
    albumPreferred,
    options.preferredSource
  );

  if (baseEnabledSources.length === 0) {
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
    const hasOverride = Boolean(
      options.queryOverride &&
        (options.queryOverride.title?.trim() ||
          options.queryOverride.artist?.trim() ||
          options.queryOverride.album?.trim())
    );
    const effectiveMeta = resolveEffectiveQueryMeta(
      track.relativePath,
      track.fileName,
      track.originalMeta
    );
    const baseArtist = hasOverride
      ? options.queryOverride?.artist?.trim() || undefined
      : effectiveMeta.artist;
    const artistAliases = await resolveDynamicArtistAliases(baseArtist);
    const query: ScrapeQuery = hasOverride
      ? {
          title:
            options.queryOverride?.title?.trim() ||
            effectiveMeta.title,
          artist: baseArtist,
          artistAliases,
          album: options.queryOverride?.album?.trim() || undefined,
          duration: track.originalMeta.duration,
          searchWithAlbum: options.searchWithAlbum,
        }
      : {
          title: effectiveMeta.title,
          artist: baseArtist,
          artistAliases,
          album: effectiveMeta.album,
          duration: track.originalMeta.duration,
          searchWithAlbum: options.searchWithAlbum,
        };

    const allCandidates: ScrapeCandidate[] = [];
    const seenCandidateIds = new Set<string>();
    const triedSources: TaskLogSourceAttempt[] = [];
    const errors: string[] = [];
    let aiDebug: TaskLogAiDebug | undefined = options.aiDebug;

    // If single-track AI 'always' mode is enabled, resolve query via AI first
    if (
      !options.partOfBatch &&
      settings.ai?.enabled &&
      settings.ai.mode === 'always' &&
      settings.ai.apiKey
    ) {
      const folderHint = path.posix.dirname(track.relativePath.replace(/\\/g, '/'));
      const trackForAi: TrackRecord = hasOverride
        ? {
            ...track,
            originalMeta: {
              ...track.originalMeta,
              title: query.title,
              artist: query.artist ?? track.originalMeta.artist,
              album: query.album ?? track.originalMeta.album,
            },
          }
        : track;
      const aiOutcome = await resolveTracksWithAi(
        settings.ai,
        [trackForAi],
        folderHint === '.' ? undefined : folderHint
      );
      const hint = aiOutcome.result?.tracks[0];
      aiDebug = {
        used: true,
        mode: settings.ai.mode,
        ...aiOutcome.debug,
        parsedQuery: hint
          ? {
              title: hint.title,
              artist: hint.artist || aiOutcome.result?.artist,
              album: hint.album || aiOutcome.result?.album,
            }
          : undefined,
      };
      if (hint) {
        query.title = hint.title || query.title;
        if (hint.artist) query.artist = hint.artist;
        if (hint.album) query.album = hint.album;
      }
    }

    const appendScoredResults = (
      sourceId: ScraperSourceId,
      results: ScrapeCandidate[]
    ): { topScore: number | undefined; bestCand: ScrapeCandidate | undefined } => {
      let topScore: number | undefined;
      let bestCand: ScrapeCandidate | undefined;
      for (const cand of results) {
        const isAlbumAffinity =
          albumPreferred === sourceId &&
          cand.score >= 65;
        const adjustedScore = isAlbumAffinity
          ? Math.min(100, cand.score + 6)
          : cand.score;

        const scored: ScrapeCandidate = {
          ...cand,
          score: adjustedScore,
          matchReason: isAlbumAffinity
            ? `${cand.matchReason} · 同专辑源优先`
            : cand.matchReason,
        };

        if (topScore === undefined || adjustedScore > topScore) {
          topScore = adjustedScore;
          bestCand = scored;
        }

        if (!seenCandidateIds.has(scored.id)) {
          seenCandidateIds.add(scored.id);
          allCandidates.push(scored);
        }
      }
      return { topScore, bestCand };
    };

    const isChineseTrack = hasCjkText(
      query.title,
      query.artist,
      query.album,
      ...(query.artistAliases || [])
    );
    const sources = resolveOrderedSources(
      settings,
      albumPreferred,
      options.preferredSource,
      isChineseTrack
    );
    const primaryLangSources = isChineseTrack ? CJK_SOURCES : INTL_SOURCES;

    for (let sIdx = 0; sIdx < sources.length; sIdx++) {
      const sourceId = sources[sIdx];
      // Language-tier gate: if we already found a good match in the preferred language sources
      // (Chinese songs -> CJK sources; foreign songs -> international sources), don't query the other tier.
      if (
        !options.collectAllCandidates &&
        !options.preferredSource &&
        !primaryLangSources.has(sourceId)
      ) {
        const hasPrimaryMatch = allCandidates.some(
          (c) =>
            primaryLangSources.has(c.sourceId) &&
            c.score >= 70 &&
            (!query.album || !c.album || isAlbumMatch(query.album, c.album))
        );
        if (hasPrimaryMatch) {
          break;
        }
      }

      const provider = PROVIDERS[sourceId];
      if (!provider) continue;
      const sourceName = getSourceDisplayName(sourceId);

      try {
        const results = await provider.search(query, {
          discogsToken: settings.discogsToken,
        });

        const { topScore, bestCand } = appendScoredResults(sourceId, results);

        triedSources.push({
          sourceId,
          sourceName,
          hits: results.length,
          topScore,
        });

        const albumOk =
          !query.album || !bestCand?.album || isAlbumMatch(query.album, bestCand.album);
        if (!options.collectAllCandidates && bestCand && bestCand.score >= 82 && albumOk) {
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

    // Dynamic artist alias fallback: if artist is Latin and we resolved CJK aliases
    // (e.g. "Alan Tam" -> "谭咏麟") but didn't get a strong match yet, retry top 2 sources.
    if (
      artistAliases.length > 0 &&
      !allCandidates.some((c) => c.score >= 78)
    ) {
      const aliasQuery: ScrapeQuery = { ...query, artist: artistAliases[0] };
      for (const sourceId of sources.slice(0, 2)) {
        const provider = PROVIDERS[sourceId];
        if (!provider) continue;
        try {
          const results = await provider.search(aliasQuery, {
            discogsToken: settings.discogsToken,
          });
          appendScoredResults(sourceId, results);
        } catch {
          // Best-effort fallback
        }
      }
    }

    // Targeted album fallback: if query.album is known but no candidate matched that album,
    // retry top 2 sources with album included in the search keyword.
    if (
      query.album &&
      !query.searchWithAlbum &&
      !allCandidates.some((c) => isAlbumMatch(query.album, c.album))
    ) {
      const albumQuery: ScrapeQuery = { ...query, searchWithAlbum: true };
      for (const sourceId of sources.slice(0, 2)) {
        const provider = PROVIDERS[sourceId];
        if (!provider) continue;
        try {
          const results = await provider.search(albumQuery, {
            discogsToken: settings.discogsToken,
          });
          appendScoredResults(sourceId, results);
          if (allCandidates.some((c) => isAlbumMatch(query.album, c.album))) {
            break;
          }
        } catch {
          // Best-effort fallback; ignore transient errors
        }
      }
    }

    // If query.album was set (e.g. from folder name) and yielded no decent match,
    // retry top 2 sources without album restriction so bonus/extra tracks in mixed folders
    // can match their true original album.
    if (
      query.album &&
      !options.onlyUpdateIfAlbumMatches &&
      !allCandidates.some((c) => c.score >= 60)
    ) {
      const noAlbumQuery: ScrapeQuery = { ...query, album: undefined, searchWithAlbum: false };
      for (const sourceId of sources.slice(0, 2)) {
        const provider = PROVIDERS[sourceId];
        if (!provider) continue;
        try {
          const results = await provider.search(noAlbumQuery, {
            discogsToken: settings.discogsToken,
          });
          appendScoredResults(sourceId, results);
        } catch {
          // Best-effort fallback
        }
      }
    }

    // AI fallback for single-track scraping when normal search failed or scored low
    if (
      !options.partOfBatch &&
      settings.ai?.enabled &&
      settings.ai.mode === 'fallback' &&
      settings.ai.apiKey &&
      !allCandidates.some((c) => c.score >= 75)
    ) {
      const folderHint = path.posix.dirname(track.relativePath.replace(/\\/g, '/'));
      const trackForAi: TrackRecord = hasOverride
        ? {
            ...track,
            originalMeta: {
              ...track.originalMeta,
              title: query.title,
              artist: query.artist ?? track.originalMeta.artist,
              album: query.album ?? track.originalMeta.album,
            },
          }
        : track;
      const aiOutcome = await resolveTracksWithAi(
        settings.ai,
        [trackForAi],
        folderHint === '.' ? undefined : folderHint
      );
      const hint = aiOutcome.result?.tracks[0];
      aiDebug = {
        used: true,
        mode: settings.ai.mode,
        ...aiOutcome.debug,
        parsedQuery: hint
          ? {
              title: hint.title,
              artist: hint.artist || aiOutcome.result?.artist,
              album: hint.album || aiOutcome.result?.album,
            }
          : undefined,
      };
      if (hint) {
        const aiQuery: ScrapeQuery = {
          title: hint.title,
          artist: hint.artist || query.artist,
          album: hint.album || query.album,
          duration: query.duration,
          searchWithAlbum: Boolean(hint.album || query.album),
        };
        for (const sourceId of sources.slice(0, 3)) {
          const provider = PROVIDERS[sourceId];
          if (!provider) continue;
          try {
            const results = await provider.search(aiQuery, {
              discogsToken: settings.discogsToken,
            });
            appendScoredResults(sourceId, results);
          } catch {
            // Best-effort AI fallback
          }
        }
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
    if (
      options.onlyUpdateIfAlbumMatches &&
      (!best || !isAlbumMatch(options.onlyUpdateIfAlbumMatches, best.album))
    ) {
      return track;
    }
    const MIN_ACCEPTABLE_SCORE = 55;
    if (!best || best.score < MIN_ACCEPTABLE_SCORE) {
      const errMsg = best
        ? `未找到高匹配度结果（最高仅 ${best.score} 分：${best.title}，低于 ${MIN_ACCEPTABLE_SCORE} 分阈值）`
        : errors.length > 0
          ? `所有刮削源均未匹配 (${errors.slice(0, 2).join('; ')})`
          : '未找到匹配的元数据结果';
      const keptCandidates = allCandidates.slice(0, 15);
      const updated = db.updateTrackScrapeResult(track.id, {
        status: track.status === 'organized' ? 'organized' : 'pending_scrape',
        scrapedMeta: track.scrapedMeta,
        matchedSource: track.matchedSource,
        candidates: keptCandidates,
        lastError: errMsg,
      });

      if (logTaskId) {
        db.appendTaskLogEntry(logTaskId, {
          trackId: track.id,
          fileName: track.fileName,
          status: 'failed',
          triedSources,
          aiDebug,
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

    if (track.albumGroupKey && !options.skipAlbumAffinity) {
      db.setAlbumPreferredSource(track.albumGroupKey, best.sourceId);
    }

    // Enrich lyrics if enabled and not yet present on the winning candidate
    const primarySourceName = getSourceDisplayName(best.sourceId);
    let lyricsSourceName: string | undefined = best.lyrics?.trim()
      ? primarySourceName
      : undefined;

    if (settings.scrapeFields.lyrics && !best.lyrics) {
      const resolved = await resolveLyricsWithSource(best, allCandidates);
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
        aiDebug,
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
  if (track.albumGroupKey) {
    db.setAlbumPreferredSource(track.albumGroupKey, candidate.sourceId);
  }

  if (settings.scrapeFields.lyrics && !candidate.lyrics) {
    const resolved = await resolveLyricsWithSource(candidate, track.candidates || []);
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
  const rawTargets = trackIds?.length
    ? trackIds
        .map((id) => db.getTrackById(id))
        .filter((t): t is TrackRecord => Boolean(t))
    : db.listTracks({ status: 'pending_scrape' });

  const targets = rawTargets.filter((t) => !activeTasks.isTrackBusy(t.id));
  if (targets.length === 0) {
    return { total: 0, succeeded: 0, failed: 0 };
  }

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
  const batchSettings = db.getSettings();
  const aiPreHints = new Map<string, { title: string; artist?: string; album?: string }>();
  const aiPreDebugs = new Map<string, TaskLogAiDebug>();
  const preAlignedTrackIds = new Set<string>();

  const applyAlignedMatchToGroup = async (
    groupTracks: TrackRecord[],
    aligned: NonNullable<Awaited<ReturnType<typeof findBestAlbumTracklistMatch>>>
  ) => {
    const sourceName = getSourceDisplayName(aligned.release.sourceId);

    for (const t of groupTracks) {
      const cand = aligned.matches.get(t.id);
      if (!cand) continue;

      const mergedCandidates = [
        cand,
        ...t.candidates.filter((c) => c.id !== cand.id),
      ].slice(0, 15);
      db.updateTrackScrapeResult(t.id, {
        status: t.status,
        scrapedMeta: t.scrapedMeta,
        matchedSource: t.matchedSource,
        candidates: mergedCandidates,
        lastError: null,
      });
      const updated = await applyTrackCandidate(db, t.id, cand.id);
      preAlignedTrackIds.add(t.id);
      succeeded++;
      db.appendTaskLogEntry(task.id, {
        trackId: updated.id,
        fileName: updated.fileName,
        status: 'succeeded',
        sourceId: aligned.release.sourceId,
        sourceName,
        matchScore: cand.score,
        aiDebug: aiPreDebugs.get(t.id),
        fields: updated.scrapedMeta
          ? buildScrapedFieldDetails(
              cand,
              updated.scrapedMeta,
              batchSettings.scrapeFields,
              sourceName
            )
          : undefined,
        message: `整专匹配: ${sourceName} · ${aligned.release.albumTitle} (${cand.score}分)`,
      });
    }
  };

  try {
    const folderGroups = new Map<string, TrackRecord[]>();
    for (const t of targets) {
      const key = getBatchAlbumGroupKey(t);
      const list = folderGroups.get(key) || [];
      list.push(t);
      folderGroups.set(key, list);
    }

    const mixedFolderKeys = new Set<string>();
    for (const [groupKey, groupTracks] of folderGroups.entries()) {
      if (isMixedOrCompilationFolder(groupTracks)) {
        mixedFolderKeys.add(groupKey);
      }
    }

    // If AI 'always' mode is enabled, resolve each folder group once before scraping
    if (batchSettings.ai?.enabled && batchSettings.ai.mode === 'always' && batchSettings.ai.apiKey) {
      for (const groupTracks of folderGroups.values()) {
        const dir = path.posix.dirname(groupTracks[0].relativePath.replace(/\\/g, '/'));
        const aiOutcome = await resolveTracksWithAi(
          batchSettings.ai,
          groupTracks,
          dir === '.' ? undefined : dir
        );
        const matchedIndices = new Map<number, { title: string; artist?: string; album?: string }>();
        if (aiOutcome.result) {
          for (const item of aiOutcome.result.tracks) {
            matchedIndices.set(item.index, {
              title: item.title,
              artist: item.artist || aiOutcome.result.artist,
              album: item.album || aiOutcome.result.album,
            });
          }
        }
        for (let idx = 0; idx < groupTracks.length; idx++) {
          const target = groupTracks[idx];
          const parsedQuery = matchedIndices.get(idx);
          if (parsedQuery) {
            aiPreHints.set(target.id, parsedQuery);
          }
          aiPreDebugs.set(target.id, {
            used: true,
            mode: batchSettings.ai.mode,
            ...aiOutcome.debug,
            parsedQuery,
          });
        }
      }
    }

    // Phase 1 (Whole-Album-First): only pre-align folders whose tracks mostly lack real titles
    // (e.g. "Track01", "AudioTrack 02"). Normal albums are scraped track-by-track so every track
    // follows the exact same source priority and retains full multi-source candidates.
    for (const [groupKey, groupTracks] of folderGroups.entries()) {
      if (groupTracks.length < 2) continue;
      if (mixedFolderKeys.has(groupKey)) continue;
      const placeholderCount = groupTracks.filter((t) =>
        isPlaceholderTitle(t.originalMeta.title)
      ).length;
      if (placeholderCount < Math.ceil(groupTracks.length * 0.5)) continue;

      const first = groupTracks[0];
      const firstHint = aiPreHints.get(first.id);
      const firstEffective = resolveEffectiveQueryMeta(
        first.relativePath,
        first.fileName,
        first.originalMeta
      );
      const expectedAlbum = firstHint?.album?.trim() || firstEffective.album;
      if (!expectedAlbum) continue;

      const rawOrigAlbumArtist = first.originalMeta.albumArtist?.trim();
      const rawArtist =
        firstHint?.artist?.trim() ||
        (!isPlaceholderArtist(rawOrigAlbumArtist) ? rawOrigAlbumArtist : undefined) ||
        firstEffective.artist;
      const expectedArtists: string[] = [];
      if (rawArtist) {
        expectedArtists.push(rawArtist);
        const aliases = await resolveDynamicArtistAliases(rawArtist);
        expectedArtists.push(...aliases);
      }

      const isChineseAlbum = hasCjkText(expectedAlbum, ...expectedArtists);
      const albumSources = resolveOrderedSources(
        batchSettings,
        null,
        undefined,
        isChineseAlbum
      );
      const aligned = await findBestAlbumTracklistMatch(
        groupTracks,
        expectedAlbum,
        expectedArtists,
        albumSources
      );
      if (aligned && aligned.matches.size >= Math.max(2, Math.ceil(groupTracks.length * 0.65))) {
        await applyAlignedMatchToGroup(groupTracks, aligned);
      }
    }

    // Scrape each track independently so every track matches its own true album,
    // cover, year, and trackNumber even if multiple albums or bonus tracks share a folder.
    for (let i = 0; i < targets.length; i++) {
      const track = targets[i];
      if (preAlignedTrackIds.has(track.id)) {
        const msg = `整专对齐 (${i + 1}/${targets.length}): ${track.fileName}`;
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
        continue;
      }
      try {
        const preHint = aiPreHints.get(track.id);
        const updated = await scrapeSingleTrack(db, track.id, {
          partOfBatch: true,
          parentTaskId: task.id,
          skipAlbumAffinity: true,
          queryOverride: preHint,
          searchWithAlbum: Boolean(preHint?.album),
          aiDebug: aiPreDebugs.get(track.id),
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

    // AI fallback for tracks that failed to match during per-track scraping
    if (
      batchSettings.ai?.enabled &&
      batchSettings.ai.mode === 'fallback' &&
      batchSettings.ai.apiKey
    ) {
      for (const groupTracks of folderGroups.values()) {
        const refreshedGroup = groupTracks.map((t) => db.getTrackById(t.id) || t);
        const unmatched = refreshedGroup.filter((t) => !t.matchedSource);
        if (unmatched.length === 0) continue;

        const dir = path.posix.dirname(groupTracks[0].relativePath.replace(/\\/g, '/'));
        const aiOutcome = await resolveTracksWithAi(
          batchSettings.ai,
          unmatched,
          dir === '.' ? undefined : dir
        );
        if (aiOutcome.result) {
          for (const item of aiOutcome.result.tracks) {
            const target = unmatched[item.index];
            if (!target) continue;
            const parsedQuery = {
              title: item.title,
              artist: item.artist || aiOutcome.result.artist,
              album: item.album || aiOutcome.result.album,
            };
            const retried = await scrapeSingleTrack(db, target.id, {
              partOfBatch: true,
              parentTaskId: task.id,
              skipAlbumAffinity: true,
              queryOverride: parsedQuery,
              searchWithAlbum: Boolean(parsedQuery.album),
              aiDebug: {
                used: true,
                mode: batchSettings.ai.mode,
                ...aiOutcome.debug,
                parsedQuery,
              },
            });
            if (retried.matchedSource) {
              succeeded++;
              failed = Math.max(0, failed - 1);
            }
          }
        }
      }
    }

    // Same-album edition unification: if multiple tracks in this batch matched variant
    // editions of the SAME album (e.g. "风继续吹 (1983)", "Leslie(风继续吹) (1988)", and
    // Kugou "风继续吹" without year), unify them to the cleanest canonical edition without
    // ever touching tracks that belong to a different album (like "张国荣的一片痴").
    const refreshedAll = targets
      .map((t) => db.getTrackById(t.id) || t)
      .filter((t) => Boolean(t.scrapedMeta?.album?.trim()));

    const editionClusters: TrackRecord[][] = [];
    for (const t of refreshedAll) {
      const tAlb = t.scrapedMeta!.album!.trim();
      const tArt = (t.scrapedMeta!.albumArtist || t.scrapedMeta!.artist || '').trim();
      let placed = false;
      for (const cluster of editionClusters) {
        const rep = cluster[0];
        const repAlb = rep.scrapedMeta!.album!.trim();
        const repArt = (rep.scrapedMeta!.albumArtist || rep.scrapedMeta!.artist || '').trim();
        const albMatch =
          normalizeText(tAlb) === normalizeText(repAlb) ||
          bilingualSimilarity(tAlb, repAlb) >= 0.85;
        const artMatch = !tArt || !repArt || bilingualSimilarity(tArt, repArt) >= 0.6;
        if (albMatch && artMatch) {
          cluster.push(t);
          placed = true;
          break;
        }
      }
      if (!placed) {
        editionClusters.push([t]);
      }
    }

    for (const cluster of editionClusters) {
      if (cluster.length < 2) continue;

      const scoreEditionRep = (t: TrackRecord): number => {
        const alb = t.scrapedMeta?.album?.trim() || '';
        const topCand = t.candidates[0];
        let s = 0;
        if (topCand?.year) s += 40; // Prefer tracks whose scraper actually returned a release year
        if (t.scrapedMeta?.year) s += 15;
        if (t.scrapedMeta?.coverUrl) s += 20;
        if (t.scrapedMeta?.albumArtist) s += 10;
        // Prefer clean album titles without extra prefix/parentheses like "Leslie(风继续吹)"
        if (!/[()（）[\]【】]/.test(alb)) s += 25;
        s -= Math.min(20, alb.length * 0.2);
        return s;
      };

      const canonical = [...cluster].sort((a, b) => scoreEditionRep(b) - scoreEditionRep(a))[0];
      const canonicalAlbum = canonical.scrapedMeta?.album;
      const canonicalArtist = canonical.scrapedMeta?.albumArtist || canonical.scrapedMeta?.artist;
      const canonicalYear = canonical.scrapedMeta?.year;
      const canonicalCoverUrl = canonical.scrapedMeta?.coverUrl;

      for (const t of cluster) {
        if (!t.scrapedMeta) continue;
        const nextMeta: TrackMetadata = {
          ...t.scrapedMeta,
          album: canonicalAlbum || t.scrapedMeta.album,
          albumArtist: canonicalArtist || t.scrapedMeta.albumArtist,
          year: canonicalYear ?? t.scrapedMeta.year,
          coverUrl: canonicalCoverUrl || t.scrapedMeta.coverUrl,
        };
        if (
          nextMeta.album !== t.scrapedMeta.album ||
          nextMeta.albumArtist !== t.scrapedMeta.albumArtist ||
          nextMeta.year !== t.scrapedMeta.year ||
          nextMeta.coverUrl !== t.scrapedMeta.coverUrl
        ) {
          db.updateTrackScrapeResult(t.id, {
            status: t.status,
            scrapedMeta: nextMeta,
            matchedSource: t.matchedSource,
            candidates: t.candidates,
            lastError: t.lastError,
          });
        }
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
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err);
    const summary = `批量刮削失败: ${message}`;
    db.finishTaskHistory(task.id, {
      status: 'failed',
      summary,
      processed: succeeded + failed,
      succeeded,
      failed,
    });
    eventHub.emitProgress({
      taskId: task.id,
      type: 'scrape',
      scope: 'batch',
      phase: 'failed',
      current: succeeded + failed,
      total: targets.length,
      message: summary,
    });
    throw err;
  } finally {
    activeTasks.finish(task.id);
  }
}
