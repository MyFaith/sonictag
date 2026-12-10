import type { ScrapeCandidate } from '@sonictag/shared';
import {
  buildSearchKeyword,
  fetchJson,
  scoreCandidate,
  type ScrapeQuery,
  type ScraperContext,
  type ScraperProvider,
} from './base.js';

interface DiscogsSearchResponse {
  results?: Array<{
    id: number;
    title?: string;
    year?: string | number;
    genre?: string[];
    cover_image?: string;
  }>;
}

export const discogsScraper: ScraperProvider = {
  id: 'discogs',
  async search(query: ScrapeQuery, ctx?: ScraperContext): Promise<ScrapeCandidate[]> {
    const keyword = buildSearchKeyword(query);
    if (!keyword) return [];

    const url = `https://api.discogs.com/database/search?q=${encodeURIComponent(keyword)}&type=release&per_page=5`;
    const headers: Record<string, string> = {
      'User-Agent': 'SonicTag/1.0.0',
    };
    if (ctx?.discogsToken?.trim()) {
      headers.Authorization = `Discogs token=${ctx.discogsToken.trim()}`;
    }

    const data = await fetchJson<DiscogsSearchResponse>(url, { headers });
    const items = data.results ?? [];

    return items
      .map((item): ScrapeCandidate => {
        // Discogs release title format is typically "Artist - Album"
        const rawTitle = item.title || '';
        const parts = rawTitle.split(/\s+-\s+/);
        const artist = parts.length >= 2 ? parts[0].trim() : query.artist || 'Unknown Artist';
        const album = parts.length >= 2 ? parts.slice(1).join(' - ').trim() : rawTitle;
        const title = query.title || album;
        const year = item.year ? parseInt(String(item.year), 10) || undefined : undefined;
        const genre = item.genre?.[0];
        const coverUrl =
          item.cover_image && !item.cover_image.endsWith('spacer.gif')
            ? item.cover_image
            : undefined;

        const { score, reason } = scoreCandidate(query, {
          title,
          artist,
          album,
        });

        return {
          id: `discogs:${item.id}`,
          sourceId: 'discogs',
          sourceTrackId: String(item.id),
          score,
          matchReason: reason,
          title,
          artist,
          albumArtist: artist,
          album,
          year,
          genre,
          coverUrl,
        };
      })
      .sort((a, b) => b.score - a.score);
  },
};
