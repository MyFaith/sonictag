import path from 'node:path';
import type { TrackMetadata } from '@sonictag/shared';

const DISC_SUBDIR_RE = /^(?:cd|disc|disk)\s*0*(\d+)(?:\s*[-–_].*)?$/i;
const TRAILING_FORMAT_RE =
  /\s+(?:flac|wav|ape|dsd|sacd|alac|aac|ogg|opus|mp3|lossless|hi-res|24bit|16bit|24-\d{2,3}|320k|web|vinyl)+$/i;
const BRACKET_TAG_RE =
  /\s*[\[(【（][^\]\)】）]*(?:flac|wav|mp3|alac|ape|dsd|sacd|aac|ogg|opus|lossless|hi-res|24bit|16bit|web|cd|vinyl|\d{4})[^\]\)】）]*[\])】）]/gi;

const PLACEHOLDER_TITLE_RE =
  /^(?:(?:audio\s*)?track\s*0*\d*|音轨\s*0*\d*|曲目\s*0*\d*|第\s*\d+\s*首|未知标题|未知曲目|unknown(?:\s+title)?|untitled|no\s*title)$/i;
const PLACEHOLDER_ARTIST_RE =
  /^(?:未知艺术家|未知歌手|未知艺人|未知|佚名|unknown(?:\s+artist)?|no\s*artist)$/i;
const PLACEHOLDER_ALBUM_RE =
  /^(?:未知标题|未知专辑|未知|unknown(?:\s+album)?|untitled|no\s*album)$/i;

export function isPlaceholderTitle(value?: string | null): boolean {
  const trimmed = (value || '').trim();
  return !trimmed || PLACEHOLDER_TITLE_RE.test(trimmed);
}

export function isPlaceholderArtist(value?: string | null): boolean {
  const trimmed = (value || '').trim();
  return !trimmed || PLACEHOLDER_ARTIST_RE.test(trimmed);
}

export function isPlaceholderAlbum(value?: string | null): boolean {
  const trimmed = (value || '').trim();
  return !trimmed || PLACEHOLDER_ALBUM_RE.test(trimmed) || isDiscSubdir(trimmed);
}

export function parseTitleFromFileName(fileName: string): {
  title: string;
  artist?: string;
  trackNumber?: number;
  discNumber?: number;
} {
  const ext = path.extname(fileName);
  const baseName = path.basename(fileName, ext).trim();
  let discNumber: number | undefined;
  let trackNumber: number | undefined;
  let cleaned = baseName;

  const discTrackMatch = cleaned.match(/^(\d{1,2})[-.](\d{1,2})\s*[-._\s]\s*(.+)$/);
  if (discTrackMatch) {
    discNumber = parseInt(discTrackMatch[1], 10);
    trackNumber = parseInt(discTrackMatch[2], 10);
    cleaned = discTrackMatch[3].trim();
  } else {
    const trackMatch = cleaned.match(/^(\d{1,2})\s*[-._\s]\s*(.+)$/);
    if (trackMatch) {
      trackNumber = parseInt(trackMatch[1], 10);
      cleaned = trackMatch[2].trim();
    }
  }

  let artist: string | undefined;
  let title = cleaned;
  const dashSplit = cleaned.split(/\s+-\s+/);
  if (dashSplit.length >= 2) {
    artist = dashSplit[0].trim();
    title = dashSplit.slice(1).join(' - ').trim();
  }

  return {
    title: title || baseName,
    artist,
    trackNumber,
    discNumber,
  };
}

/**
 * Resolve clean search metadata for a track, replacing useless placeholder tags
 * (e.g. "Track01", "未知艺术家", "未知标题", "CD1") with filename/folder hints.
 */
export function resolveEffectiveQueryMeta(
  relativePath: string,
  fileName: string,
  originalMeta: TrackMetadata
): {
  title: string;
  artist?: string;
  album?: string;
} {
  const fromFile = parseTitleFromFileName(fileName);
  const title = !isPlaceholderTitle(originalMeta.title)
    ? originalMeta.title!.trim()
    : fromFile.title;
  const artist = !isPlaceholderArtist(originalMeta.artist)
    ? originalMeta.artist!.trim()
    : fromFile.artist || inferArtistFromRelativePath(relativePath);
  const album = !isPlaceholderAlbum(originalMeta.album)
    ? originalMeta.album!.trim()
    : inferAlbumFromRelativePath(relativePath);

  return { title, artist, album };
}

export function parseDiscSubdir(name: string): number | undefined {
  const match = name.trim().match(DISC_SUBDIR_RE);
  if (!match) return undefined;
  const num = parseInt(match[1], 10);
  return Number.isFinite(num) && num > 0 ? num : undefined;
}

export function isDiscSubdir(name: string): boolean {
  return parseDiscSubdir(name) !== undefined;
}

function cleanFolderName(folder: string): { cleaned: string; year?: number } {
  let year: number | undefined;
  const yearMatch = folder.match(/[\[(【（](\d{4})[\])】）]/);
  if (yearMatch) {
    const parsedYear = parseInt(yearMatch[1], 10);
    if (parsedYear >= 1900 && parsedYear <= 2099) {
      year = parsedYear;
    }
  }

  let cleaned = folder.replace(BRACKET_TAG_RE, '').trim();
  // Strip trailing unbracketed format/quality tokens (e.g. "FLAC", "sacd 24-88 flac")
  let prev = '';
  while (cleaned !== prev) {
    prev = cleaned;
    cleaned = cleaned.replace(TRAILING_FORMAT_RE, '').trim();
  }

  return { cleaned, year };
}

function splitArtistAlbumFolder(folder: string): {
  artist?: string;
  album?: string;
  year?: number;
} {
  const { cleaned, year } = cleanFolderName(folder);
  const dashIdx = cleaned.indexOf(' - ');
  if (dashIdx > 0 && dashIdx < cleaned.length - 3) {
    return {
      artist: cleaned.slice(0, dashIdx).trim() || undefined,
      album: cleaned.slice(dashIdx + 3).trim() || undefined,
      year,
    };
  }
  return {
    album: cleaned || undefined,
    year,
  };
}

/**
 * Infer a clean album title from a track's relative path, skipping CD1/CD2 subfolders.
 */
export function inferAlbumFromRelativePath(relativePath: string): string | undefined {
  const normalized = relativePath.replace(/\\/g, '/');
  const dir = path.posix.dirname(normalized);
  if (!dir || dir === '.') return undefined;

  const segments = dir.split('/').filter(Boolean);
  if (segments.length === 0) return undefined;

  let folder = segments[segments.length - 1];
  if (isDiscSubdir(folder)) {
    if (segments.length < 2) return undefined;
    folder = segments[segments.length - 2];
  }

  return splitArtistAlbumFolder(folder).album;
}

/**
 * Infer an artist name from a track's relative path ("Artist - Album" or "Artist/Album").
 */
export function inferArtistFromRelativePath(relativePath: string): string | undefined {
  const normalized = relativePath.replace(/\\/g, '/');
  const dir = path.posix.dirname(normalized);
  if (!dir || dir === '.') return undefined;

  const segments = dir.split('/').filter(Boolean);
  if (segments.length === 0) return undefined;

  let albumIdx = segments.length - 1;
  if (isDiscSubdir(segments[albumIdx])) {
    if (albumIdx < 1) return undefined;
    albumIdx--;
  }

  const fromAlbumFolder = splitArtistAlbumFolder(segments[albumIdx]).artist;
  if (fromAlbumFolder) return fromAlbumFolder;

  if (albumIdx >= 1) {
    const parent = cleanFolderName(segments[albumIdx - 1]).cleaned;
    if (parent && !isDiscSubdir(parent)) return parent;
  }

  return undefined;
}

/**
 * Parse fallback metadata from filename and directory hierarchy when embedded tags are missing.
 */
export function parseMetadataFromPath(
  filePath: string,
  sourceDir: string
): Partial<TrackMetadata> {
  const ext = path.extname(filePath);
  const baseName = path.basename(filePath, ext).trim();
  const relPath = path.relative(sourceDir, filePath).replace(/\\/g, '/');
  const relDir = path.posix.dirname(relPath);
  const dirParts = relDir === '.' ? [] : relDir.split('/').filter(Boolean);

  let discNumber: number | undefined;
  let trackNumber: number | undefined;
  let cleaned = baseName;

  // Match "1-02 Title" or "1.02 - Title"
  const discTrackMatch = cleaned.match(/^(\d{1,2})[-.](\d{1,2})\s*[-._\s]\s*(.+)$/);
  if (discTrackMatch) {
    discNumber = parseInt(discTrackMatch[1], 10);
    trackNumber = parseInt(discTrackMatch[2], 10);
    cleaned = discTrackMatch[3].trim();
  } else {
    // Match leading track number: "01 - Title", "01. Title", "01 Title"
    const trackMatch = cleaned.match(/^(\d{1,2})\s*[-._\s]\s*(.+)$/);
    if (trackMatch) {
      trackNumber = parseInt(trackMatch[1], 10);
      cleaned = trackMatch[2].trim();
    }
  }

  let artist: string | undefined;
  let title: string = cleaned;

  const dashSplit = cleaned.split(/\s+-\s+/);
  if (dashSplit.length >= 2) {
    artist = dashSplit[0].trim();
    title = dashSplit.slice(1).join(' - ').trim();
  }

  let albumIdx = dirParts.length - 1;
  if (albumIdx >= 0) {
    const dirDisc = parseDiscSubdir(dirParts[albumIdx]);
    if (dirDisc !== undefined) {
      if (discNumber === undefined) discNumber = dirDisc;
      albumIdx--;
    }
  }

  let album: string | undefined;
  let year: number | undefined;
  if (albumIdx >= 0) {
    const parsedFolder = splitArtistAlbumFolder(dirParts[albumIdx]);
    album = parsedFolder.album;
    year = parsedFolder.year;
    if (!artist && parsedFolder.artist) {
      artist = parsedFolder.artist;
    }
    if (!artist && albumIdx >= 1) {
      const parentArtist = cleanFolderName(dirParts[albumIdx - 1]).cleaned;
      if (parentArtist && !isDiscSubdir(parentArtist)) {
        artist = parentArtist;
      }
    }
  }

  return {
    title: title || baseName,
    artist,
    album,
    year,
    trackNumber,
    discNumber,
  };
}
