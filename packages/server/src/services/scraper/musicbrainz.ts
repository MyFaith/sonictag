import type { ScrapeCandidate } from '@sonictag/shared';
import {
  fetchJson,
  scoreCandidate,
  type ScrapeQuery,
  type ScraperProvider,
} from './base.js';

interface MBSearchResponse {
  recordings?: Array<{
    id: string;
    title: string;
    length?: number;
    'artist-credit'?: Array<{ name?: string; artist?: { name: string } }>;
    releases?: Array<{
      id: string;
      title: string;
      date?: string;
      'track-count'?: number;
      media?: Array<{
        position?: number;
        track?: Array<{ number?: string }>;
      }>;
    }>;
    tags?: Array<{ name: string; count: number }>;
  }>;
}

export const musicbrainzScraper: ScraperProvider = {
  id: 'musicbrainz',
  async search(query: ScrapeQuery): Promise<ScrapeCandidate[]> {
    const parts: string[] = [];
    if (query.title) parts.push(`recording:"${query.title.replace(/"/g, '')}"`);
    if (query.artist) parts.push(`artist:"${query.artist.replace(/"/g, '')}"`);
    if (query.album) parts.push(`release:"${query.album.replace(/"/g, '')}"`);
    if (parts.length === 0) return [];

    const q = encodeURIComponent(parts.join(' AND '));
    const url = `https://musicbrainz.org/ws/2/recording/?query=${q}&fmt=json&limit=5`;

    const data = await fetchJson<MBSearchResponse>(url, {
      headers: {
        'User-Agent': 'SonicTag/1.0.0 (https://github.com/sonictag/sonictag)',
      },
    });

    const recordings = data.recordings ?? [];
    return recordings
      .map((rec): ScrapeCandidate => {
        const artist =
          (rec['artist-credit'] || [])
            .map((ac) => ac.name || ac.artist?.name)
            .filter(Boolean)
            .join(' / ') || 'Unknown Artist';
        const release = rec.releases?.[0];
        const album = release?.title || undefined;
        const yearMatch = release?.date?.match(/^(\d{4})/);
        const year = yearMatch ? parseInt(yearMatch[1], 10) : undefined;
        const duration = rec.length ? Math.round(rec.length / 1000) : undefined;
        const trackNumStr = release?.media?.[0]?.track?.[0]?.number;
        const trackNumber = trackNumStr ? parseInt(trackNumStr, 10) || undefined : undefined;
        const discNumber = release?.media?.[0]?.position || 1;
        const genre = rec.tags?.sort((a, b) => b.count - a.count)[0]?.name;
        const coverUrl = release?.id
          ? `https://coverartarchive.org/release/${release.id}/front-500`
          : undefined;

        const { score, reason } = scoreCandidate(query, {
          title: rec.title,
          artist,
          album,
          duration,
        });

        return {
          id: `musicbrainz:${rec.id}`,
          sourceId: 'musicbrainz',
          sourceTrackId: rec.id,
          score,
          matchReason: reason,
          title: rec.title,
          artist,
          albumArtist: artist.split(' / ')[0] || artist,
          album,
          year,
          trackNumber,
          totalTracks: release?.['track-count'],
          discNumber,
          genre,
          coverUrl,
          duration,
        };
      })
      .sort((a, b) => b.score - a.score);
  },
};
