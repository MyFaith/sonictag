import type { ScrapeCandidate } from '@sonictag/shared';
import {
  buildSearchKeyword,
  fetchJson,
  scoreCandidate,
  type ScrapeQuery,
  type ScraperProvider,
} from './base.js';

interface NeteaseSearchResponse {
  result?: {
    songs?: Array<{
      id: number;
      name: string;
      dt?: number;
      no?: number;
      cd?: string;
      ar?: Array<{ name: string }>;
      al?: {
        id: number;
        name: string;
        picUrl?: string;
      };
      publishTime?: number;
    }>;
  };
}

interface NeteaseLyricResponse {
  lrc?: { lyric?: string };
}

async function fetchNeteaseLyrics(songId: number): Promise<string | undefined> {
  try {
    const data = await fetchJson<NeteaseLyricResponse>(
      `https://music.163.com/api/song/lyric?id=${songId}&lv=1&kv=1&tv=-1`,
      {
        headers: { Referer: 'https://music.163.com/' },
      },
      4500
    );
    return data.lrc?.lyric?.trim() || undefined;
  } catch {
    return undefined;
  }
}

export const neteaseScraper: ScraperProvider = {
  id: 'netease',
  async search(query: ScrapeQuery): Promise<ScrapeCandidate[]> {
    const keyword = buildSearchKeyword(query);
    if (!keyword) return [];

    const url = `https://music.163.com/api/cloudsearch/pc?s=${encodeURIComponent(keyword)}&type=1&limit=5&offset=0`;
    const data = await fetchJson<NeteaseSearchResponse>(url, {
      method: 'POST',
      headers: {
        Referer: 'https://music.163.com/',
        'Content-Type': 'application/x-www-form-urlencoded',
      },
    });

    const songs = data.result?.songs ?? [];
    const results: ScrapeCandidate[] = [];

    for (let i = 0; i < songs.length; i++) {
      const song = songs[i];
      const artist = (song.ar || []).map((a) => a.name).join(' / ') || 'Unknown Artist';
      const album = song.al?.name || undefined;
      const duration = song.dt ? Math.round(song.dt / 1000) : undefined;
      const year =
        song.publishTime && song.publishTime > 0
          ? new Date(song.publishTime).getUTCFullYear()
          : undefined;
      const discNumber = song.cd ? parseInt(song.cd, 10) || 1 : 1;

      const { score, reason } = scoreCandidate(query, {
        title: song.name,
        artist,
        album,
        duration,
      });

      const lyrics = i === 0 ? await fetchNeteaseLyrics(song.id) : undefined;

      results.push({
        id: `netease:${song.id}`,
        sourceId: 'netease',
        sourceTrackId: String(song.id),
        score,
        matchReason: reason,
        title: song.name,
        artist,
        albumArtist: song.ar?.[0]?.name || artist,
        album,
        year,
        trackNumber: song.no || undefined,
        discNumber,
        coverUrl: song.al?.picUrl ? `${song.al.picUrl}?param=800y800` : undefined,
        lyrics,
        duration,
      });
    }

    return results.sort((a, b) => b.score - a.score);
  },
};
