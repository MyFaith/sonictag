import type { ScrapeCandidate } from '@sonictag/shared';
import {
  buildSearchKeyword,
  fetchText,
  scoreCandidate,
  type ScrapeQuery,
  type ScraperProvider,
} from './base.js';

interface KuwoSearchResponse {
  abslist?: Array<{
    MUSICRID?: string;
    NAME?: string;
    SONGNAME?: string;
    ARTIST?: string;
    ALBUM?: string;
    DURATION?: string;
    web_albumpic_short?: string;
    hts_MVPIC?: string;
  }>;
}

export const kuwoScraper: ScraperProvider = {
  id: 'kuwo',
  async search(query: ScrapeQuery): Promise<ScrapeCandidate[]> {
    const keyword = buildSearchKeyword(query);
    if (!keyword) return [];

    const url = `http://search.kuwo.cn/r.s?all=${encodeURIComponent(keyword)}&ft=music&itemset=web_2013&client=kt&pn=0&rn=5&rformat=json&encoding=utf8`;
    const rawText = await fetchText(url, {
      headers: { Referer: 'http://www.kuwo.cn/' },
    });

    // Kuwo legacy JSON sometimes uses single quotes
    const normalized = rawText.replace(/'/g, '"');
    let parsed: KuwoSearchResponse;
    try {
      parsed = JSON.parse(normalized) as KuwoSearchResponse;
    } catch {
      return [];
    }

    const list = parsed.abslist ?? [];
    return list
      .map((item): ScrapeCandidate => {
        const title = item.SONGNAME || item.NAME || '';
        const artist = (item.ARTIST || 'Unknown Artist').replace(/&/g, ' / ');
        const album = item.ALBUM || undefined;
        const duration = item.DURATION ? parseInt(item.DURATION, 10) || undefined : undefined;
        const coverUrl = item.web_albumpic_short
          ? `https://img4.kuwo.cn/star/albumcover/${item.web_albumpic_short.replace(/^120\//, '500/')}`
          : undefined;

        const { score, reason } = scoreCandidate(query, {
          title,
          artist,
          album,
          duration,
        });

        const rid = (item.MUSICRID || '').replace(/^MUSIC_/, '') || `${title}-${artist}`;
        return {
          id: `kuwo:${rid}`,
          sourceId: 'kuwo',
          sourceTrackId: rid,
          score,
          matchReason: reason,
          title,
          artist,
          albumArtist: artist.split(' / ')[0] || artist,
          album,
          coverUrl,
          duration,
        };
      })
      .filter((c) => Boolean(c.title))
      .sort((a, b) => b.score - a.score);
  },
};
