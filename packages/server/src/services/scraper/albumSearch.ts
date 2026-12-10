import type { ScrapeCandidate, ScraperSourceId, TrackRecord } from '@sonictag/shared';
import { fetchJson, tokenSimilarity } from './base.js';

export interface AlbumTrackEntry {
  sourceTrackId: string;
  title: string;
  artist: string;
  duration?: number;
  trackNumber: number;
  discNumber?: number;
}

export interface AlbumReleaseResult {
  sourceId: ScraperSourceId;
  albumId: string;
  albumTitle: string;
  albumArtist: string;
  year?: number;
  genre?: string;
  coverUrl?: string;
  tracks: AlbumTrackEntry[];
}

interface NeteaseAlbumSearchResp {
  result?: {
    albums?: Array<{
      id: number;
      name: string;
      artist?: { name?: string };
      artists?: Array<{ name?: string }>;
      publishTime?: number;
      picUrl?: string;
    }>;
  };
}

interface NeteaseAlbumDetailResp {
  album?: {
    id: number;
    name: string;
    artist?: { name?: string };
    artists?: Array<{ name?: string }>;
    publishTime?: number;
    picUrl?: string;
  };
  songs?: Array<{
    id: number;
    name: string;
    ar?: Array<{ name: string }>;
    dt?: number;
    no?: number;
    cd?: string;
  }>;
}

interface QQAlbumSearchResp {
  req_0?: {
    data?: {
      body?: {
        album?: {
          list?: Array<{
            albumID?: number;
            albumMID?: string;
            albumName?: string;
            singerName?: string;
            publicTime?: string;
          }>;
        };
      };
    };
  };
}

interface QQAlbumSongsResp {
  req_0?: {
    data?: {
      albumInfo?: {
        albumName?: string;
        singerName?: string;
        publicTime?: string;
      };
      songList?: Array<{
        songInfo?: {
          id?: number;
          mid?: string;
          name?: string;
          title?: string;
          singer?: Array<{ name: string }>;
          interval?: number;
          index_album?: number;
          index_cd?: number;
        };
      }>;
    };
  };
}

interface ITunesAlbumSearchResp {
  results?: Array<{
    wrapperType?: string;
    kind?: string;
    collectionId?: number;
    collectionName?: string;
    artistName?: string;
    releaseDate?: string;
    primaryGenreName?: string;
    artworkUrl100?: string;
    trackId?: number;
    trackName?: string;
    trackNumber?: number;
    discNumber?: number;
    trackTimeMillis?: number;
  }>;
}

async function searchNeteaseAlbums(keyword: string): Promise<AlbumReleaseResult[]> {
  try {
    const url = `https://music.163.com/api/cloudsearch/pc?s=${encodeURIComponent(keyword)}&type=10&limit=4&offset=0`;
    const data = await fetchJson<NeteaseAlbumSearchResp>(url, {
      method: 'POST',
      headers: {
        Referer: 'https://music.163.com/',
        'Content-Type': 'application/x-www-form-urlencoded',
      },
    });

    const albums = data.result?.albums ?? [];
    const results: AlbumReleaseResult[] = [];
    for (const alb of albums.slice(0, 3)) {
      try {
        const detail = await fetchJson<NeteaseAlbumDetailResp>(
          `https://music.163.com/api/v1/album/${alb.id}`,
          { headers: { Referer: 'https://music.163.com/' } }
        );
        const songs = detail.songs ?? [];
        if (songs.length === 0) continue;
        const info = detail.album || alb;
        const albumArtist =
          info.artist?.name ||
          (info.artists || []).map((a) => a.name).filter(Boolean).join(' / ') ||
          'Unknown Artist';
        const year =
          info.publishTime && info.publishTime > 0
            ? new Date(info.publishTime).getUTCFullYear()
            : undefined;

        results.push({
          sourceId: 'netease',
          albumId: String(alb.id),
          albumTitle: info.name || alb.name,
          albumArtist,
          year,
          coverUrl: info.picUrl || alb.picUrl,
          tracks: songs.map((s, idx) => ({
            sourceTrackId: String(s.id),
            title: s.name,
            artist: (s.ar || []).map((a) => a.name).join(' / ') || albumArtist,
            duration: s.dt ? Math.round(s.dt / 1000) : undefined,
            trackNumber: s.no && s.no > 0 ? s.no : idx + 1,
            discNumber: s.cd ? parseInt(s.cd, 10) || 1 : 1,
          })),
        });
      } catch {
        // Ignore single album detail failure
      }
    }
    return results;
  } catch {
    return [];
  }
}

async function searchQQAlbums(keyword: string): Promise<AlbumReleaseResult[]> {
  try {
    const searchPayload = {
      comm: { ct: 19, cv: 1859, uin: 0 },
      req_0: {
        method: 'DoSearchForQQMusicDesktop',
        module: 'music.search.SearchCgiService',
        param: {
          grp: 1,
          num_per_page: 4,
          page_num: 1,
          query: keyword,
          search_type: 8,
        },
      },
    };
    const searchData = await fetchJson<QQAlbumSearchResp>(
      'https://u.y.qq.com/cgi-bin/musicu.fcg',
      {
        method: 'POST',
        headers: {
          Referer: 'https://y.qq.com/',
          'Content-Type': 'application/json',
        },
        body: JSON.stringify(searchPayload),
      }
    );

    const albums = searchData.req_0?.data?.body?.album?.list ?? [];
    const results: AlbumReleaseResult[] = [];
    for (const alb of albums.slice(0, 3)) {
      if (!alb.albumMID) continue;
      try {
        const songPayload = {
          comm: { ct: 24, cv: 10000 },
          req_0: {
            module: 'music.musichallAlbum.AlbumSongList',
            method: 'GetAlbumSongList',
            param: { albumMid: alb.albumMID, begin: 0, num: 60, order: 2 },
          },
        };
        const songData = await fetchJson<QQAlbumSongsResp>(
          'https://u.y.qq.com/cgi-bin/musicu.fcg',
          {
            method: 'POST',
            headers: {
              Referer: 'https://y.qq.com/',
              'Content-Type': 'application/json',
            },
            body: JSON.stringify(songPayload),
          }
        );
        const list = songData.req_0?.data?.songList ?? [];
        if (list.length === 0) continue;
        const yearMatch = (alb.publicTime || '').match(/^(\d{4})/);
        const year = yearMatch ? parseInt(yearMatch[1], 10) : undefined;
        const albumArtist = alb.singerName || 'Unknown Artist';

        results.push({
          sourceId: 'qq',
          albumId: alb.albumMID,
          albumTitle: alb.albumName || '',
          albumArtist,
          year,
          coverUrl: `https://y.gtimg.cn/music/photo_new/T002R800x800M000${alb.albumMID}.jpg`,
          tracks: list
            .map((item, idx) => item.songInfo)
            .filter((s): s is NonNullable<typeof s> => Boolean(s))
            .map((s, idx) => ({
              sourceTrackId: s.mid || String(s.id || idx),
              title: s.title || s.name || '',
              artist: (s.singer || []).map((a) => a.name).join(' / ') || albumArtist,
              duration: s.interval || undefined,
              trackNumber: s.index_album && s.index_album > 0 ? s.index_album : idx + 1,
              discNumber: s.index_cd && s.index_cd > 0 ? s.index_cd : 1,
            })),
        });
      } catch {
        // Ignore single album detail failure
      }
    }
    return results;
  } catch {
    return [];
  }
}

async function searchITunesAlbums(
  keyword: string,
  country = 'hk'
): Promise<AlbumReleaseResult[]> {
  try {
    const searchUrl = `https://itunes.apple.com/search?term=${encodeURIComponent(keyword)}&entity=album&country=${country}&limit=4`;
    const searchData = await fetchJson<ITunesAlbumSearchResp>(searchUrl);
    const collections = (searchData.results ?? []).filter((r) => r.collectionId);
    const results: AlbumReleaseResult[] = [];

    for (const col of collections.slice(0, 2)) {
      try {
        const lookupUrl = `https://itunes.apple.com/lookup?id=${col.collectionId}&entity=song&country=${country}`;
        const lookupData = await fetchJson<ITunesAlbumSearchResp>(lookupUrl);
        const tracks = (lookupData.results ?? []).filter(
          (r) => r.wrapperType === 'track' && r.kind === 'song'
        );
        if (tracks.length === 0) continue;

        const yearMatch = (col.releaseDate || '').match(/^(\d{4})/);
        const year = yearMatch ? parseInt(yearMatch[1], 10) : undefined;
        const coverUrl = col.artworkUrl100
          ? col.artworkUrl100.replace('100x100bb', '800x800bb')
          : undefined;

        results.push({
          sourceId: 'itunes',
          albumId: String(col.collectionId),
          albumTitle: col.collectionName || '',
          albumArtist: col.artistName || 'Unknown Artist',
          year,
          genre: col.primaryGenreName,
          coverUrl,
          tracks: tracks.map((t, idx) => ({
            sourceTrackId: String(t.trackId || idx),
            title: t.trackName || '',
            artist: t.artistName || col.artistName || 'Unknown Artist',
            duration: t.trackTimeMillis ? Math.round(t.trackTimeMillis / 1000) : undefined,
            trackNumber: t.trackNumber && t.trackNumber > 0 ? t.trackNumber : idx + 1,
            discNumber: t.discNumber && t.discNumber > 0 ? t.discNumber : 1,
          })),
        });
      } catch {
        // Ignore single lookup failure
      }
    }
    return results;
  } catch {
    return [];
  }
}

export interface AlignedAlbumMatch {
  release: AlbumReleaseResult;
  confidence: number;
  matches: Map<string, ScrapeCandidate>;
}

/**
 * Align a remote album tracklist against local tracks using track number + duration
 * (plus title similarity as tiebreaker). Works even when local track titles are
 * translated or missing.
 */
export function alignAlbumToLocalTracks(
  localTracks: TrackRecord[],
  release: AlbumReleaseResult,
  expectedAlbum: string,
  expectedArtists: string[]
): AlignedAlbumMatch | null {
  if (localTracks.length === 0 || release.tracks.length === 0) return null;

  const albumSim = tokenSimilarity(expectedAlbum, release.albumTitle);
  const artistSim =
    expectedArtists.length > 0
      ? Math.max(...expectedArtists.map((a) => tokenSimilarity(a, release.albumArtist)))
      : 0.5;

  if (albumSim < 0.45) return null;
  if (expectedArtists.length > 0 && artistSim < 0.35) return null;

  const matches = new Map<string, ScrapeCandidate>();
  const usedRemoteIndices = new Set<number>();
  let totalScore = 0;
  let alignedCount = 0;

  // Sort local tracks deterministically by disc/trackNumber/fileName
  const orderedLocal = [...localTracks].sort((a, b) => {
    const da = a.originalMeta.discNumber ?? 1;
    const db = b.originalMeta.discNumber ?? 1;
    if (da !== db) return da - db;
    const ta = a.originalMeta.trackNumber ?? 999;
    const tb = b.originalMeta.trackNumber ?? 999;
    if (ta !== tb) return ta - tb;
    return a.fileName.localeCompare(b.fileName);
  });

  for (let i = 0; i < orderedLocal.length; i++) {
    const local = orderedLocal[i];
    const localTrackNo = local.originalMeta.trackNumber;
    const localDiscNo = local.originalMeta.discNumber ?? 1;
    const localDur = local.originalMeta.duration;

    let bestIdx = -1;
    let bestPairScore = -1;

    for (let r = 0; r < release.tracks.length; r++) {
      if (usedRemoteIndices.has(r)) continue;
      const remote = release.tracks[r];
      const remoteDiscNo = remote.discNumber ?? 1;

      let pairScore = 0;
      if (localTrackNo && remote.trackNumber === localTrackNo) {
        pairScore += localDiscNo === remoteDiscNo ? 55 : 35;
      } else if (!localTrackNo && r === i && release.tracks.length === orderedLocal.length) {
        pairScore += 30;
      }

      if (localDur && remote.duration) {
        const diff = Math.abs(localDur - remote.duration);
        if (diff <= 3) pairScore += 45;
        else if (diff <= 7) pairScore += 32;
        else if (diff <= 15) pairScore += 15;
        else if (diff > 30) pairScore -= 25;
      }

      const titleSim = tokenSimilarity(local.originalMeta.title || local.fileName, remote.title);
      pairScore += Math.round(titleSim * 20);

      if (pairScore > bestPairScore) {
        bestPairScore = pairScore;
        bestIdx = r;
      }
    }

    if (bestIdx >= 0 && bestPairScore >= 45) {
      usedRemoteIndices.add(bestIdx);
      const remote = release.tracks[bestIdx];
      alignedCount++;
      const candScore = Math.max(
        70,
        Math.min(100, Math.round(albumSim * 30 + artistSim * 25 + Math.min(45, bestPairScore * 0.45)))
      );
      totalScore += candScore;

      matches.set(local.id, {
        id: `${release.sourceId}:album:${release.albumId}:${remote.sourceTrackId}`,
        sourceId: release.sourceId,
        sourceTrackId: remote.sourceTrackId,
        score: candScore,
        matchReason: '整张专辑音轨对齐',
        title: remote.title,
        artist: remote.artist,
        albumArtist: release.albumArtist,
        album: release.albumTitle,
        year: release.year,
        trackNumber: remote.trackNumber,
        totalTracks: release.tracks.length,
        discNumber: remote.discNumber,
        genre: release.genre,
        duration: remote.duration,
        coverUrl: release.coverUrl,
      });
    }
  }

  const coverage = alignedCount / localTracks.length;
  if (alignedCount < 2 || coverage < 0.55) {
    return null;
  }

  const confidence = Math.round(
    albumSim * 30 + artistSim * 30 + coverage * 30 + (totalScore / alignedCount) * 0.1
  );

  return { release, confidence, matches };
}

export async function findBestAlbumTracklistMatch(
  localTracks: TrackRecord[],
  expectedAlbum: string,
  expectedArtists: string[],
  enabledSources: ScraperSourceId[]
): Promise<AlignedAlbumMatch | null> {
  const keywords = new Set<string>();
  for (const art of expectedArtists) {
    if (art.trim()) keywords.add(`${art.trim()} ${expectedAlbum.trim()}`);
  }
  if (keywords.size === 0) keywords.add(expectedAlbum.trim());

  const releases: AlbumReleaseResult[] = [];
  const enabled = new Set(enabledSources);

  for (const kw of Array.from(keywords).slice(0, 2)) {
    const tasks: Array<Promise<AlbumReleaseResult[]>> = [];
    if (enabled.has('netease')) tasks.push(searchNeteaseAlbums(kw));
    if (enabled.has('qq')) tasks.push(searchQQAlbums(kw));
    if (enabled.has('itunes')) tasks.push(searchITunesAlbums(kw, 'hk'));

    const settled = await Promise.all(tasks);
    for (const list of settled) {
      releases.push(...list);
    }
  }

  let best: AlignedAlbumMatch | null = null;
  for (const rel of releases) {
    const aligned = alignAlbumToLocalTracks(localTracks, rel, expectedAlbum, expectedArtists);
    if (aligned && (!best || aligned.confidence > best.confidence)) {
      best = aligned;
    }
  }

  return best;
}
