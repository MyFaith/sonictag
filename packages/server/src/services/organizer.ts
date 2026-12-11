import fs from 'node:fs/promises';
import { constants as fsConstants } from 'node:fs';
import { execFile } from 'node:child_process';
import { promisify } from 'node:util';
import path from 'node:path';
import {
  renderPathTemplate,
  type CueTrackInfo,
  type TrackMetadata,
  type TrackRecord,
} from '@sonictag/shared';

const execFileAsync = promisify(execFile);
import type { AppDatabase } from '../db.js';
import { eventHub } from './events.js';
import { activeTasks } from './activeTasks.js';
import {
  downloadCoverBuffer,
  writeEmbeddedTags,
  writeSidecarFiles,
} from './tagger.js';

async function fileExists(filePath: string): Promise<boolean> {
  try {
    await fs.access(filePath);
    return true;
  } catch {
    return false;
  }
}

const AUDIO_EXT_RE = /\.(flac|mp3|m4a|aac|wav|ogg|opus|aiff|alac|ape|wv|dsf|dff|wma)$/i;

async function removeFileIfExists(filePath: string): Promise<boolean> {
  try {
    await fs.unlink(filePath);
    return true;
  } catch (err: unknown) {
    if (err && typeof err === 'object' && 'code' in err && err.code === 'ENOENT') {
      return false;
    }
    throw err;
  }
}

/**
 * Clean up old organized audio file (optional), its .nfo/.lrc sidecars,
 * and prune empty parent directories up to targetRoot (never deleting targetRoot itself).
 */
async function cleanupPreviousOrganizedArtifacts(
  oldTargetPath: string,
  resolvedTargetRoot: string,
  options: { removeAudioFile: boolean }
): Promise<string[]> {
  const resolvedOld = path.resolve(oldTargetPath);
  if (!resolvedOld.startsWith(resolvedTargetRoot + path.sep)) {
    return [];
  }

  const removed: string[] = [];

  if (options.removeAudioFile) {
    if (await removeFileIfExists(resolvedOld)) {
      removed.push(path.basename(resolvedOld));
    }
  }

  const oldDir = path.dirname(resolvedOld);
  const oldExt = path.extname(resolvedOld);
  const oldBase = path.basename(resolvedOld, oldExt);

  for (const sidecarName of [`${oldBase}.nfo`, `${oldBase}.lrc`]) {
    if (await removeFileIfExists(path.join(oldDir, sidecarName))) {
      removed.push(sidecarName);
    }
  }

  // Prune empty directories (and orphan cover.jpg if no audio files remain in oldDir)
  let currentDir = oldDir;
  while (
    currentDir.startsWith(resolvedTargetRoot + path.sep) &&
    currentDir !== resolvedTargetRoot
  ) {
    try {
      const entries = await fs.readdir(currentDir);
      const hasAudio = entries.some((name) => AUDIO_EXT_RE.test(name));
      if (
        !hasAudio &&
        entries.every(
          (name) =>
            name === 'cover.jpg' ||
            name === 'album.nfo' ||
            name === 'artist.nfo' ||
            name === '.DS_Store'
        )
      ) {
        for (const leftover of entries) {
          await removeFileIfExists(path.join(currentDir, leftover));
        }
      }
      const remaining = await fs.readdir(currentDir);
      if (remaining.length === 0) {
        await fs.rmdir(currentDir);
        currentDir = path.dirname(currentDir);
      } else {
        break;
      }
    } catch {
      break;
    }
  }

  return removed;
}

async function resolveNonConflictingPath(
  desiredPath: string,
  previousTargetPath: string | null
): Promise<string> {
  if (desiredPath === previousTargetPath) {
    return desiredPath;
  }
  if (!(await fileExists(desiredPath))) {
    return desiredPath;
  }

  const dir = path.dirname(desiredPath);
  const ext = path.extname(desiredPath);
  const base = path.basename(desiredPath, ext);

  for (let i = 2; i <= 99; i++) {
    const candidate = path.join(dir, `${base} (${i})${ext}`);
    if (!(await fileExists(candidate))) {
      return candidate;
    }
  }
  return path.join(dir, `${base} (${Date.now()})${ext}`);
}

function formatCueSec(sec: number): string {
  const m = Math.floor(sec / 60);
  const s = Math.floor(sec % 60);
  return `${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`;
}

/**
 * Losslessly extract a single track from a monolithic audio image (WAV/FLAC/APE) using ffmpeg
 * based on CUE sheet timestamps. Never modifies the original source image (100% PT-seeding safe).
 */
async function extractCueTrackLossless(
  cue: CueTrackInfo,
  targetPath: string
): Promise<void> {
  const args: string[] = [
    '-hide_banner',
    '-loglevel',
    'error',
    '-y',
    '-i',
    cue.audioPath,
    '-ss',
    cue.startSec.toFixed(4),
  ];

  if (cue.endSec !== undefined && cue.endSec > cue.startSec) {
    args.push('-to', cue.endSec.toFixed(4));
  }

  const ext = path.extname(targetPath).toLowerCase();
  args.push('-vn');
  if (ext === '.wav') {
    args.push('-c:a', 'copy');
  } else if (ext === '.flac') {
    args.push('-c:a', 'flac');
  } else {
    args.push('-c:a', 'copy');
  }
  args.push(targetPath);

  try {
    await execFileAsync('ffmpeg', args, { maxBuffer: 10 * 1024 * 1024 });
  } catch (err: unknown) {
    const code = err && typeof err === 'object' && 'code' in err ? err.code : '';
    if (code === 'ENOENT') {
      throw new Error('整轨 CUE 分轨需要系统安装 ffmpeg，请先安装 ffmpeg 后重试');
    }
    throw new Error(
      `CUE 整轨切割失败: ${err instanceof Error ? err.message : String(err)}`
    );
  }
}

async function copyFileSmart(
  src: string,
  dest: string,
  useReflink: boolean
): Promise<void> {
  if (useReflink) {
    try {
      await fs.copyFile(src, dest, fsConstants.COPYFILE_FICLONE);
      return;
    } catch {
      // Filesystem does not support CoW reflink; fall back to standard copy
    }
  }
  await fs.copyFile(src, dest);
}

async function moveFileSmart(src: string, dest: string): Promise<void> {
  try {
    await fs.rename(src, dest);
  } catch (err: unknown) {
    // Cross-device move (EXDEV): copy then remove source
    if (err && typeof err === 'object' && 'code' in err && err.code === 'EXDEV') {
      await fs.copyFile(src, dest);
      await fs.unlink(src);
      return;
    }
    throw err;
  }
}

export async function organizeSingleTrack(
  db: AppDatabase,
  trackId: string,
  options?: { partOfBatch?: boolean; parentTaskId?: string }
): Promise<TrackRecord> {
  const track = db.getTrackById(trackId);
  if (!track) {
    throw new Error(`未找到音轨: ${trackId}`);
  }

  if (!options?.partOfBatch && activeTasks.isTrackBusy(trackId)) {
    throw new Error('该曲目正在刮削或整理中，请勿重复提交');
  }

  if (track.status === 'pending_scrape' || (!track.scrapedMeta && !track.matchedSource)) {
    throw new Error('该曲目尚未刮削，只有刮削完成后才能进行整理');
  }

  const settings = db.getSettings();
  if (!settings.targetDir) {
    throw new Error('请先在设置页面配置整理目录（Target Directory）');
  }
  const mode = settings.organizeMode;

  const singleTask = !options?.partOfBatch
    ? db.createTaskHistory('organize', `单曲整理: ${track.fileName}`)
    : null;
  const logTaskId = singleTask?.id || options?.parentTaskId;

  if (singleTask) {
    const startMsg = `正在整理: ${track.fileName}`;
    activeTasks.start({
      taskId: singleTask.id,
      type: 'organize',
      scope: 'single',
      trackIds: [track.id],
      current: 0,
      total: 1,
      message: startMsg,
    });
    eventHub.emitProgress({
      taskId: singleTask.id,
      type: 'organize',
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
    const resolvedTargetRoot = path.resolve(settings.targetDir);
    const previousTargetPath = track.targetPath ? path.resolve(track.targetPath) : null;
    const cueInfo = track.originalMeta.cue;

    // Determine effective source path:
    // - For CUE virtual tracks, read from cueInfo.audioPath (never mutate the monolithic image)
    // - For standalone tracks, prefer original sourcePath, fallback to previousTargetPath (move mode)
    let effectiveSourcePath = cueInfo ? cueInfo.audioPath : track.sourcePath;
    if (!(await fileExists(effectiveSourcePath))) {
      if (!cueInfo && previousTargetPath && (await fileExists(previousTargetPath))) {
        effectiveSourcePath = previousTargetPath;
      } else {
        throw new Error(`源文件不存在: ${effectiveSourcePath}`);
      }
    }

    const effectiveMeta: TrackMetadata = {
      ...track.originalMeta,
      ...(track.scrapedMeta || {}),
    };

    if ((!effectiveMeta.totalDiscs || effectiveMeta.totalDiscs <= 1) && track.albumGroupKey) {
      const groupMaxDisc = db.getMaxDiscForAlbumGroup(track.albumGroupKey);
      if (groupMaxDisc > 1) {
        effectiveMeta.totalDiscs = groupMaxDisc;
      }
    }

    const rendered = renderPathTemplate(
      settings.pathTemplate,
      effectiveMeta,
      track.ext
    );

    const desiredTargetPath = path.resolve(
      settings.targetDir,
      ...rendered.folderSegments,
      rendered.fileName
    );

    // Prevent path traversal outside targetDir
    if (!desiredTargetPath.startsWith(resolvedTargetRoot + path.sep)) {
      throw new Error('目标路径越界，请检查命名模板配置');
    }

    await fs.mkdir(path.dirname(desiredTargetPath), { recursive: true });
    const targetPath = await resolveNonConflictingPath(
      desiredTargetPath,
      previousTargetPath
    );

    const pathChanged = Boolean(previousTargetPath && previousTargetPath !== targetPath);

    if (cueInfo) {
      // Lossless split from monolithic image via ffmpeg (keeps original image untouched for PT safety)
      await extractCueTrackLossless(cueInfo, targetPath);
    } else if (mode === 'copy') {
      if (path.resolve(effectiveSourcePath) !== targetPath) {
        await copyFileSmart(effectiveSourcePath, targetPath, settings.copyUseReflink);
      }
    } else if (mode === 'move') {
      if (path.resolve(effectiveSourcePath) !== targetPath) {
        await moveFileSmart(effectiveSourcePath, targetPath);
      }
    } else if (mode === 'hardlink') {
      if (path.resolve(effectiveSourcePath) !== targetPath) {
        if (await fileExists(targetPath)) {
          await fs.unlink(targetPath);
        }
        try {
          await fs.link(effectiveSourcePath, targetPath);
        } catch (err: unknown) {
          const code =
            err && typeof err === 'object' && 'code' in err
              ? String((err as { code?: unknown }).code)
              : '';
          if (code === 'EXDEV') {
            throw new Error(
              '硬链接失败（跨文件系统/分区不支持硬链接），请确保源目录与整理目录在同一磁盘分区，或改用「复制」模式'
            );
          }
          if (code === 'ENOTSUP' || code === 'EOPNOTSUPP' || code === 'ENOSYS') {
            throw new Error(
              '硬链接失败（SMB/网络挂载盘或当前文件系统不支持硬链接），请到系统设置改用「复制」或「移动」模式，或在 NAS 本机路径部署运行'
            );
          }
          throw err;
        }
      }
    }

    const fields = settings.scrapeFields || {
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
    };

    const filteredMeta: TrackMetadata = {
      title: fields.title ? effectiveMeta.title : undefined,
      artist: fields.artist ? effectiveMeta.artist : undefined,
      albumArtist: fields.albumArtist ? effectiveMeta.albumArtist : undefined,
      album: fields.album ? effectiveMeta.album : undefined,
      year: fields.year ? effectiveMeta.year : undefined,
      trackNumber: fields.trackNumber ? effectiveMeta.trackNumber : undefined,
      totalTracks: fields.trackNumber ? effectiveMeta.totalTracks : undefined,
      discNumber: fields.discNumber ? effectiveMeta.discNumber : undefined,
      genre: fields.genre ? effectiveMeta.genre : undefined,
      lyrics: fields.lyrics ? effectiveMeta.lyrics : undefined,
    };

    // Hardlink mode ALWAYS uses sidecar files to protect PT seeding & shared inode
    const writeMode =
      mode === 'hardlink' ? 'sidecar' : settings.metadataWriteMode || 'embedded';

    const preferredSidecarCoverUrl =
      writeMode === 'sidecar' && track.albumGroupKey
        ? db.getMajorityCoverUrlForAlbumGroup(track.albumGroupKey) || effectiveMeta.coverUrl
        : effectiveMeta.coverUrl;

    let coverBuffer = fields.cover
      ? await downloadCoverBuffer(preferredSidecarCoverUrl)
      : null;
    if (
      fields.cover &&
      !coverBuffer &&
      preferredSidecarCoverUrl &&
      preferredSidecarCoverUrl !== effectiveMeta.coverUrl
    ) {
      coverBuffer = await downloadCoverBuffer(effectiveMeta.coverUrl);
    }

    const writtenFiles: string[] = [path.basename(targetPath)];

    if (writeMode === 'embedded') {
      const useExternalLrc = Boolean(settings.writeLyricsSidecar);
      const embeddedMeta = useExternalLrc
        ? { ...filteredMeta, lyrics: undefined }
        : filteredMeta;
      const embedResult = await writeEmbeddedTags(
        targetPath,
        embeddedMeta,
        fields.cover ? coverBuffer : null
      );
      if (embedResult.embedded) {
        const embeddedParts: string[] = ['内嵌标签'];
        if (fields.cover && coverBuffer) embeddedParts.push('内嵌封面');
        if (!useExternalLrc && fields.lyrics && filteredMeta.lyrics?.trim()) {
          embeddedParts.push('内嵌歌词');
        }
        writtenFiles.push(embeddedParts.join(' + '));
      } else if (embedResult.note) {
        writtenFiles.push(embedResult.note);
      }

      if (useExternalLrc && fields.lyrics && filteredMeta.lyrics?.trim()) {
        await writeSidecarFiles(targetPath, filteredMeta, null, {
          writeLyrics: true,
          writeCover: false,
          writeNfo: false,
          targetRoot: resolvedTargetRoot,
        });
        const baseNoExt = path.basename(targetPath, path.extname(targetPath));
        writtenFiles.push(`${baseNoExt}.lrc`);
      }
    } else {
      // Sidecar (PT-safe) mode never modifies audio bytes; writes external .nfo / .lrc / cover.jpg
      const hasAnyNfoField =
        fields.title ||
        fields.artist ||
        fields.albumArtist ||
        fields.album ||
        fields.year ||
        fields.trackNumber ||
        fields.discNumber ||
        fields.genre;
      await writeSidecarFiles(targetPath, filteredMeta, coverBuffer, {
        writeLyrics: fields.lyrics,
        writeCover: fields.cover,
        writeNfo: hasAnyNfoField,
        targetRoot: resolvedTargetRoot,
      });
      const baseNoExt = path.basename(targetPath, path.extname(targetPath));
      if (hasAnyNfoField) writtenFiles.push(`${baseNoExt}.nfo`);
      if (fields.lyrics && filteredMeta.lyrics?.trim()) writtenFiles.push(`${baseNoExt}.lrc`);
      if (fields.cover && coverBuffer) writtenFiles.push('cover.jpg');
    }

    // After new target & metadata succeed, clean up stale previous organized file/sidecars if path changed
    let cleanedFiles: string[] = [];
    if (pathChanged && previousTargetPath) {
      const audioAlreadyMoved =
        mode === 'move' && path.resolve(effectiveSourcePath) === previousTargetPath;
      cleanedFiles = await cleanupPreviousOrganizedArtifacts(
        previousTargetPath,
        resolvedTargetRoot,
        { removeAudioFile: !audioAlreadyMoved }
      );
    }

    const updated = db.updateTrackOrganizeResult(track.id, {
      status: 'organized',
      targetPath,
      organizeMode: mode,
      organizedAt: new Date().toISOString(),
      lastError: null,
    });

    if (logTaskId) {
      const notes: string[] = [];
      if (cueInfo) {
        notes.push(
          `CUE 无损分轨 (${formatCueSec(cueInfo.startSec)} → ${cueInfo.endSec !== undefined ? formatCueSec(cueInfo.endSec) : '结尾'})`
        );
      }
      if (cleanedFiles.length > 0) {
        notes.push(`已自动清理旧整理文件: ${cleanedFiles.join(', ')}`);
      }
      db.appendTaskLogEntry(logTaskId, {
        trackId: track.id,
        fileName: track.fileName,
        status: 'succeeded',
        targetPath,
        organizeMode: mode,
        metadataWriteMode: writeMode,
        writtenFiles,
        message: notes.length > 0 ? notes.join(' · ') : undefined,
      });
    }

    if (singleTask) {
      const doneMsg = `单曲整理完成: ${track.fileName}`;
      db.finishTaskHistory(singleTask.id, {
        status: 'completed',
        summary: doneMsg,
        processed: 1,
        succeeded: 1,
        failed: 0,
      });
      eventHub.emitProgress({
        taskId: singleTask.id,
        type: 'organize',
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
    const message = err instanceof Error ? err.message : String(err);
    db.updateTrackOrganizeResult(track.id, {
      status: 'error',
      targetPath: track.targetPath,
      organizeMode: track.organizeMode,
      organizedAt: track.organizedAt,
      lastError: message,
    });
    if (logTaskId) {
      db.appendTaskLogEntry(logTaskId, {
        trackId: track.id,
        fileName: track.fileName,
        status: 'failed',
        organizeMode: mode,
        message,
      });
    }
    if (singleTask) {
      db.finishTaskHistory(singleTask.id, {
        status: 'failed',
        summary: `单曲整理失败: ${track.fileName} - ${message}`,
        processed: 1,
        succeeded: 0,
        failed: 1,
      });
      eventHub.emitProgress({
        taskId: singleTask.id,
        type: 'organize',
        scope: 'single',
        phase: 'failed',
        current: 1,
        total: 1,
        trackId: track.id,
        message: `整理失败: ${message}`,
      });
    }
    throw err;
  } finally {
    if (singleTask) {
      activeTasks.finish(singleTask.id);
    }
  }
}

export interface BatchOrganizeResult {
  total: number;
  succeeded: number;
  failed: number;
}

export async function organizeBatchTracks(
  db: AppDatabase,
  trackIds?: string[]
): Promise<BatchOrganizeResult> {
  const rawTargets = trackIds?.length
    ? trackIds
        .map((id) => db.getTrackById(id))
        .filter(
          (t): t is TrackRecord =>
            Boolean(t) &&
            t!.status !== 'pending_scrape' &&
            Boolean(t!.scrapedMeta || t!.matchedSource)
        )
    : db.listTracks({ status: 'pending_organize' });

  const targets = rawTargets.filter((t) => !activeTasks.isTrackBusy(t.id));
  if (targets.length === 0) {
    return { total: 0, succeeded: 0, failed: 0 };
  }

  const targetIds = targets.map((t) => t.id);
  const task = db.createTaskHistory('organize', `批量整理 ${targets.length} 首音乐`);
  const startMsg = `开始批量整理 ${targets.length} 首音乐`;

  activeTasks.start({
    taskId: task.id,
    type: 'organize',
    scope: 'batch',
    trackIds: targetIds,
    current: 0,
    total: targets.length,
    message: startMsg,
  });

  eventHub.emitProgress({
    taskId: task.id,
    type: 'organize',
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
        const updated = await organizeSingleTrack(db, track.id, {
          partOfBatch: true,
          parentTaskId: task.id,
        });
        succeeded++;
        const msg = `整理 (${i + 1}/${targets.length}): ${track.fileName} → ${path.basename(updated.targetPath || '')}`;
        activeTasks.update(task.id, { current: i + 1, total: targets.length, message: msg });
        eventHub.emitProgress({
          taskId: task.id,
          type: 'organize',
          scope: 'batch',
          phase: 'progress',
          current: i + 1,
          total: targets.length,
          trackId: track.id,
          message: msg,
        });
      } catch (err) {
        failed++;
        const msg = `整理失败 (${i + 1}/${targets.length}): ${track.fileName} - ${err instanceof Error ? err.message : String(err)}`;
        activeTasks.update(task.id, { current: i + 1, total: targets.length, message: msg });
        eventHub.emitProgress({
          taskId: task.id,
          type: 'organize',
          scope: 'batch',
          phase: 'progress',
          current: i + 1,
          total: targets.length,
          trackId: track.id,
          message: msg,
        });
      }
    }

    const summary = `批量整理完成：共 ${targets.length} 首，成功 ${succeeded} 首，失败 ${failed} 首`;
    db.finishTaskHistory(task.id, {
      status: failed > 0 && succeeded === 0 ? 'failed' : 'completed',
      summary,
      processed: targets.length,
      succeeded,
      failed,
    });

    eventHub.emitProgress({
      taskId: task.id,
      type: 'organize',
      scope: 'batch',
      phase: 'completed',
      current: targets.length,
      total: targets.length,
      message: summary,
    });

    return { total: targets.length, succeeded, failed };
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err);
    const summary = `批量整理失败: ${message}`;
    db.finishTaskHistory(task.id, {
      status: 'failed',
      summary,
      processed: succeeded + failed,
      succeeded,
      failed,
    });
    eventHub.emitProgress({
      taskId: task.id,
      type: 'organize',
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

async function undoOrganizeTrackInternal(
  db: AppDatabase,
  track: TrackRecord,
  resolvedTargetRoot: string,
  taskId: string
): Promise<{ updated: TrackRecord; summary: string }> {
  const targetPath = path.resolve(track.targetPath!);
  let restoredToSource = false;
  const isCueTrack = Boolean(track.originalMeta.cue);
  const isMoveMode = track.organizeMode === 'move' && !isCueTrack;

  if (isMoveMode && (await fileExists(targetPath))) {
    // Restore moved audio file back to original sourcePath
    if (!(await fileExists(track.sourcePath))) {
      await fs.mkdir(path.dirname(track.sourcePath), { recursive: true });
      await moveFileSmart(targetPath, track.sourcePath);
      restoredToSource = true;
    }
  }

  const removed = await cleanupPreviousOrganizedArtifacts(
    targetPath,
    resolvedTargetRoot,
    { removeAudioFile: !restoredToSource }
  );

  const updated = db.updateTrackOrganizeResult(track.id, {
    status: 'pending_organize',
    targetPath: null,
    organizeMode: null,
    organizedAt: null,
    lastError: null,
  });

  const summary = restoredToSource
    ? `已撤销整理并还原源文件: ${track.fileName}`
    : `已撤销整理文件: ${track.fileName}`;

  db.appendTaskLogEntry(taskId, {
    trackId: track.id,
    fileName: track.fileName,
    status: 'succeeded',
    targetPath,
    organizeMode: track.organizeMode ?? undefined,
    message:
      removed.length > 0
        ? `${restoredToSource ? '已移回源目录，并' : '已'}清理整理产物: ${removed.join(', ')}`
        : restoredToSource
          ? '已将音频文件移回源目录'
          : '目标文件已不存在，已重置为待整理状态',
  });

  return { updated: updated!, summary };
}

export async function undoOrganizeTrack(
  db: AppDatabase,
  trackId: string
): Promise<TrackRecord> {
  const track = db.getTrackById(trackId);
  if (!track) {
    throw new Error(`未找到音轨: ${trackId}`);
  }

  if (activeTasks.isTrackBusy(trackId)) {
    throw new Error('该曲目正在刮削或整理中，请稍后再试');
  }

  if (track.status !== 'organized' || !track.targetPath) {
    throw new Error('该曲目尚未整理，无需撤销');
  }

  const settings = db.getSettings();
  const resolvedTargetRoot = settings.targetDir
    ? path.resolve(settings.targetDir)
    : path.dirname(path.resolve(track.targetPath));
  const targetPath = path.resolve(track.targetPath);

  const task = db.createTaskHistory('organize', `撤销整理: ${track.fileName}`);

  try {
    const { updated, summary } = await undoOrganizeTrackInternal(
      db,
      track,
      resolvedTargetRoot,
      task.id
    );

    db.finishTaskHistory(task.id, {
      status: 'completed',
      summary,
      processed: 1,
      succeeded: 1,
      failed: 0,
    });

    return updated;
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err);
    db.appendTaskLogEntry(task.id, {
      trackId: track.id,
      fileName: track.fileName,
      status: 'failed',
      targetPath,
      message,
    });
    db.finishTaskHistory(task.id, {
      status: 'failed',
      summary: `撤销整理失败: ${track.fileName} - ${message}`,
      processed: 1,
      succeeded: 0,
      failed: 1,
    });
    throw err;
  }
}

export async function undoOrganizeBatchTracks(
  db: AppDatabase,
  trackIds?: string[]
): Promise<BatchOrganizeResult> {
  const rawTargets = trackIds?.length
    ? trackIds
        .map((id) => db.getTrackById(id))
        .filter((t): t is TrackRecord => Boolean(t))
    : db.listTracks({ status: 'organized' });
  const targets = rawTargets.filter(
    (t) => t.status === 'organized' && Boolean(t.targetPath) && !activeTasks.isTrackBusy(t.id)
  );
  if (targets.length === 0) {
    return { total: 0, succeeded: 0, failed: 0 };
  }

  const targetIds = targets.map((t) => t.id);
  const task = db.createTaskHistory('organize', `批量撤销整理 ${targets.length} 首音乐`);
  const startMsg = `开始批量撤销整理 ${targets.length} 首音乐`;

  activeTasks.start({
    taskId: task.id,
    type: 'organize',
    scope: 'batch',
    trackIds: targetIds,
    current: 0,
    total: targets.length,
    message: startMsg,
  });

  eventHub.emitProgress({
    taskId: task.id,
    type: 'organize',
    scope: 'batch',
    phase: 'started',
    current: 0,
    total: targets.length,
    trackIds: targetIds,
    message: startMsg,
  });

  const settings = db.getSettings();
  let succeeded = 0;
  let failed = 0;

  try {
    for (let i = 0; i < targets.length; i++) {
      const track = targets[i];
      const resolvedTargetRoot = settings.targetDir
        ? path.resolve(settings.targetDir)
        : path.dirname(path.resolve(track.targetPath!));
      try {
        await undoOrganizeTrackInternal(db, track, resolvedTargetRoot, task.id);
        succeeded++;
        const msg = `撤销 (${i + 1}/${targets.length}): ${track.fileName}`;
        activeTasks.update(task.id, { current: i + 1, total: targets.length, message: msg });
        eventHub.emitProgress({
          taskId: task.id,
          type: 'organize',
          scope: 'batch',
          phase: 'progress',
          current: i + 1,
          total: targets.length,
          trackId: track.id,
          message: msg,
        });
      } catch (err) {
        failed++;
        const errMsg = err instanceof Error ? err.message : String(err);
        db.appendTaskLogEntry(task.id, {
          trackId: track.id,
          fileName: track.fileName,
          status: 'failed',
          targetPath: track.targetPath || undefined,
          message: errMsg,
        });
        const msg = `撤销失败 (${i + 1}/${targets.length}): ${track.fileName} - ${errMsg}`;
        activeTasks.update(task.id, { current: i + 1, total: targets.length, message: msg });
        eventHub.emitProgress({
          taskId: task.id,
          type: 'organize',
          scope: 'batch',
          phase: 'progress',
          current: i + 1,
          total: targets.length,
          trackId: track.id,
          message: msg,
        });
      }
    }

    const summary = `批量撤销完成：共 ${targets.length} 首，成功 ${succeeded} 首，失败 ${failed} 首`;
    db.finishTaskHistory(task.id, {
      status: 'completed',
      summary,
      processed: targets.length,
      succeeded,
      failed,
    });

    eventHub.emitProgress({
      taskId: task.id,
      type: 'organize',
      scope: 'batch',
      phase: 'completed',
      current: targets.length,
      total: targets.length,
      message: summary,
    });

    return { total: targets.length, succeeded, failed };
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err);
    const summary = `批量撤销失败: ${message}`;
    db.finishTaskHistory(task.id, {
      status: 'failed',
      summary,
      processed: succeeded + failed,
      succeeded,
      failed,
    });
    eventHub.emitProgress({
      taskId: task.id,
      type: 'organize',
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
