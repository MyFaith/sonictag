import crypto from 'node:crypto';
import path from 'node:path';
import {
  renderPathTemplate,
  SCRAPER_SOURCE_MAP,
  type AiAuditFieldCheck,
  type AiAuditResult,
  type AppSettings,
  type TrackMetadata,
  type TrackRecord,
} from '@sonictag/shared';
import type { AppDatabase } from '../db.js';
import { activeTasks } from './activeTasks.js';
import { callAiModel, extractJsonObject } from './ai.js';
import { toSimplified } from './scraper/chinese.js';
import { eventHub } from './events.js';
import { downloadCoverBuffer } from './tagger.js';

const LRC_HEADER_RE =
  /^\[(?:ti|ar|al|by|offset|re|ve|id|hash|sign|qq|total|language|kana|tool):[^\]]*\]$/i;
const LRC_TIME_RE = /\[\d{1,3}:\d{2}(?:\.\d{1,3})?\]/g;

export function extractLyricsSnippet(raw?: string, maxLines = 6, maxChars = 220): string {
  if (!raw?.trim()) return '';
  const lines: string[] = [];
  for (const line of raw.split(/\r?\n/)) {
    const trimmed = line.trim();
    if (!trimmed || LRC_HEADER_RE.test(trimmed)) continue;
    const text = trimmed.replace(LRC_TIME_RE, '').trim();
    if (!text) continue;
    lines.push(text);
    if (lines.length >= maxLines) break;
  }
  const joined = lines.join(' / ');
  return joined.length > maxChars ? `${joined.slice(0, maxChars)}…` : joined;
}

export function resolveTargetDisplayPath(
  track: TrackRecord,
  settings: AppSettings
): string {
  if (track.targetPath) {
    if (settings.targetDir) {
      const resolvedRoot = path.resolve(settings.targetDir);
      const resolvedTarget = path.resolve(track.targetPath);
      if (resolvedTarget.startsWith(resolvedRoot + path.sep)) {
        return path.relative(resolvedRoot, resolvedTarget).split(path.sep).join('/');
      }
    }
    return track.targetPath;
  }

  const effectiveMeta: TrackMetadata = {
    ...track.originalMeta,
    ...(track.scrapedMeta || {}),
  };
  return renderPathTemplate(settings.pathTemplate, effectiveMeta, track.ext).relativePath;
}

const TAG_COMPARE_KEYS = [
  'title',
  'artist',
  'albumArtist',
  'album',
  'year',
  'trackNumber',
  'discNumber',
  'genre',
] as const;

export function computeChangedTagFields(
  track: TrackRecord,
  settings: AppSettings
): string[] {
  const effectiveMeta: TrackMetadata = {
    ...track.originalMeta,
    ...(track.scrapedMeta || {}),
  };
  const norm = (val: unknown): string => {
    if (val === undefined || val === null || val === '') return '';
    const str = String(val).trim();
    return settings.convertTraditionalToSimplified ? toSimplified(str) || str : str;
  };
  const changed: string[] = [];
  for (const key of TAG_COMPARE_KEYS) {
    if (norm(track.originalMeta[key]) !== norm(effectiveMeta[key])) {
      changed.push(key);
    }
  }
  return changed;
}

export function computeTrackAuditSnapshotHash(
  track: TrackRecord,
  settings: AppSettings
): string {
  const effectiveMeta: TrackMetadata = {
    ...track.originalMeta,
    ...(track.scrapedMeta || {}),
  };
  const payload = {
    relativePath: track.relativePath,
    targetDisplayPath: resolveTargetDisplayPath(track, settings),
    matchedSource: track.matchedSource,
    original: {
      title: track.originalMeta.title,
      artist: track.originalMeta.artist,
      albumArtist: track.originalMeta.albumArtist,
      album: track.originalMeta.album,
      year: track.originalMeta.year,
      trackNumber: track.originalMeta.trackNumber,
      discNumber: track.originalMeta.discNumber,
      genre: track.originalMeta.genre,
      hasEmbeddedCover: track.originalMeta.hasEmbeddedCover,
      lyricsLen: track.originalMeta.lyrics?.length || 0,
    },
    target: {
      title: effectiveMeta.title,
      artist: effectiveMeta.artist,
      albumArtist: effectiveMeta.albumArtist,
      album: effectiveMeta.album,
      year: effectiveMeta.year,
      trackNumber: effectiveMeta.trackNumber,
      discNumber: effectiveMeta.discNumber,
      genre: effectiveMeta.genre,
      coverUrl: effectiveMeta.coverUrl,
      lyricsHead: extractLyricsSnippet(effectiveMeta.lyrics, 4, 140),
    },
  };
  return crypto.createHash('sha256').update(JSON.stringify(payload)).digest('hex').slice(0, 16);
}

const AUDIT_FIELD_LABELS: Record<AiAuditFieldCheck['field'], string> = {
  fileName: '文件名/路径',
  title: '歌曲标题',
  artist: '艺术家',
  albumArtist: '专辑艺术家',
  album: '专辑名',
  year: '发行年份',
  trackNumber: '音轨号',
  discNumber: '碟片号',
  genre: '流派',
  cover: '专辑封面',
  lyrics: '歌词内容',
};

const VALID_FIELDS = new Set<AiAuditFieldCheck['field']>(
  Object.keys(AUDIT_FIELD_LABELS) as AiAuditFieldCheck['field'][]
);

function normalizeChecks(rawChecks: unknown): AiAuditFieldCheck[] {
  const byField = new Map<AiAuditFieldCheck['field'], AiAuditFieldCheck>();
  if (Array.isArray(rawChecks)) {
    for (const item of rawChecks) {
      if (!item || typeof item !== 'object') continue;
      const obj = item as Record<string, unknown>;
      const field = obj.field as AiAuditFieldCheck['field'];
      if (!VALID_FIELDS.has(field) || field === 'fileName') continue;
      const status: AiAuditFieldCheck['status'] =
        obj.status === 'error' || obj.status === 'warn' ? obj.status : 'ok';
      const detail =
        typeof obj.detail === 'string' && obj.detail.trim()
          ? obj.detail.trim()
          : status === 'ok'
            ? '一致'
            : '存在差异';
      byField.set(field, {
        field,
        label: AUDIT_FIELD_LABELS[field],
        status,
        detail,
      });
    }
  }
  return Array.from(byField.values());
}

function assertAiReady(settings: AppSettings): void {
  if (!settings.ai?.enabled || !settings.ai.apiKey?.trim() || !settings.ai.model?.trim()) {
    throw new Error('请先在系统设置 → AI 配置中启用并填写完整的 AI 接口配置');
  }
}

export async function auditSingleTrack(
  db: AppDatabase,
  trackId: string
): Promise<TrackRecord> {
  const settings = db.getSettings();
  assertAiReady(settings);

  const track = db.getTrackById(trackId);
  if (!track) {
    throw new Error(`未找到音轨: ${trackId}`);
  }

  const effectiveMeta: TrackMetadata = {
    ...track.originalMeta,
    ...(track.scrapedMeta || {}),
  };
  const targetDisplayPath = resolveTargetDisplayPath(track, settings);
  const snapshotHash = computeTrackAuditSnapshotHash(track, settings);

  // Probe cover accessibility and check album-level cover consistency
  const targetCoverUrl = effectiveMeta.coverUrl?.trim();
  let coverAccessible: boolean | null = null;
  if (targetCoverUrl) {
    const buf = await downloadCoverBuffer(targetCoverUrl);
    coverAccessible = Boolean(buf && buf.length > 256);
  }
  const albumMajorityCover = track.albumGroupKey
    ? db.getMajorityCoverUrlForAlbumGroup(track.albumGroupKey)
    : null;
  const coverMatchesAlbumConsensus =
    !albumMajorityCover || !targetCoverUrl ? null : targetCoverUrl === albumMajorityCover;

  // Check if another track in the same album folder & disc shares the exact same target trackNumber
  let duplicateTrackNumberInAlbum = false;
  if (track.albumGroupKey && effectiveMeta.trackNumber) {
    const siblings = db
      .listTracks()
      .filter((s) => s.albumGroupKey === track.albumGroupKey && s.id !== track.id);
    const targetDisc = effectiveMeta.discNumber || 1;
    duplicateTrackNumberInAlbum = siblings.some((s) => {
      const sm = { ...s.originalMeta, ...(s.scrapedMeta || {}) };
      return (
        sm.trackNumber === effectiveMeta.trackNumber &&
        (sm.discNumber || 1) === targetDisc
      );
    });
  }

  const sourceName = track.matchedSource
    ? SCRAPER_SOURCE_MAP[track.matchedSource]?.name || track.matchedSource
    : '未刮削';

  const origLyricsSnippet = extractLyricsSnippet(track.originalMeta.lyrics);
  const targetLyricsSnippet = extractLyricsSnippet(effectiveMeta.lyrics);

  const systemPrompt = [
    '你是一个严谨且简洁的音乐曲库质检专家。请核对单首音乐的「整理前原始信息」与「刮削/整理后信息」（含全部标签、封面与歌词），给出准确率百分比（0-100）。',
    '重要判定规则：',
    '1. 属于「合理规范化/平台版本正常差异」的改动，对应字段 check 的 status 必须标为 "ok"，不要扣分，也不要写入 issues：',
    '   - 文件名与目录路径变动（original.fileName / relativePath 与 target.targetRelativePath 不同）是整理按模板重命名的必然行为，不属于核对差异项，绝不扣分、绝不写入 issues；原文件名仅用于辅助识别这首歌原本是什么曲目；',
    '   - 简繁转换（軌跡→轨迹）、外文+中文归一化（Jay Chou (周杰倫)→周杰伦）、补充原本缺失的专辑艺人（—→陶喆）、流派英文转中文（Pop→国语流行乐）、纯音乐/钢琴版/伴奏版没有歌词；',
    '   - 纯音轨号顺延差异：只要歌名、歌手、专辑与歌词匹配准确，且同碟没有重号冲突（duplicateTrackNumberInAlbum 为 false），因数字流媒体版本多/少前奏或加曲导致的音轨号顺延（如 11→12、13→14）属于正常现象，trackNumber 标为 "ok"（可注明"流媒体曲序差异"），不要扣分也不要写入 issues；',
    '   - 同专辑年份微差：若原本无年份现已补全，或专辑名实质一致仅因实体版/数字再版/跨年发行导致年份不同（如 1992 原版 vs 2002 重制版），year 标为 "ok"，不要扣分。',
    '2. 只有存在「真实异常或需人工确认的问题」时，才标为 "warn" 或 "error" 并写入 issues：',
    '   - 歌名或歌手错误匹配成另一首歌；',
    '   - 误匹配到精选集/其他专辑：原曲目属于特定原版专辑，但整理后专辑名和年份变成了精选集、合辑或演唱会版（如「精选」「Greatest Hits」「Live」），应在 album 或 year 标为 "warn" 提示建议换回原版；',
    '   - 版本明显冲突（如原文件为伴奏/Karaoke/Live/钢琴版，整理后变成普通人声版，或标题出现重复后缀如「(钢琴版) [钢琴版]」）；',
    '   - 同碟片内音轨号重复冲突（duplicateTrackNumberInAlbum 为 true）、碟号（discNumber）错位（如 CD2 变成 CD1），或发行年份明显错误；',
    '   - 封面缺失、链接失效（coverAccessible=false）或与同专辑封面不一致（coverMatchesAlbumConsensus=false）；',
    '   - 普通人声歌曲缺少歌词，或歌词正文与歌名明显不符（如歌名为《轨迹》却出现《彩虹》歌词）。',
    '3. 输出务必精炼：summary 用 1 句话概括结论；issues 只列真正的问题（每条不超过 20 字，无问题则为空数组 []）；checks 中 detail 控制在 15 字以内。',
    '4. 必须严格输出合法 JSON（不要 markdown 说明文字）：',
    '{"accuracy":95,"verdict":"高度准确","summary":"1句话中文总结","checks":[{"field":"title","status":"ok|warn|error","detail":"简短说明"},{"field":"artist","status":"ok|warn|error","detail":"..."},{"field":"albumArtist","status":"ok|warn|error","detail":"..."},{"field":"album","status":"ok|warn|error","detail":"..."},{"field":"year","status":"ok|warn|error","detail":"..."},{"field":"trackNumber","status":"ok|warn|error","detail":"..."},{"field":"discNumber","status":"ok|warn|error","detail":"..."},{"field":"genre","status":"ok|warn|error","detail":"..."},{"field":"cover","status":"ok|warn|error","detail":"..."},{"field":"lyrics","status":"ok|warn|error","detail":"..."}],"issues":["简短问题点"]}',
  ].join('\n');

  const comparisonPayload = {
    status: track.status,
    matchedSource: sourceName,
    convertTraditionalToSimplified: settings.convertTraditionalToSimplified,
    original: {
      relativePath: track.relativePath,
      fileName: track.fileName,
      title: track.originalMeta.title || null,
      artist: track.originalMeta.artist || null,
      albumArtist: track.originalMeta.albumArtist || null,
      album: track.originalMeta.album || null,
      year: track.originalMeta.year || null,
      trackNumber: track.originalMeta.trackNumber || null,
      discNumber: track.originalMeta.discNumber || null,
      genre: track.originalMeta.genre || null,
      durationSec: track.originalMeta.duration || null,
      hasEmbeddedCover: Boolean(track.originalMeta.hasEmbeddedCover || track.originalMeta.coverUrl),
      hasLyrics: Boolean(track.originalMeta.lyrics?.trim()),
      lyricsPreview: origLyricsSnippet || null,
    },
    target: {
      targetRelativePath: targetDisplayPath,
      title: effectiveMeta.title || null,
      artist: effectiveMeta.artist || null,
      albumArtist: effectiveMeta.albumArtist || null,
      album: effectiveMeta.album || null,
      year: effectiveMeta.year || null,
      trackNumber: effectiveMeta.trackNumber || null,
      discNumber: effectiveMeta.discNumber || null,
      duplicateTrackNumberInAlbum,
      genre: effectiveMeta.genre || null,
      coverUrl: targetCoverUrl || null,
      coverAccessible,
      coverMatchesAlbumConsensus,
      hasLyrics: Boolean(effectiveMeta.lyrics?.trim()),
      isSyncedLyrics: Boolean(effectiveMeta.lyrics && /\[\d{2}:\d{2}/.test(effectiveMeta.lyrics)),
      lyricsPreview: targetLyricsSnippet || null,
    },
  };

  const userPrompt = `请核对以下歌曲的整理前后信息：\n${JSON.stringify(comparisonPayload, null, 2)}`;
  const raw = await callAiModel(settings.ai, systemPrompt, userPrompt, 35000);
  const parsed = extractJsonObject(raw) as Record<string, unknown>;

  const rawAccuracy = Number(parsed.accuracy);
  const accuracy = Number.isFinite(rawAccuracy)
    ? Math.max(0, Math.min(100, Math.round(rawAccuracy)))
    : 0;
  const verdict =
    typeof parsed.verdict === 'string' && parsed.verdict.trim()
      ? parsed.verdict.trim()
      : accuracy >= 90
        ? '高度准确'
        : accuracy >= 70
          ? '存在疑点'
          : '明显错配';
  const summary =
    typeof parsed.summary === 'string' && parsed.summary.trim()
      ? parsed.summary.trim()
      : '已完成 AI 核对';
  const checks = normalizeChecks(parsed.checks);
  const issues = Array.isArray(parsed.issues)
    ? parsed.issues
        .filter((x): x is string => typeof x === 'string' && Boolean(x.trim()))
        .map((x) => x.trim())
    : [];

  const auditResult: AiAuditResult = {
    accuracy,
    verdict,
    summary,
    checks,
    issues,
    coverAccessible,
    snapshotHash,
    model: settings.ai.model,
    checkedAt: new Date().toISOString(),
  };

  const updated = db.updateTrackAiAudit(track.id, auditResult);
  return updated!;
}

export interface BatchAuditResult {
  total: number;
  succeeded: number;
  failed: number;
}

export async function auditBatchTracks(
  db: AppDatabase,
  trackIds: string[]
): Promise<BatchAuditResult> {
  const settings = db.getSettings();
  assertAiReady(settings);

  const uniqueIds = Array.from(new Set(trackIds)).filter(Boolean);
  const targets = uniqueIds
    .map((id) => db.getTrackById(id))
    .filter((t): t is TrackRecord => Boolean(t) && !activeTasks.isTrackBusy(t!.id));

  if (targets.length === 0) {
    return { total: 0, succeeded: 0, failed: 0 };
  }

  const task = db.createTaskHistory('audit', `AI 核对 ${targets.length} 首音乐`);
  const startMsg = `开始 AI 核对 ${targets.length} 首音乐`;

  activeTasks.start({
    taskId: task.id,
    type: 'audit',
    scope: targets.length === 1 ? 'single' : 'batch',
    trackIds: targets.map((t) => t.id),
    current: 0,
    total: targets.length,
    message: startMsg,
  });

  eventHub.emitProgress({
    taskId: task.id,
    type: 'audit',
    scope: targets.length === 1 ? 'single' : 'batch',
    phase: 'started',
    current: 0,
    total: targets.length,
    trackIds: targets.map((t) => t.id),
    message: startMsg,
  });

  let succeeded = 0;
  let failed = 0;

  try {
    for (let i = 0; i < targets.length; i++) {
      const track = targets[i];
      try {
        const updated = await auditSingleTrack(db, track.id);
        succeeded++;
        const audit = updated.aiAudit;
        const msg = `AI 核对 (${i + 1}/${targets.length}): ${track.fileName} · 准确率 ${audit?.accuracy ?? '-'}%`;
        db.appendTaskLogEntry(task.id, {
          trackId: track.id,
          fileName: track.fileName,
          status: 'succeeded',
          matchScore: audit?.accuracy,
          message: audit ? `${audit.verdict} (${audit.accuracy}%): ${audit.summary}` : msg,
        });
        activeTasks.update(task.id, { current: i + 1, total: targets.length, message: msg });
        eventHub.emitProgress({
          taskId: task.id,
          type: 'audit',
          scope: targets.length === 1 ? 'single' : 'batch',
          phase: 'progress',
          current: i + 1,
          total: targets.length,
          trackId: track.id,
          message: msg,
        });
      } catch (err) {
        failed++;
        const errMsg = err instanceof Error ? err.message : String(err);
        const msg = `AI 核对失败 (${i + 1}/${targets.length}): ${track.fileName} - ${errMsg}`;
        db.appendTaskLogEntry(task.id, {
          trackId: track.id,
          fileName: track.fileName,
          status: 'failed',
          message: errMsg,
        });
        activeTasks.update(task.id, { current: i + 1, total: targets.length, message: msg });
        eventHub.emitProgress({
          taskId: task.id,
          type: 'audit',
          scope: targets.length === 1 ? 'single' : 'batch',
          phase: 'progress',
          current: i + 1,
          total: targets.length,
          trackId: track.id,
          message: msg,
        });
      }
    }

    const summary = `AI 核对完成：共 ${targets.length} 首，成功 ${succeeded} 首，失败 ${failed} 首`;
    db.finishTaskHistory(task.id, {
      status: failed > 0 && succeeded === 0 ? 'failed' : 'completed',
      summary,
      processed: targets.length,
      succeeded,
      failed,
    });
    eventHub.emitProgress({
      taskId: task.id,
      type: 'audit',
      scope: targets.length === 1 ? 'single' : 'batch',
      phase: 'completed',
      current: targets.length,
      total: targets.length,
      message: summary,
    });

    return { total: targets.length, succeeded, failed };
  } catch (err) {
    const errMsg = err instanceof Error ? err.message : String(err);
    const summary = `AI 核对失败: ${errMsg}`;
    db.finishTaskHistory(task.id, {
      status: 'failed',
      summary,
      processed: succeeded + failed,
      succeeded,
      failed,
    });
    eventHub.emitProgress({
      taskId: task.id,
      type: 'audit',
      scope: targets.length === 1 ? 'single' : 'batch',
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
