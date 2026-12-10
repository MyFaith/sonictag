import type { ScrapeCandidate } from '@sonictag/shared';
import {
  buildSearchKeyword,
  fetchJson,
  scoreCandidate,
  type ScrapeQuery,
  type ScraperProvider,
} from './base.js';

interface KugouSearchResponse {
  data?: {
    info?: Array<{
      hash?: string;
      songname?: string;
      singername?: string;
      album_name?: string;
      album_id?: string;
      duration?: number;
      trans_param?: {
        union_cover?: string;
      };
    }>;
  };
}

export const kugouScraper: ScraperProvider = {
  id: 'kugou',
  async search(query: ScrapeQuery): Promise<ScrapeCandidate[]> {
    const keyword = buildSearchKeyword(query);
    if (!keyword) return [];

    const url = `http://mobilecdn.kugou.com/api/v3/search/song?format=json&keyword=${encodeURIComponent(keyword)}&page=1&pagesize=5&showtype=1`;
    const data = await fetchJson<KugouSearchResponse>(url);
    const items = data.data?.info ?? [];

    return items
      .map((item): ScrapeCandidate => {
        const title = item.songname || '';
        const artist = item.singername || 'Unknown Artist';
        const album = item.album_name || undefined;
        const duration = item.duration || undefined;
        const rawCover = item.trans_param?.union_cover;
        const coverUrl = rawCover ? rawCover.replace('{size}', '400') : undefined;

        const { score, reason } = scoreCandidate(query, {
          title,
          artist,
          album,
          duration,
        });

        const id = item.hash || `${title}-${artist}`;
        return {
          id: `kugou:${id}`,
          sourceId: 'kugou',
          sourceTrackId: id,
          score,
          matchReason: reason,
          title,
          artist,
          albumArtist: artist.split(/[、/,]/)[0]?.trim() || artist,
          album,
          coverUrl,
          duration,
        };
      })
      .filter((c) => Boolean(c.title))
      .sort((a, b) => b.score - a.score);
  },
};
