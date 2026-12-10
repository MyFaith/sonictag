import type { TrackMetadata } from './types.js';

export interface TemplateVariableDef {
  token: string;
  label: string;
  example: string;
  description: string;
}

export const TEMPLATE_VARIABLES: TemplateVariableDef[] = [
  { token: '{albumArtist}', label: '专辑艺术家', example: '周杰伦', description: '优先取专辑艺术家，缺失时回退到艺术家' },
  { token: '{artist}', label: '艺术家', example: '周杰伦', description: '单曲演唱者 / 演奏者' },
  { token: '{album}', label: '专辑名', example: '范特西', description: '所属专辑名称' },
  { token: '{title}', label: '歌曲标题', example: '爱在西元前', description: '歌曲名称' },
  { token: '{year}', label: '发行年份', example: '2001', description: '4位发行年份' },
  { token: '{track}', label: '音轨号', example: '1', description: '专辑内音轨序号' },
  { token: '{track2}', label: '两位音轨号', example: '01', description: '补零后的两位音轨序号' },
  { token: '{disc}', label: '碟片号', example: '1', description: '多碟专辑的碟片编号' },
  { token: '{genre}', label: '流派', example: 'Pop', description: '音乐风格/流派' },
  { token: '{format}', label: '音频格式', example: 'FLAC', description: '大写扩展名（FLAC / MP3 等）' },
];

export interface TemplatePreset {
  id: string;
  name: string;
  pathTemplate: string;
  description: string;
}

export const TEMPLATE_PRESETS: TemplatePreset[] = [
  {
    id: 'plex-navidrome',
    name: 'Navidrome / Plex 标准',
    pathTemplate: '{albumArtist}/{album} ({year})/{track2} - {title}',
    description: '按专辑艺术家与专辑年份分目录，最推荐的媒体库结构',
  },
  {
    id: 'artist-album-full',
    name: '经典完整命名',
    pathTemplate: '{albumArtist}/{year} - {album}/{disc}-{track2}. {artist} - {title}',
    description: '适合多碟专辑与合辑，年份前缀方便按时间排序',
  },
  {
    id: 'genre-grouped',
    name: '按流派分类',
    pathTemplate: '{genre}/{albumArtist}/{album}/{track2} {title}',
    description: '顶层按音乐流派归档，适合跨风格大型曲库',
  },
  {
    id: 'flat-artist',
    name: '扁平单层目录',
    pathTemplate: '{artist}/{artist} - {title}',
    description: '单层歌手目录，适合单曲合集或车载 U 盘播放',
  },
];

export const DEFAULT_FOLDER_TEMPLATE = '{albumArtist}/{album} ({year})';
export const DEFAULT_FILE_TEMPLATE = '{track2} - {title}';
export const DEFAULT_PATH_TEMPLATE = `${DEFAULT_FOLDER_TEMPLATE}/${DEFAULT_FILE_TEMPLATE}`;

/**
 * Sanitize a single path segment so it is valid across macOS/Linux/Windows
 * and cannot escape the target directory.
 */
export function sanitizePathSegment(input: string, fallback = 'Unknown'): string {
  const cleaned = input
    .replace(/[<>:"/\\|?*\u0000-\u001F]/g, '_')
    .replace(/\s+/g, ' ')
    .replace(/^\.+/, '')
    .replace(/\.+$/, '')
    .trim();

  if (!cleaned || cleaned === '.' || cleaned === '..') {
    return fallback;
  }
  return cleaned.slice(0, 180);
}

function buildVariableMap(meta: TrackMetadata, ext: string): Record<string, string> {
  const artist = (meta.artist || '').trim() || 'Unknown Artist';
  const albumArtist = (meta.albumArtist || '').trim() || artist;
  const album = (meta.album || '').trim() || 'Unknown Album';
  const title = (meta.title || '').trim() || 'Unknown Title';
  const year = meta.year ? String(meta.year) : '0000';
  const trackNum = meta.trackNumber && meta.trackNumber > 0 ? meta.trackNumber : 1;
  const discNum = meta.discNumber && meta.discNumber > 0 ? meta.discNumber : 1;
  const genre = (meta.genre || '').trim() || 'Unknown Genre';
  const cleanExt = ext.replace(/^\./, '').toUpperCase() || 'AUDIO';

  return {
    albumArtist,
    artist,
    album,
    title,
    year,
    track: String(trackNum),
    track2: String(trackNum).padStart(2, '0'),
    disc: String(discNum),
    genre,
    format: cleanExt,
  };
}

function replaceVariables(template: string, vars: Record<string, string>): string {
  return template.replace(/\{([a-zA-Z0-9_]+)\}/g, (_match, key: string) => {
    if (!(key in vars)) return '';
    return sanitizePathSegment(vars[key], 'Unknown');
  });
}

export interface RenderedTargetPath {
  folderSegments: string[];
  fileName: string;
  relativePath: string;
}

/**
 * Render a unified path template (e.g. "{albumArtist}/{album} ({year})/{track2} - {title}").
 * Segments separated by "/" become folder segments, and the last segment becomes the filename
 * (with the original audio extension appended automatically).
 */
export function renderPathTemplate(
  pathTemplate: string,
  meta: TrackMetadata,
  ext: string
): RenderedTargetPath {
  const vars = buildVariableMap(meta, ext);
  const normalizedExt = ext.startsWith('.') ? ext.toLowerCase() : `.${ext.toLowerCase()}`;

  const rawSegments = (pathTemplate || DEFAULT_PATH_TEMPLATE)
    .split(/[\\/]+/)
    .map((seg) => seg.trim())
    .filter(Boolean);

  const effectiveSegments =
    rawSegments.length > 0
      ? rawSegments
      : DEFAULT_PATH_TEMPLATE.split('/');

  const rawFolderSegments = effectiveSegments.slice(0, -1);
  const rawFileSegment = effectiveSegments[effectiveSegments.length - 1];

  const folderSegments = rawFolderSegments
    .map((seg) => sanitizePathSegment(replaceVariables(seg, vars), 'Unknown'))
    .filter(Boolean);

  const rawFile = replaceVariables(rawFileSegment, vars);
  const safeBase = sanitizePathSegment(rawFile, sanitizePathSegment(vars.title, 'track'));
  const fileName = `${safeBase}${normalizedExt}`;
  const relativePath = [...folderSegments, fileName].join('/');

  return {
    folderSegments,
    fileName,
    relativePath,
  };
}

/**
 * Legacy helper kept for backward compatibility.
 */
export function renderTargetPath(
  folderTemplate: string,
  fileTemplate: string,
  meta: TrackMetadata,
  ext: string
): RenderedTargetPath {
  const combined = [folderTemplate?.trim(), fileTemplate?.trim()]
    .filter(Boolean)
    .join('/');
  return renderPathTemplate(combined || DEFAULT_PATH_TEMPLATE, meta, ext);
}
