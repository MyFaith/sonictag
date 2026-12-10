import fs from 'node:fs/promises';
import path from 'node:path';

export interface ParsedCueTrack {
  trackNumber: number;
  title?: string;
  artist?: string;
  startSec: number;
  endSec?: number;
}

export interface ParsedSingleFileCue {
  cuePath: string;
  audioPath: string;
  albumTitle?: string;
  albumArtist?: string;
  year?: number;
  genre?: string;
  tracks: ParsedCueTrack[];
}

function decodeCueBuffer(buf: Buffer): string {
  // UTF-8 BOM
  if (buf.length >= 3 && buf[0] === 0xef && buf[1] === 0xbb && buf[2] === 0xbf) {
    return new TextDecoder('utf-8').decode(buf.subarray(3));
  }
  // UTF-16LE BOM
  if (buf.length >= 2 && buf[0] === 0xff && buf[1] === 0xfe) {
    return new TextDecoder('utf-16le').decode(buf.subarray(2));
  }
  // UTF-16BE BOM
  if (buf.length >= 2 && buf[0] === 0xfe && buf[1] === 0xff) {
    return new TextDecoder('utf-16be').decode(buf.subarray(2));
  }

  // Try strict UTF-8 first; fall back to GB18030 (common for EAC Chinese CUE sheets)
  try {
    return new TextDecoder('utf-8', { fatal: true }).decode(buf);
  } catch {
    return new TextDecoder('gb18030').decode(buf);
  }
}

function unquote(value: string): string {
  const trimmed = value.trim();
  if (trimmed.startsWith('"') && trimmed.endsWith('"') && trimmed.length >= 2) {
    return trimmed.slice(1, -1).trim();
  }
  return trimmed;
}

/**
 * Parse CUE timestamp MM:SS:FF (where FF is CD frames, 75 frames per second) into seconds.
 */
export function parseCueTime(timeStr: string): number | null {
  const match = timeStr.trim().match(/^(\d+):(\d{1,2}):(\d{1,2})$/);
  if (!match) return null;
  const minutes = parseInt(match[1], 10);
  const seconds = parseInt(match[2], 10);
  const frames = parseInt(match[3], 10);
  return minutes * 60 + seconds + frames / 75;
}

async function fileExists(p: string): Promise<boolean> {
  try {
    await fs.access(p);
    return true;
  } catch {
    return false;
  }
}

/**
 * Resolve the monolithic audio file referenced by a CUE sheet.
 * Falls back to matching same-basename lossless files if the extension changed (e.g. .wav -> .flac).
 */
async function resolveCueAudioFile(cuePath: string, referencedFile: string): Promise<string | null> {
  const dir = path.dirname(cuePath);
  const direct = path.join(dir, path.basename(referencedFile));
  if (await fileExists(direct)) {
    return direct;
  }

  const refBase = path.basename(referencedFile, path.extname(referencedFile));
  const cueBase = path.basename(cuePath, path.extname(cuePath));
  const candidateBases = [...new Set([refBase, cueBase])];
  const candidateExts = ['.wav', '.flac', '.ape', '.wv', '.alac', '.aiff', '.m4a'];

  for (const base of candidateBases) {
    for (const ext of candidateExts) {
      const candidate = path.join(dir, `${base}${ext}`);
      if (await fileExists(candidate)) {
        return candidate;
      }
    }
  }

  return null;
}

/**
 * Parse a CUE sheet and return it ONLY if it describes a single monolithic audio image
 * containing 2 or more tracks (e.g. Album.wav + Album.cue).
 * Multi-file CUE sheets (where tracks are already split into separate files) return null.
 */
export async function parseSingleFileCue(cuePath: string): Promise<ParsedSingleFileCue | null> {
  const buf = await fs.readFile(cuePath);
  const text = decodeCueBuffer(buf);
  const lines = text.split(/\r?\n/);

  const files: string[] = [];
  let albumTitle: string | undefined;
  let albumArtist: string | undefined;
  let year: number | undefined;
  let genre: string | undefined;

  const tracks: Array<{
    trackNumber: number;
    title?: string;
    artist?: string;
    index01?: number;
    index00?: number;
  }> = [];

  let currentTrack: (typeof tracks)[number] | null = null;

  for (const rawLine of lines) {
    const line = rawLine.trim();
    if (!line) continue;

    // FILE "name.wav" WAVE
    const fileMatch = line.match(/^FILE\s+(?:"([^"]+)"|(\S+))\s+/i);
    if (fileMatch) {
      files.push((fileMatch[1] || fileMatch[2] || '').trim());
      continue;
    }

    // TRACK 01 AUDIO
    const trackMatch = line.match(/^TRACK\s+(\d+)\s+AUDIO/i);
    if (trackMatch) {
      currentTrack = {
        trackNumber: parseInt(trackMatch[1], 10),
      };
      tracks.push(currentTrack);
      continue;
    }

    if (!currentTrack) {
      const remDate = line.match(/^REM\s+DATE\s+(.+)$/i);
      if (remDate) {
        const ym = unquote(remDate[1]).match(/(19|20)\d{2}/);
        if (ym) year = parseInt(ym[0], 10);
        continue;
      }
      const remGenre = line.match(/^REM\s+GENRE\s+(.+)$/i);
      if (remGenre) {
        genre = unquote(remGenre[1]) || undefined;
        continue;
      }
      const titleMatch = line.match(/^TITLE\s+(.+)$/i);
      if (titleMatch) {
        albumTitle = unquote(titleMatch[1]) || undefined;
        continue;
      }
      const perfMatch = line.match(/^PERFORMER\s+(.+)$/i);
      if (perfMatch) {
        albumArtist = unquote(perfMatch[1]) || undefined;
        continue;
      }
    } else {
      const titleMatch = line.match(/^TITLE\s+(.+)$/i);
      if (titleMatch) {
        currentTrack.title = unquote(titleMatch[1]) || undefined;
        continue;
      }
      const perfMatch = line.match(/^PERFORMER\s+(.+)$/i);
      if (perfMatch) {
        currentTrack.artist = unquote(perfMatch[1]) || undefined;
        continue;
      }
      const indexMatch = line.match(/^INDEX\s+(\d{2})\s+(\d+:\d{1,2}:\d{1,2})/i);
      if (indexMatch) {
        const idxType = indexMatch[1];
        const sec = parseCueTime(indexMatch[2]);
        if (sec !== null) {
          if (idxType === '01') currentTrack.index01 = sec;
          else if (idxType === '00') currentTrack.index00 = sec;
        }
      }
    }
  }

  // Only handle single-file monolithic images with >= 2 tracks
  if (files.length !== 1 || tracks.length < 2) {
    return null;
  }

  const audioPath = await resolveCueAudioFile(cuePath, files[0]);
  if (!audioPath) {
    return null;
  }

  const normalizedTracks: ParsedCueTrack[] = [];
  for (let i = 0; i < tracks.length; i++) {
    const t = tracks[i];
    const startSec = t.index01 ?? t.index00 ?? 0;
    const next = tracks[i + 1];
    const endSec = next ? (next.index01 ?? next.index00) : undefined;
    normalizedTracks.push({
      trackNumber: t.trackNumber,
      title: t.title,
      artist: t.artist || albumArtist,
      startSec,
      endSec,
    });
  }

  return {
    cuePath,
    audioPath,
    albumTitle,
    albumArtist,
    year,
    genre,
    tracks: normalizedTracks,
  };
}
