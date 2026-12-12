import type { ScrapeCandidate, ScraperSourceId } from '@sonictag/shared';
import { toSimplified } from './chinese.js';

export interface ScrapeQuery {
  title: string;
  artist?: string;
  /** Dynamically resolved aliases (e.g. CJK name for a Latin artist name) */
  artistAliases?: string[];
  album?: string;
  duration?: number;
  /** When true, include album in search keyword for targeted album matching */
  searchWithAlbum?: boolean;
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
  const simplified = toSimplified(str) || str;
  return simplified
    .toLowerCase()
    .replace(/[\s\-_.,'"`()[\]{}【】（）《》·!！?？:：/\\]+/g, ' ')
    .trim();
}

export function tokenSimilarity(a?: string, b?: string): number {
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

const VERSION_TAG_RE =
  /\b(live|remix|remaster(?:ed)?|acoustic|instrumental|inst|karaoke|kala|off\s*vocal|demo|dj|edit|mix|version|ver|ost|cantonese|mandarin|japanese|english|radio)\b|卡拉\s*ok|伴奏|纯音乐|合唱|现场|重制|粤语|国语|日语|版/gi;

const INSTRUMENTAL_MARKER_RE =
  /\b(?:original\s+)?(?:karaoke|kala|instrumental|inst\.?|off\s*vocal)\b|卡拉\s*ok|伴奏|纯音乐/i;

export function isInstrumentalTitle(title?: string): boolean {
  return Boolean(title && INSTRUMENTAL_MARKER_RE.test(title));
}

const YEAR_OR_FORMAT_RE = /^(?:\d{4}|flac|wav|mp3|ape|dsd|aac|alac|sacd|hi-res|\d+bit)$/i;

function splitParentheticalParts(str: string): { main: string; inners: string[] } {
  const inners: string[] = [];
  const main = str
    .replace(/[\[(【（]([^\]\)】）]+)[\])】）]/g, (_m, inner: string) => {
      const trimmed = inner.trim();
      if (trimmed) inners.push(trimmed);
      return ' ';
    })
    .replace(/\s+/g, ' ')
    .trim();
  return { main, inners };
}

/**
 * Bilingual-aware similarity for artist & album names such as
 * "Jay Chou (周杰倫)" vs "周杰伦" or "Huo Yuan Chia (霍元甲)" vs "霍元甲".
 */
export function bilingualSimilarity(a?: string, b?: string): number {
  const direct = tokenSimilarity(a, b);
  if (!a || !b) return direct;

  const pa = splitParentheticalParts(a);
  const pb = splitParentheticalParts(b);
  const partsA = [pa.main, ...pa.inners.filter((s) => !YEAR_OR_FORMAT_RE.test(s))].filter(Boolean);
  const partsB = [pb.main, ...pb.inners.filter((s) => !YEAR_OR_FORMAT_RE.test(s))].filter(Boolean);

  let best = direct;
  for (const sa of partsA) {
    for (const sb of partsB) {
      const sim = tokenSimilarity(sa, sb);
      // Cap parenthetical/partial matches below 0.90 so an exact full match (1.0) always wins
      const adjusted = sim >= 0.99 ? 0.9 : sim * 0.88;
      if (adjusted > best) best = adjusted;
    }
  }
  return best;
}

/**
 * Version-aware title similarity that compares core titles separately from
 * parenthetical version tags like "(Cantonese Live Version)" vs "(Live)".
 */
export function titleSimilarity(queryTitle?: string, candidateTitle?: string): number {
  const direct = tokenSimilarity(queryTitle, candidateTitle);
  if (!queryTitle || !candidateTitle) return direct;

  const pa = splitParentheticalParts(queryTitle);
  const pb = splitParentheticalParts(candidateTitle);
  const coreA = pa.main || queryTitle;
  const coreB = pb.main || candidateTitle;
  const coreSim = tokenSimilarity(coreA, coreB);

  if (coreSim < 0.6) {
    return Math.max(direct, coreSim);
  }

  const extractVersionTags = (s: string): Set<string> => {
    const tags = new Set<string>();
    const matches = s.toLowerCase().match(VERSION_TAG_RE);
    if (matches) {
      for (const raw of matches) {
        const m = raw.replace(/\s+/g, '');
        if (
          m === 'ver' ||
          m === 'version' ||
          m === 'cantonese' ||
          m === 'mandarin' ||
          m === 'japanese' ||
          m === 'english'
        ) {
          continue;
        }
        if (
          m === 'karaoke' ||
          m === 'kala' ||
          m === 'instrumental' ||
          m === 'inst' ||
          m === 'offvocal' ||
          m === '卡拉ok' ||
          m === '伴奏' ||
          m === '纯音乐'
        ) {
          tags.add('instrumental');
        } else if (m === '现场') {
          tags.add('live');
        } else if (m === 'remastered' || m === '重制') {
          tags.add('remaster');
        } else {
          tags.add(m);
        }
      }
    }
    return tags;
  };

  const tagsA = extractVersionTags(queryTitle);
  const tagsB = extractVersionTags(candidateTitle);

  let versionFactor = 1;
  if (tagsA.size > 0 && tagsB.size > 0) {
    let shared = 0;
    for (const t of tagsA) {
      if (tagsB.has(t)) shared++;
    }
    versionFactor = shared > 0 ? 1 : 0.9;
  } else if (tagsA.size > 0 || tagsB.size > 0) {
    versionFactor = 0.92;
  }

  return Math.max(direct, coreSim * versionFactor);
}

export function scoreCandidate(
  query: ScrapeQuery,
  candidate: Pick<ScrapeCandidate, 'title' | 'artist' | 'album' | 'duration'>
): { score: number; reason: string } {
  const titleSim = titleSimilarity(query.title, candidate.title);

  const artistTerms = [query.artist, ...(query.artistAliases || [])].filter(
    (v): v is string => Boolean(v?.trim())
  );
  let artistSim = 0.6;
  if (artistTerms.length > 0) {
    artistSim = candidate.artist
      ? Math.max(...artistTerms.map((term) => bilingualSimilarity(term, candidate.artist)))
      : 0;
  }

  const hasQueryAlbum = Boolean(query.album?.trim());
  const hasCandidateAlbum = Boolean(candidate.album?.trim());
  const albumSim = hasQueryAlbum
    ? hasCandidateAlbum
      ? bilingualSimilarity(query.album, candidate.album)
      : 0
    : 0.5;

  let durationBonus = 0;
  if (query.duration && candidate.duration) {
    const diff = Math.abs(query.duration - candidate.duration);
    if (diff <= 3) durationBonus = 8;
    else if (diff <= 8) durationBonus = 4;
    else if (diff > 30) durationBonus = -12;
  }

  let rawScore: number;
  if (hasQueryAlbum) {
    rawScore = titleSim * 44 + artistSim * 26 + albumSim * 22 + durationBonus;
    if (!hasCandidateAlbum) {
      // Do not let album-less singles beat an actual album match
      rawScore -= 6;
    } else if (albumSim < 0.35) {
      // Penalize clear album mismatch so we don't early-exit on compilation/other-album hits
      rawScore -= 14;
    }
  } else {
    rawScore = titleSim * 52 + artistSim * 28 + albumSim * 14 + durationBonus;
  }

  // Strongly penalize clear title mismatch when title was specified in query
  if (query.title?.trim() && titleSim < 0.25) {
    rawScore -= 35;
  }

  // Strongly penalize clear artist mismatch when artist was specified in query
  if (artistTerms.length > 0 && candidate.artist && artistSim < 0.25) {
    rawScore -= 25;
  }

  // Strongly penalize vocal vs instrumental/karaoke mismatch
  if (
    query.title?.trim() &&
    candidate.title?.trim() &&
    isInstrumentalTitle(query.title) !== isInstrumentalTitle(candidate.title)
  ) {
    rawScore -= 22;
  }

  const score = Math.max(0, Math.min(100, Math.round(rawScore)));

  const reasons: string[] = [];
  if (titleSim >= 0.9) reasons.push('标题精确');
  else if (titleSim >= 0.6) reasons.push('标题相近');
  if (artistTerms.length > 0 && artistSim >= 0.8) reasons.push('歌手匹配');
  if (hasQueryAlbum && hasCandidateAlbum && albumSim >= 0.75) reasons.push('专辑一致');
  if (durationBonus >= 4) reasons.push('时长吻合');

  return {
    score,
    reason: reasons.length > 0 ? reasons.join(' · ') : '模糊匹配',
  };
}

export function buildSearchKeyword(query: ScrapeQuery): string {
  let title = query.title?.trim() || '';
  if (title && /[\u4e00-\u9fff]/.test(title)) {
    const latinInstRe =
      /[\[(【（]?\s*\b(?:original\s+)?(?:karaoke|kala|instrumental|inst\.?|off\s*vocal)\b\s*[\])】）]?/i;
    if (latinInstRe.test(title)) {
      const stripped = title
        .replace(new RegExp(latinInstRe.source, 'gi'), ' ')
        .replace(/\s+/g, ' ')
        .trim();
      title = `${toSimplified(stripped) || stripped} 伴奏`;
    }
  }
  const artist = query.artist ? toSimplified(query.artist) || query.artist : undefined;
  const album = query.album ? toSimplified(query.album) || query.album : undefined;
  return [title, artist, album].filter(Boolean).join(' ').trim();
}
