import type { ScrapeCandidate } from '@sonictag/shared';
import {
  buildSearchKeyword,
  fetchJson,
  scoreCandidate,
  type ScrapeQuery,
  type ScraperProvider,
} from './base.js';

interface ITunesResponse {
  results?: Array<{
    trackId?: number;
    trackName?: string;
    artistName?: string;
    collectionName?: string;
    releaseDate?: string;
    trackNumber?: number;
    trackCount?: number;
    discNumber?: number;
    primaryGenreName?: string;
    artworkUrl100?: string;
    trackTimeMillis?: number;
  }>;
}

export const itunesScraper: ScraperProvider = {
  id: 'itunes',
  async search(query: ScrapeQuery): Promise<ScrapeCandidate[]> {
    const keyword = buildSearchKeyword(query);
    if (!keyword) return [];

    const url = `https://itunes.apple.com/search?term=${encodeURIComponent(keyword)}&media=music&entity=song&limit=5`;
    const data = await fetchJson<ITunesResponse>(url);
    const items = data.results ?? [];

    return items
      .map((item): ScrapeCandidate => {
        const title = item.trackName || '';
        const artist = item.artistName || 'Unknown Artist';
        const album = item.collectionName || undefined;
        const yearMatch = item.releaseDate?.match(/^(\d{4})/);
        const year = yearMatch ? parseInt(yearMatch[1], 10) : undefined;
        const duration = item.trackTimeMillis ? Math.round(item.trackTimeMillis / 1000) : undefined;
        const coverUrl = item.artworkUrl100
          ? item.artworkUrl100.replace(/100x100bb/i, '800x800bb')
          : undefined;

        const { score, reason } = scoreCandidate(query, {
          title,
          artist,
          album,
          duration,
        });

        const id = String(item.trackId || `${title}-${artist}`);
        return {
          id: `itunes:${id}`,
          sourceId: 'itunes',
          sourceTrackId: id,
          score,
          matchReason: reason,
          title,
          artist,
          albumArtist: artist,
          album,
          year,
          trackNumber: item.trackNumber,
          totalTracks: item.trackCount,
          discNumber: item.discNumber || 1,
          genre: item.primaryGenreName,
          coverUrl,
          duration,
        };
      })
      .filter((c) => Boolean(c.title))
      .sort((a, b) => b.score - a.score);
  },
};
