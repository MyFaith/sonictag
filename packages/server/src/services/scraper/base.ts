import type { ScrapeCandidate, ScraperSourceId } from '@sonictag/shared';

export interface ScrapeQuery {
  title: string;
  artist?: string;
  album?: string;
  duration?: number;
}

export interface ScraperContext {
  discogsToken?: string;
}

export interface ScraperProvider {
  id: ScraperSourceId;
  search(query: ScrapeQuery, ctx?: ScraperContext): Promise<ScrapeCandidate[]>;
}

const DEFAULT_HEADERS: Record<string, string> = {
  'User-Agent':
    'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/133.0.0.0 Safari/537.36',
  Accept: 'application/json, text/plain, */*',
};

export async function fetchJson<T>(
  url: string,
  init: RequestInit = {},
  timeoutMs = 7000
): Promise<T> {
  const res = await fetch(url, {
    ...init,
    headers: {
      ...DEFAULT_HEADERS,
      ...(init.headers as Record<string, string> | undefined),
    },
    signal: AbortSignal.timeout(timeoutMs),
  });
  if (!res.ok) {
    throw new Error(`HTTP ${res.status} for ${url}`);
  }
  return (await res.json()) as T;
}

export async function fetchText(
  url: string,
  init: RequestInit = {},
  timeoutMs = 7000
): Promise<string> {
  const res = await fetch(url, {
    ...init,
    headers: {
      ...DEFAULT_HEADERS,
      ...(init.headers as Record<string, string> | undefined),
    },
    signal: AbortSignal.timeout(timeoutMs),
  });
  if (!res.ok) {
    throw new Error(`HTTP ${res.status} for ${url}`);
  }
  return await res.text();
}

export function normalizeText(str?: string): string {
  if (!str) return '';
  return str
    .toLowerCase()
    .replace(/[\s\-_.,'"`()[\]{}【】（）《》·!！?？:：/\\]+/g, ' ')
    .trim();
}

function tokenSimilarity(a: string, b: string): number {
  const na = normalizeText(a);
  const nb = normalizeText(b);
  if (!na || !nb) return 0;
  if (na === nb) return 1;
  if (na.includes(nb) || nb.includes(na)) {
    const ratio = Math.min(na.length, nb.length) / Math.max(na.length, nb.length);
    return 0.72 + ratio * 0.25;
  }

  // Character bigram Jaccard (works well for both CJK and Latin)
  const bigrams = (s: string): Set<string> => {
    const compact = s.replace(/\s+/g, '');
    const set = new Set<string>();
    if (compact.length < 2) {
      set.add(compact);
      return set;
    }
    for (let i = 0; i < compact.length - 1; i++) {
      set.add(compact.slice(i, i + 2));
    }
    return set;
  };

  const sa = bigrams(na);
  const sb = bigrams(nb);
  let inter = 0;
  for (const item of sa) {
    if (sb.has(item)) inter++;
  }
  const union = sa.size + sb.size - inter;
  return union === 0 ? 0 : inter / union;
}

export function scoreCandidate(
  query: ScrapeQuery,
  candidate: Pick<ScrapeCandidate, 'title' | 'artist' | 'album' | 'duration'>
): { score: number; reason: string } {
  const titleSim = tokenSimilarity(query.title, candidate.title);
  const artistSim = query.artist ? tokenSimilarity(query.artist, candidate.artist) : 0.6;
  const albumSim =
    query.album && candidate.album ? tokenSimilarity(query.album, candidate.album) : 0.5;

  let durationBonus = 0;
  if (query.duration && candidate.duration) {
    const diff = Math.abs(query.duration - candidate.duration);
    if (diff <= 3) durationBonus = 8;
    else if (diff <= 8) durationBonus = 4;
    else if (diff > 30) durationBonus = -12;
  }

  const rawScore = titleSim * 52 + artistSim * 28 + albumSim * 14 + durationBonus;
  const score = Math.max(0, Math.min(100, Math.round(rawScore)));

  const reasons: string[] = [];
  if (titleSim >= 0.9) reasons.push('标题精确');
  else if (titleSim >= 0.6) reasons.push('标题相近');
  if (query.artist && artistSim >= 0.8) reasons.push('歌手匹配');
  if (query.album && candidate.album && albumSim >= 0.75) reasons.push('专辑一致');
  if (durationBonus >= 4) reasons.push('时长吻合');

  return {
    score,
    reason: reasons.length > 0 ? reasons.join(' · ') : '模糊匹配',
  };
}

export function buildSearchKeyword(query: ScrapeQuery): string {
  return [query.title, query.artist].filter(Boolean).join(' ').trim();
}
