import { fetchJson, normalizeText } from './base.js';
import { toSimplified } from './chinese.js';

interface MbArtistSearchResponse {
  artists?: Array<{
    id: string;
    name: string;
    score?: number;
    aliases?: Array<{
      name: string;
      locale?: string | null;
      primary?: boolean | null;
    }>;
  }>;
}

const CJK_RE = /[\u4e00-\u9fff\u3040-\u30ff\uac00-\ud7af]/;
const HAN_RE = /[\u4e00-\u9fff]/;

const aliasCache = new Map<string, string[]>();

export function containsCjk(text?: string): boolean {
  return Boolean(text && CJK_RE.test(text));
}

/**
 * Dynamically resolve localized/CJK artist aliases (e.g. "Alan Tam" -> ["谭咏麟"])
 * via MusicBrainz Artist API without any hardcoded artist table.
 */
export async function resolveDynamicArtistAliases(artistName?: string): Promise<string[]> {
  const clean = artistName?.trim();
  if (!clean || containsCjk(clean)) return [];

  const cacheKey = normalizeText(clean);
  if (!cacheKey) return [];
  if (aliasCache.has(cacheKey)) {
    return aliasCache.get(cacheKey)!;
  }

  try {
    const url = `https://musicbrainz.org/ws/2/artist?query=${encodeURIComponent(clean)}&fmt=json&limit=3`;
    const data = await fetchJson<MbArtistSearchResponse>(
      url,
      {
        headers: {
          'User-Agent': 'SonicTag/1.0 (https://github.com/MyFaith/sonictag)',
        },
      },
      5000
    );

    const found = new Set<string>();
    const topArtist = (data.artists || []).find((a) => (a.score ?? 0) >= 85);
    if (topArtist) {
      if (HAN_RE.test(topArtist.name)) {
        found.add(toSimplified(topArtist.name) || topArtist.name);
      }
      for (const alias of topArtist.aliases || []) {
        if (!alias.name) continue;
        if (HAN_RE.test(alias.name) || alias.locale?.startsWith('zh')) {
          found.add(toSimplified(alias.name) || alias.name);
        }
      }
    }

    const result = Array.from(found).slice(0, 3);
    aliasCache.set(cacheKey, result);
    return result;
  } catch {
    aliasCache.set(cacheKey, []);
    return [];
  }
}
