import fs from 'node:fs/promises';
import path from 'node:path';
import { execFile } from 'node:child_process';
import { promisify } from 'node:util';
import NodeID3 from 'node-id3';
import type { TrackMetadata } from '@sonictag/shared';

const execFileAsync = promisify(execFile);

const coverCache = new Map<string, Buffer>();
let ffmpegAvailable: boolean | null = null;

async function hasFfmpeg(): Promise<boolean> {
  if (ffmpegAvailable !== null) return ffmpegAvailable;
  try {
    await execFileAsync('ffmpeg', ['-version'], { timeout: 3000 });
    ffmpegAvailable = true;
  } catch {
    ffmpegAvailable = false;
  }
  return ffmpegAvailable;
}

export async function downloadCoverBuffer(url?: string): Promise<Buffer | null> {
  if (!url) return null;
  const cached = coverCache.get(url);
  if (cached) return cached;

  try {
    const res = await fetch(url, {
      headers: {
        'User-Agent': 'SonicTag/1.0.0',
      },
      signal: AbortSignal.timeout(8000),
    });
    if (!res.ok) return null;
    const arrayBuf = await res.arrayBuffer();
    const buf = Buffer.from(arrayBuf);
    if (buf.length < 256) return null;
    if (coverCache.size > 60) {
      const firstKey = coverCache.keys().next().value;
      if (firstKey) coverCache.delete(firstKey);
    }
    coverCache.set(url, buf);
    return buf;
  } catch {
    return null;
  }
}

export async function writeEmbeddedTags(
  filePath: string,
  meta: TrackMetadata,
  coverBuffer: Buffer | null
): Promise<{ embedded: boolean; note?: string }> {
  const ext = path.extname(filePath).toLowerCase();

  if (ext === '.mp3') {
    const tags: NodeID3.Tags = {
      title: meta.title,
      artist: meta.artist,
      performerInfo: meta.albumArtist || meta.artist,
      album: meta.album,
      year: meta.year ? String(meta.year) : undefined,
      trackNumber: meta.trackNumber
        ? meta.totalTracks
          ? `${meta.trackNumber}/${meta.totalTracks}`
          : String(meta.trackNumber)
        : undefined,
      partOfSet: meta.discNumber ? String(meta.discNumber) : undefined,
      genre: meta.genre,
      unsynchronisedLyrics: meta.lyrics
        ? { language: 'zho', text: meta.lyrics }
        : undefined,
      image: coverBuffer
        ? {
            mime: 'image/jpeg',
            type: { id: 3, name: 'front cover' },
            description: 'Cover',
            imageBuffer: coverBuffer,
          }
        : undefined,
    };

    const ok = NodeID3.update(tags, filePath);
    if (ok === true) {
      return { embedded: true };
    }
    return { embedded: false, note: 'ID3 写入未成功' };
  }

  // For FLAC / M4A / OGG / OPUS / WAV, use ffmpeg if installed for lossless metadata remux
  if (['.flac', '.m4a', '.ogg', '.opus', '.aac', '.wav'].includes(ext)) {
    if (!(await hasFfmpeg())) {
      return {
        embedded: false,
        note: `未检测到 ffmpeg，已跳过 ${ext.toUpperCase()} 内嵌标签写入（已保留外挂元数据）`,
      };
    }

    const tmpOut = `${filePath}.sonictag.tmp${ext}`;
    const canEmbedCover = Boolean(coverBuffer && ['.flac', '.m4a'].includes(ext));
    const tmpCover = canEmbedCover ? `${filePath}.sonictag.cover.jpg` : null;

    const buildArgs = (withCover: boolean): string[] => {
      const args: string[] = ['-y', '-i', filePath];
      if (withCover && tmpCover) {
        args.push('-i', tmpCover);
      }
      args.push('-map', '0:a');
      if (withCover && tmpCover) {
        args.push(
          '-map',
          '1:v',
          '-disposition:v:0',
          'attached_pic',
          '-metadata:s:v',
          'title=Album cover',
          '-metadata:s:v',
          'comment=Cover (front)'
        );
      }

      if (meta.title) args.push('-metadata', `title=${meta.title}`);
      if (meta.artist) args.push('-metadata', `artist=${meta.artist}`);
      if (meta.albumArtist || meta.artist) {
        args.push('-metadata', `album_artist=${meta.albumArtist || meta.artist}`);
      }
      if (meta.album) args.push('-metadata', `album=${meta.album}`);
      if (meta.year) args.push('-metadata', `date=${meta.year}`);
      if (meta.trackNumber) args.push('-metadata', `track=${meta.trackNumber}`);
      if (meta.discNumber) args.push('-metadata', `disc=${meta.discNumber}`);
      if (meta.genre) args.push('-metadata', `genre=${meta.genre}`);
      if (meta.lyrics?.trim()) args.push('-metadata', `lyrics=${meta.lyrics.trim()}`);

      args.push('-c', 'copy', tmpOut);
      return args;
    };

    try {
      if (tmpCover && coverBuffer) {
        await fs.writeFile(tmpCover, coverBuffer);
      }
      try {
        await execFileAsync('ffmpeg', buildArgs(Boolean(tmpCover)), { timeout: 25000 });
      } catch (err) {
        if (!tmpCover) throw err;
        // Fallback: retry without embedded cover in case source/cover muxing failed
        await fs.unlink(tmpOut).catch(() => {});
        await execFileAsync('ffmpeg', buildArgs(false), { timeout: 20000 });
      }
      await fs.rename(tmpOut, filePath);
      return { embedded: true };
    } catch {
      await fs.unlink(tmpOut).catch(() => {});
      return { embedded: false, note: 'ffmpeg 写入元数据失败，已保留原音频流' };
    } finally {
      if (tmpCover) {
        await fs.unlink(tmpCover).catch(() => {});
      }
    }
  }

  return { embedded: false, note: `${ext.toUpperCase()} 格式暂不支持内嵌写入` };
}

function escapeXml(value: string): string {
  return value
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&apos;');
}

const DISC_DIR_RE = /^(?:cd|disc|disk)\s*\d+$/i;

export async function writeSidecarFiles(
  targetAudioPath: string,
  meta: TrackMetadata,
  coverBuffer: Buffer | null,
  options: {
    writeLyrics: boolean;
    writeCover: boolean;
    writeNfo: boolean;
    targetRoot?: string;
  }
): Promise<void> {
  const dir = path.dirname(targetAudioPath);
  const ext = path.extname(targetAudioPath);
  const baseName = path.basename(targetAudioPath, ext);

  if (options.writeLyrics && meta.lyrics?.trim()) {
    const lrcPath = path.join(dir, `${baseName}.lrc`);
    await fs.writeFile(lrcPath, meta.lyrics.trim() + '\n', 'utf8');
  }

  if (options.writeCover && coverBuffer) {
    const coverPath = path.join(dir, 'cover.jpg');
    const exists = await fs
      .access(coverPath)
      .then(() => true)
      .catch(() => false);
    if (!exists) {
      await fs.writeFile(coverPath, coverBuffer);
    }
  }

  if (options.writeNfo) {
    const nfoPath = path.join(dir, `${baseName}.nfo`);
    const lines = [
      '<?xml version="1.0" encoding="UTF-8" standalone="yes"?>',
      '<song>',
      meta.title ? `  <title>${escapeXml(meta.title)}</title>` : '',
      meta.artist ? `  <artist>${escapeXml(meta.artist)}</artist>` : '',
      meta.albumArtist
        ? `  <albumartist>${escapeXml(meta.albumArtist)}</albumartist>`
        : '',
      meta.album ? `  <album>${escapeXml(meta.album)}</album>` : '',
      meta.year ? `  <year>${meta.year}</year>` : '',
      meta.trackNumber ? `  <track>${meta.trackNumber}</track>` : '',
      meta.discNumber ? `  <disc>${meta.discNumber}</disc>` : '',
      meta.genre ? `  <genre>${escapeXml(meta.genre)}</genre>` : '',
      '</song>',
    ].filter(Boolean);
    await fs.writeFile(nfoPath, lines.join('\n') + '\n', 'utf8');

    // Also generate Emby/Kodi-compatible album.nfo and artist.nfo when inside subdirectories of targetRoot
    const resolvedRoot = options.targetRoot ? path.resolve(options.targetRoot) : null;
    const resolvedDir = path.resolve(dir);
    const albumDir = DISC_DIR_RE.test(path.basename(resolvedDir))
      ? path.dirname(resolvedDir)
      : resolvedDir;
    const artistDir = path.dirname(albumDir);

    const isInsideSubdir = (candidateDir: string) =>
      !resolvedRoot ||
      (candidateDir !== resolvedRoot &&
        candidateDir.startsWith(resolvedRoot + path.sep));

    if (meta.album && isInsideSubdir(albumDir)) {
      const albumNfoPath = path.join(albumDir, 'album.nfo');
      const albumArtist = meta.albumArtist || meta.artist;
      const albumLines = [
        '<?xml version="1.0" encoding="UTF-8" standalone="yes"?>',
        '<album>',
        `  <title>${escapeXml(meta.album)}</title>`,
        meta.year ? `  <year>${meta.year}</year>` : '',
        meta.genre ? `  <genre>${escapeXml(meta.genre)}</genre>` : '',
        albumArtist ? `  <albumartist>${escapeXml(albumArtist)}</albumartist>` : '',
        meta.artist ? `  <artist>${escapeXml(meta.artist)}</artist>` : '',
        '  <lockdata>false</lockdata>',
        '</album>',
      ].filter(Boolean);
      await fs.writeFile(albumNfoPath, albumLines.join('\n') + '\n', 'utf8');
    }

    const artistName = meta.albumArtist || meta.artist;
    if (artistName && isInsideSubdir(artistDir)) {
      const artistNfoPath = path.join(artistDir, 'artist.nfo');
      const artistLines = [
        '<?xml version="1.0" encoding="UTF-8" standalone="yes"?>',
        '<artist>',
        `  <name>${escapeXml(artistName)}</name>`,
        `  <sortname>${escapeXml(artistName)}</sortname>`,
        meta.genre ? `  <genre>${escapeXml(meta.genre)}</genre>` : '',
        '  <lockdata>false</lockdata>',
        '</artist>',
      ].filter(Boolean);
      await fs.writeFile(artistNfoPath, artistLines.join('\n') + '\n', 'utf8');
    }
  }
}
