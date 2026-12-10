import type { ScrapeCandidate } from '@sonictag/shared';
import {
  buildSearchKeyword,
  fetchJson,
  scoreCandidate,
  type ScrapeQuery,
  type ScraperProvider,
} from './base.js';

interface DeezerSearchResponse {
  data?: Array<{
    id: number;
    title: string;
    duration?: number;
    track_position?: number;
    disk_number?: number;
    artist?: { name: string };
    album?: {
      id: number;
      title: string;
      cover_xl?: string;
      cover_big?: string;
    };
  }>;
}

export const deezerScraper: ScraperProvider = {
  id: 'deezer',
  async search(query: ScrapeQuery): Promise<ScrapeCandidate[]> {
    const keyword = buildSearchKeyword(query);
    if (!keyword) return [];

    const url = `https://api.deezer.com/search?q=${encodeURIComponent(keyword)}&limit=5`;
    const data = await fetchJson<DeezerSearchResponse>(url);
    const items = data.data ?? [];

    return items
      .map((item): ScrapeCandidate => {
        const artist = item.artist?.name || 'Unknown Artist';
        const album = item.album?.title || undefined;
        const duration = item.duration || undefined;
        const coverUrl = item.album?.cover_xl || item.album?.cover_big || undefined;

        const { score, reason } = scoreCandidate(query, {
          title: item.title,
          artist,
          album,
          duration,
        });

        return {
          id: `deezer:${item.id}`,
          sourceId: 'deezer',
          sourceTrackId: String(item.id),
          score,
          matchReason: reason,
          title: item.title,
          artist,
          albumArtist: artist,
          album,
          trackNumber: item.track_position || undefined,
          discNumber: item.disk_number || 1,
          coverUrl,
          duration,
        };
      })
      .sort((a, b) => b.score - a.score);
  },
};
