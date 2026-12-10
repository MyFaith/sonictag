import { SCRAPER_SOURCE_MAP, type ScrapeCandidate } from '@sonictag/shared';
import { fetchJson } from './base.js';

function decodeHtmlEntities(input: string): string {
  return input
    .replace(/&#(\d+);/g, (_m, code) => String.fromCharCode(Number(code)))
    .replace(/&apos;/g, "'")
    .replace(/&quot;/g, '"')
    .replace(/&amp;/g, '&')
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>');
}

function cleanLrc(raw?: string): string | undefined {
  if (!raw) return undefined;
  const cleaned = decodeHtmlEntities(raw).replace(/^\uFEFF/, '').trim();
  // Filter out instrumental-only placeholders or empty results
  if (cleaned.length < 15) return undefined;
  return cleaned;
}

export async function fetchNeteaseLyric(songId: string): Promise<string | undefined> {
  try {
    const data = await fetchJson<{ lrc?: { lyric?: string } }>(
      `https://music.163.com/api/song/lyric?id=${encodeURIComponent(songId)}&lv=1&kv=1&tv=-1`,
      { headers: { Referer: 'https://music.163.com/' } },
      4500
    );
    return cleanLrc(data.lrc?.lyric);
  } catch {
    return undefined;
  }
}

export async function fetchQQLyric(songMid: string): Promise<string | undefined> {
  try {
    const data = await fetchJson<{ lyric?: string }>(
      `https://c.y.qq.com/lyric/fcgi-bin/fcg_query_lyric_new.fcg?songmid=${encodeURIComponent(songMid)}&format=json&nobase64=1`,
      { headers: { Referer: 'https://y.qq.com/' } },
      4500
    );
    return cleanLrc(data.lyric);
  } catch {
    return undefined;
  }
}

export async function fetchKugouLyricByQuery(
  title: string,
  artist?: string,
  durationSec?: number
): Promise<string | undefined> {
  try {
    const keyword = [artist, title].filter(Boolean).join(' - ').trim();
    if (!keyword) return undefined;
    const durationMs = durationSec ? durationSec * 1000 : '';
    const searchUrl = `http://krcs.kugou.com/search?ver=1&man=yes&client=mobi&keyword=${encodeURIComponent(keyword)}&duration=${durationMs}`;
    const searchData = await fetchJson<{
      candidates?: Array<{ id?: string; accesskey?: string }>;
    }>(searchUrl, {}, 4500);

    const cand = searchData.candidates?.[0];
    if (!cand?.id || !cand?.accesskey) return undefined;

    const dlUrl = `http://lyrics.kugou.com/download?ver=1&client=pc&id=${encodeURIComponent(cand.id)}&accesskey=${encodeURIComponent(cand.accesskey)}&fmt=lrc&charset=utf8`;
    const dlData = await fetchJson<{ content?: string }>(dlUrl, {}, 4500);
    if (!dlData.content) return undefined;
    const decoded = Buffer.from(dlData.content, 'base64').toString('utf8');
    return cleanLrc(decoded);
  } catch {
    return undefined;
  }
}

export async function fetchLrclibLyric(
  title: string,
  artist?: string
): Promise<string | undefined> {
  try {
    const params = new URLSearchParams({ track_name: title });
    if (artist) params.set('artist_name', artist);
    const data = await fetchJson<
      Array<{ syncedLyrics?: string | null; plainLyrics?: string | null }>
    >(
      `https://lrclib.net/api/search?${params.toString()}`,
      { headers: { 'User-Agent': 'SonicTag/1.0.0' } },
      5000
    );
    if (!Array.isArray(data) || data.length === 0) return undefined;
    const synced = data.find((d) => d.syncedLyrics?.trim())?.syncedLyrics;
    const plain = data.find((d) => d.plainLyrics?.trim())?.plainLyrics;
    return cleanLrc(synced || plain || undefined);
  } catch {
    return undefined;
  }
}

export interface ResolvedLyrics {
  lyrics: string;
  sourceName: string;
}

/**
 * Enrich a matched candidate with synced/plain lyrics and return where the lyrics came from.
 * Tries the candidate's own platform first, then falls back to Kugou & LRCLIB
 * so tracks matched via MusicBrainz / iTunes / Deezer / Migu still get lyrics!
 */
export async function resolveLyricsWithSource(
  candidate: ScrapeCandidate
): Promise<ResolvedLyrics | undefined> {
  if (candidate.lyrics?.trim()) {
    const cleaned = cleanLrc(candidate.lyrics);
    if (cleaned) {
      return {
        lyrics: cleaned,
        sourceName: SCRAPER_SOURCE_MAP[candidate.sourceId]?.name || candidate.sourceId,
      };
    }
  }

  // 1. Native source lyric endpoint
  if (candidate.sourceId === 'qq' && candidate.sourceTrackId) {
    const lrc = await fetchQQLyric(candidate.sourceTrackId);
    if (lrc) return { lyrics: lrc, sourceName: 'QQ音乐' };
  } else if (candidate.sourceId === 'netease' && candidate.sourceTrackId) {
    const lrc = await fetchNeteaseLyric(candidate.sourceTrackId);
    if (lrc) return { lyrics: lrc, sourceName: '网易云音乐' };
  }

  const primaryArtist = candidate.artist?.split(/\s*[/、,]\s*/)[0]?.trim();

  // 2. Kugou synced lyric search (very strong for CJK & pop)
  const kugouLrc = await fetchKugouLyricByQuery(
    candidate.title,
    primaryArtist,
    candidate.duration
  );
  if (kugouLrc) return { lyrics: kugouLrc, sourceName: '酷狗音乐' };

  // 3. LRCLIB (open global + CJK synced lyrics database)
  const lrclibLrc = await fetchLrclibLyric(candidate.title, primaryArtist);
  if (lrclibLrc) return { lyrics: lrclibLrc, sourceName: 'LRCLIB' };

  return undefined;
}

export async function resolveLyricsForCandidate(
  candidate: ScrapeCandidate
): Promise<string | undefined> {
  const res = await resolveLyricsWithSource(candidate);
  return res?.lyrics;
}
