import * as OpenCC from 'opencc-js';
import type { ScrapeCandidate, TrackMetadata } from '@sonictag/shared';

const t2cn = OpenCC.Converter({ from: 't', to: 'cn' });

export function toSimplified(text?: string): string | undefined {
  if (!text) return text;
  return t2cn(text);
}

export function convertCandidateToSimplified(
  candidate: ScrapeCandidate
): ScrapeCandidate {
  return {
    ...candidate,
    title: t2cn(candidate.title),
    artist: t2cn(candidate.artist),
    albumArtist: toSimplified(candidate.albumArtist),
    album: toSimplified(candidate.album),
    genre: toSimplified(candidate.genre),
    lyrics: toSimplified(candidate.lyrics),
  };
}

export function convertMetadataToSimplified(meta: TrackMetadata): TrackMetadata {
  return {
    ...meta,
    title: toSimplified(meta.title),
    artist: toSimplified(meta.artist),
    albumArtist: toSimplified(meta.albumArtist),
    album: toSimplified(meta.album),
    genre: toSimplified(meta.genre),
    lyrics: toSimplified(meta.lyrics),
  };
}
