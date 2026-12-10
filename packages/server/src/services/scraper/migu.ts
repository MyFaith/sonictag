import type { ScrapeCandidate } from '@sonictag/shared';
import {
  buildSearchKeyword,
  fetchJson,
  scoreCandidate,
  type ScrapeQuery,
  type ScraperProvider,
} from './base.js';

interface MiguSearchResponse {
  songResultData?: {
    result?: Array<{
      id?: string;
      copyrightId?: string;
      name?: string;
      singers?: Array<{ name: string }>;
      albums?: Array<{ name: string }>;
      imgItems?: Array<{ img?: string }>;
      lyricUrl?: string;
    }>;
  };
}

export const miguScraper: ScraperProvider = {
  id: 'migu',
  async search(query: ScrapeQuery): Promise<ScrapeCandidate[]> {
    const keyword = buildSearchKeyword(query);
    if (!keyword) return [];

    const url = `https://pd.musicapp.migu.cn/MIGUM3.0/v1.0/content/search_all.do?text=${encodeURIComponent(keyword)}&pageNo=1&pageSize=5&searchSwitch=%7B%22song%22%3A1%7D`;
    const data = await fetchJson<MiguSearchResponse>(url, {
      headers: {
        Referer: 'https://music.migu.cn/',
        channel: '0146951',
      },
    });

    const items = data.songResultData?.result ?? [];
    return items
      .map((item): ScrapeCandidate => {
        const title = item.name || '';
        const artist = (item.singers || []).map((s) => s.name).join(' / ') || 'Unknown Artist';
        const album = item.albums?.[0]?.name || undefined;
        const coverUrl = item.imgItems?.[item.imgItems.length - 1]?.img || undefined;

        const { score, reason } = scoreCandidate(query, {
          title,
          artist,
          album,
        });

        const id = item.copyrightId || item.id || `${title}-${artist}`;
        return {
          id: `migu:${id}`,
          sourceId: 'migu',
          sourceTrackId: id,
          score,
          matchReason: reason,
          title,
          artist,
          albumArtist: item.singers?.[0]?.name || artist,
          album,
          coverUrl,
        };
      })
      .filter((c) => Boolean(c.title))
      .sort((a, b) => b.score - a.score);
  },
};
