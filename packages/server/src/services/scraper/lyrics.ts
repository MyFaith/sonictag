import { SCRAPER_SOURCE_MAP, type ScrapeCandidate } from '@sonictag/shared';
import { fetchJson, titleSimilarity, tokenSimilarity } from './base.js';
import { toSimplified } from './chinese.js';
import { qqScraper } from './qq.js';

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

interface KugouLyricCandidate {
  id?: string;
  accesskey?: string;
  song?: string;
  singer?: string;
  duration?: number;
  score?: number;
}

async function searchKugouLyricCandidates(
  title: string,
  artist?: string,
  durationSec?: number
): Promise<KugouLyricCandidate[]> {
  const keyword = [artist, title].filter(Boolean).join(' - ').trim();
  if (!keyword) return [];
  const durationMs = durationSec ? durationSec * 1000 : '';
  const searchUrl = `http://krcs.kugou.com/search?ver=1&man=yes&client=mobi&keyword=${encodeURIComponent(keyword)}&duration=${durationMs}`;
  const searchData = await fetchJson<{ candidates?: KugouLyricCandidate[] }>(
    searchUrl,
    {},
    4500
  );
  return searchData.candidates ?? [];
}

export async function fetchKugouLyricByQuery(
  title: string,
  artist?: string,
  durationSec?: number
): Promise<string | undefined> {
  try {
    let candidates = await searchKugouLyricCandidates(title, artist, durationSec);
    if (candidates.length === 0) {
      const simpTitle = toSimplified(title) || title;
      const simpArtist = artist ? toSimplified(artist) || artist : undefined;
      if (simpTitle !== title || simpArtist !== artist) {
        candidates = await searchKugouLyricCandidates(simpTitle, simpArtist, durationSec);
      }
    }
    if (candidates.length === 0) return undefined;

    const scored = candidates
      .filter((c) => c.id && c.accesskey)
      .map((c) => {
        const songSim = c.song ? titleSimilarity(title, c.song) : 0.6;
        const durDiffSec =
          durationSec && c.duration ? Math.abs(c.duration / 1000 - durationSec) : 0;
        const durPenalty = durDiffSec > 30 ? 0.35 : durDiffSec > 12 ? 0.1 : 0;
        return {
          c,
          songSim,
          rank: songSim - durPenalty + ((c.score ?? 0) / 100) * 0.15,
        };
      })
      .filter((item) => item.songSim >= 0.45)
      .sort((a, b) => b.rank - a.rank);

    const cand = scored[0]?.c;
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
  artist?: string,
  durationSec?: number
): Promise<string | undefined> {
  try {
    const params = new URLSearchParams({ track_name: title });
    if (artist) params.set('artist_name', artist);
    const data = await fetchJson<
      Array<{
        trackName?: string;
        artistName?: string;
        duration?: number;
        syncedLyrics?: string | null;
        plainLyrics?: string | null;
      }>
    >(
      `https://lrclib.net/api/search?${params.toString()}`,
      { headers: { 'User-Agent': 'SonicTag/1.0.0' } },
      5000
    );
    if (!Array.isArray(data) || data.length === 0) return undefined;

    const queryHasMedleySep = /[+/×]/.test(title);
    const scored = data
      .filter((d) => d.syncedLyrics?.trim() || d.plainLyrics?.trim())
      .map((d) => {
        const trackName = d.trackName?.trim() || '';
        // Reject mashups/medleys like "彩虹 + 軌跡" when querying a single track
        if (!queryHasMedleySep && /\s*[+/×]\s*/.test(trackName)) {
          return { d, score: -1 };
        }
        const tSim = trackName ? titleSimilarity(title, trackName) : 0;
        const aSim =
          artist && d.artistName ? tokenSimilarity(artist, d.artistName) : 0.6;
        if (tSim < 0.55 || (artist && d.artistName && aSim < 0.35)) {
          return { d, score: -1 };
        }
        const durDiff =
          durationSec && d.duration ? Math.abs(d.duration - durationSec) : 0;
        if (durationSec && d.duration && durDiff > 40) {
          return { d, score: -1 };
        }
        const syncedBonus = d.syncedLyrics?.trim() ? 0.25 : 0;
        const durBonus = durationSec && d.duration ? Math.max(0, 0.15 - durDiff * 0.004) : 0;
        return { d, score: tSim + aSim * 0.5 + syncedBonus + durBonus };
      })
      .filter((item) => item.score > 0)
      .sort((a, b) => b.score - a.score);

    const best = scored[0]?.d;
    if (!best) return undefined;
    return cleanLrc(best.syncedLyrics || best.plainLyrics || undefined);
  } catch {
    return undefined;
  }
}

export interface ResolvedLyrics {
  lyrics: string;
  sourceName: string;
}

async function fetchNativeCandidateLyrics(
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

  if (candidate.sourceId === 'qq' && candidate.sourceTrackId) {
    const lrc = await fetchQQLyric(candidate.sourceTrackId);
    if (lrc) return { lyrics: lrc, sourceName: 'QQ音乐' };
  } else if (candidate.sourceId === 'netease' && candidate.sourceTrackId) {
    const lrc = await fetchNeteaseLyric(candidate.sourceTrackId);
    if (lrc) return { lyrics: lrc, sourceName: '网易云音乐' };
  }

  return undefined;
}

/**
 * Enrich a matched candidate with synced/plain lyrics and return where the lyrics came from.
 * Tries the candidate's own platform first, then high-scoring fallback candidates
 * (such as NetEase / QQ in priority order), then Kugou & LRCLIB.
 */
export async function resolveLyricsWithSource(
  candidate: ScrapeCandidate,
  fallbackCandidates: ScrapeCandidate[] = []
): Promise<ResolvedLyrics | undefined> {
  // 1. Native source lyric endpoint on the winning candidate
  const primary = await fetchNativeCandidateLyrics(candidate);
  if (primary) return primary;

  // 2. Native lyric endpoints from other high-confidence candidates (respecting their priority/score)
  for (const alt of fallbackCandidates) {
    if (alt.id === candidate.id) continue;
    if (alt.score < 70) continue;
    if (titleSimilarity(candidate.title, alt.title) < 0.6) continue;
    const altRes = await fetchNativeCandidateLyrics(alt);
    if (altRes) return altRes;
  }

  const primaryArtist = candidate.artist?.split(/\s*[/、,]\s*/)[0]?.trim();

  // 3. If winning source wasn't QQ (e.g. iTunes whole-album match), try QQ Music's official lyric API
  if (candidate.sourceId !== 'qq') {
    try {
      const qqCands = await qqScraper.search({
        title: toSimplified(candidate.title) || candidate.title,
        artist: primaryArtist ? toSimplified(primaryArtist) || primaryArtist : undefined,
        album: candidate.album ? toSimplified(candidate.album) || candidate.album : undefined,
        duration: candidate.duration,
      });
      const bestQQ = qqCands.find(
        (c) =>
          c.score >= 75 &&
          titleSimilarity(candidate.title, c.title) >= 0.65 &&
          (!candidate.duration || !c.duration || Math.abs(c.duration - candidate.duration) <= 15)
      );
      if (bestQQ?.sourceTrackId) {
        const qqLrc = await fetchQQLyric(bestQQ.sourceTrackId);
        if (qqLrc) return { lyrics: qqLrc, sourceName: 'QQ音乐' };
      }
    } catch {
      // Fall through to Kugou / LRCLIB
    }
  }

  // 4. Kugou synced lyric search (very strong for CJK & pop)
  const kugouLrc = await fetchKugouLyricByQuery(
    candidate.title,
    primaryArtist,
    candidate.duration
  );
  if (kugouLrc) return { lyrics: kugouLrc, sourceName: '酷狗音乐' };

  // 5. LRCLIB (open global + CJK synced lyrics database)
  const lrclibLrc = await fetchLrclibLyric(
    candidate.title,
    primaryArtist,
    candidate.duration
  );
  if (lrclibLrc) return { lyrics: lrclibLrc, sourceName: 'LRCLIB' };

  return undefined;
}

export async function resolveLyricsForCandidate(
  candidate: ScrapeCandidate
): Promise<string | undefined> {
  const res = await resolveLyricsWithSource(candidate);
  return res?.lyrics;
}
