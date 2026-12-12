import type { ScraperSourceId } from './types.js';

export interface ScraperSourceInfo {
  id: ScraperSourceId;
  name: string;
  region: 'cn' | 'intl';
  description: string;
  supportsLyrics: boolean;
  supportsCover: boolean;
  accentColor: string;
}

export const SCRAPER_SOURCES: ScraperSourceInfo[] = [
  {
    id: 'netease',
    name: '网易云音乐',
    region: 'cn',
    description: '华语/日韩/欧美曲库丰富，提供高质量专辑封面与逐行歌词',
    supportsLyrics: true,
    supportsCover: true,
    accentColor: '#E11D48',
  },
  {
    id: 'qq',
    name: 'QQ音乐',
    region: 'cn',
    description: '腾讯系正版曲库，华语流行、港台及影视原声元数据准确',
    supportsLyrics: true,
    supportsCover: true,
    accentColor: '#10B981',
  },
  {
    id: 'kugou',
    name: '酷狗音乐',
    region: 'cn',
    description: '曲库覆盖广，适合补充冷门单曲、翻唱与老歌信息',
    supportsLyrics: true,
    supportsCover: true,
    accentColor: '#0EA5E9',
  },
  {
    id: 'kuwo',
    name: '酷我音乐',
    region: 'cn',
    description: '无损及传统华语专辑信息齐全，响应速度快',
    supportsLyrics: true,
    supportsCover: true,
    accentColor: '#F59E0B',
  },
  {
    id: 'migu',
    name: '咪咕音乐',
    region: 'cn',
    description: '周杰伦等版权曲库完整，补充标准专辑与发行信息',
    supportsLyrics: true,
    supportsCover: true,
    accentColor: '#EC4899',
  },
  {
    id: 'itunes',
    name: 'Apple Music / iTunes',
    region: 'intl',
    description: '全球专辑发行信息规范，高分辨率官方封面与精准流派分类',
    supportsLyrics: false,
    supportsCover: true,
    accentColor: '#F43F5E',
  },
  {
    id: 'musicbrainz',
    name: 'MusicBrainz',
    region: 'intl',
    description: '开源权威音乐元数据数据库，附带 Cover Art Archive 高清封面',
    supportsLyrics: false,
    supportsCover: true,
    accentColor: '#A855F7',
  },
  {
    id: 'deezer',
    name: 'Deezer',
    region: 'intl',
    description: '欧美及电子/独立音乐元数据丰富，API 稳定响应快',
    supportsLyrics: false,
    supportsCover: true,
    accentColor: '#8B5CF6',
  },
  {
    id: 'discogs',
    name: 'Discogs',
    region: 'intl',
    description: '黑胶、CD 实体发行与古典/爵士/独立厂牌精细版本数据库',
    supportsLyrics: false,
    supportsCover: true,
    accentColor: '#64748B',
  },
];

export const DEFAULT_SOURCE_PRIORITY: ScraperSourceId[] = SCRAPER_SOURCES.map(
  (s) => s.id
);

export const DEFAULT_ENABLED_SOURCES: ScraperSourceId[] = [
  'netease',
  'qq',
  'kugou',
  'kuwo',
  'itunes',
];

export const SCRAPER_SOURCE_MAP: Record<ScraperSourceId, ScraperSourceInfo> =
  SCRAPER_SOURCES.reduce(
    (acc, item) => {
      acc[item.id] = item;
      return acc;
    },
    {} as Record<ScraperSourceId, ScraperSourceInfo>
  );
