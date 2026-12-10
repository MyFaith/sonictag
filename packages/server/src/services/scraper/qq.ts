import type { ScrapeCandidate } from '@sonictag/shared';
import {
  buildSearchKeyword,
  fetchJson,
  scoreCandidate,
  type ScrapeQuery,
  type ScraperProvider,
} from './base.js';

interface QQMusicuResponse {
  req_0?: {
    data?: {
      body?: {
        song?: {
          list?: Array<{
            id?: number;
            mid?: string;
            name?: string;
            title?: string;
            interval?: number;
            index_album?: number;
            index_cd?: number;
            time_public?: string;
            singer?: Array<{ name: string }>;
            album?: {
              mid?: string;
              name?: string;
              time_public?: string;
            };
          }>;
        };
      };
    };
  };
}

export const qqScraper: ScraperProvider = {
  id: 'qq',
  async search(query: ScrapeQuery): Promise<ScrapeCandidate[]> {
    const keyword = buildSearchKeyword(query);
    if (!keyword) return [];

    const payload = {
      comm: { ct: 19, cv: 1859, uin: 0 },
      req_0: {
        method: 'DoSearchForQQMusicDesktop',
        module: 'music.search.SearchCgiService',
        param: {
          grp: 1,
          num_per_page: 8,
          page_num: 1,
          query: keyword,
          search_type: 0,
        },
      },
    };

    const data = await fetchJson<QQMusicuResponse>('https://u.y.qq.com/cgi-bin/musicu.fcg', {
      method: 'POST',
      headers: {
        Referer: 'https://y.qq.com/',
        'Content-Type': 'application/json',
      },
      body: JSON.stringify(payload),
    });

    const list = data.req_0?.data?.body?.song?.list ?? [];
    return list
      .map((song): ScrapeCandidate => {
        const title = song.title || song.name || '';
        const artist = (song.singer || []).map((s) => s.name).join(' / ') || 'Unknown Artist';
        const album = song.album?.name || undefined;
        const pubDate = song.time_public || song.album?.time_public || '';
        const yearMatch = pubDate.match(/^(\d{4})/);
        const year = yearMatch ? parseInt(yearMatch[1], 10) : undefined;
        const coverUrl = song.album?.mid
          ? `https://y.gtimg.cn/music/photo_new/T002R800x800M000${song.album.mid}.jpg`
          : undefined;
        const duration = song.interval || undefined;

        const { score, reason } = scoreCandidate(query, {
          title,
          artist,
          album,
          duration,
        });

        const trackId = song.mid || String(song.id || Math.random());
        return {
          id: `qq:${trackId}`,
          sourceId: 'qq',
          sourceTrackId: trackId,
          score,
          matchReason: reason,
          title,
          artist,
          albumArtist: song.singer?.[0]?.name || artist,
          album,
          year,
          trackNumber: song.index_album || undefined,
          discNumber: song.index_cd ? song.index_cd + 1 : 1,
          coverUrl,
          duration,
        };
      })
      .filter((c) => Boolean(c.title))
      .sort((a, b) => b.score - a.score);
  },
};
