import type { FastifyInstance } from 'fastify';
import type {
  ScraperSourceId,
  TrackMetadata,
  TrackStatus,
} from '@sonictag/shared';
import type { AppDatabase } from '../db.js';
import { runIncrementalScan } from '../services/scanner.js';
import {
  applyTrackCandidate,
  scrapeBatchTracks,
  scrapeSingleTrack,
  updateTrackMetadataManual,
} from '../services/scraper/manager.js';
import {
  organizeBatchTracks,
  organizeSingleTrack,
  undoOrganizeBatchTracks,
  undoOrganizeTrack,
} from '../services/organizer.js';

export function registerTrackRoutes(app: FastifyInstance, db: AppDatabase): void {
  app.get<{
    Querystring: {
      status?: TrackStatus | 'all';
      search?: string;
      source?: ScraperSourceId | 'all';
    };
  }>('/api/tracks', async (req) => {
    const tracks = db.listTracks({
      status: req.query.status || 'all',
      search: req.query.search,
      source: req.query.source || 'all',
    });
    const stats = db.getLibraryStats();
    return { tracks, stats };
  });

  app.get<{ Params: { id: string } }>('/api/tracks/:id', async (req, reply) => {
    const track = db.getTrackById(req.params.id);
    if (!track) {
      return reply.code(404).send({ error: 'Track not found' });
    }
    return { track };
  });

  app.post('/api/tracks/scan', async (_req, reply) => {
    try {
      const result = await runIncrementalScan(db);
      const stats = db.getLibraryStats();
      return { result, stats };
    } catch (err) {
      return reply.code(400).send({
        error: err instanceof Error ? err.message : String(err),
      });
    }
  });

  app.post<{
    Params: { id: string };
    Body: {
      preferredSource?: ScraperSourceId;
      queryOverride?: { title?: string; artist?: string; album?: string };
      collectAllCandidates?: boolean;
    };
  }>('/api/tracks/:id/scrape', async (req, reply) => {
    try {
      const track = await scrapeSingleTrack(db, req.params.id, {
        preferredSource: req.body?.preferredSource,
        queryOverride: req.body?.queryOverride,
        collectAllCandidates: req.body?.collectAllCandidates ?? true,
      });
      return { track, stats: db.getLibraryStats() };
    } catch (err) {
      return reply.code(400).send({
        error: err instanceof Error ? err.message : String(err),
      });
    }
  });

  app.post<{
    Params: { id: string };
    Body: { candidateId: string };
  }>('/api/tracks/:id/apply-candidate', async (req, reply) => {
    try {
      const track = await applyTrackCandidate(db, req.params.id, req.body.candidateId);
      return { track, stats: db.getLibraryStats() };
    } catch (err) {
      return reply.code(400).send({
        error: err instanceof Error ? err.message : String(err),
      });
    }
  });

  app.patch<{
    Params: { id: string };
    Body: Partial<TrackMetadata>;
  }>('/api/tracks/:id/metadata', async (req, reply) => {
    try {
      const track = updateTrackMetadataManual(db, req.params.id, req.body || {});
      return { track, stats: db.getLibraryStats() };
    } catch (err) {
      return reply.code(400).send({
        error: err instanceof Error ? err.message : String(err),
      });
    }
  });

  app.post<{
    Body: { trackIds?: string[] };
  }>('/api/tracks/scrape-all', async (req) => {
    void scrapeBatchTracks(db, req.body?.trackIds).catch((err) => {
      console.error('[SonicTag] Background scrapeBatchTracks failed:', err);
    });
    return { queued: true, stats: db.getLibraryStats() };
  });

  app.post<{ Params: { id: string } }>('/api/tracks/:id/organize', async (req, reply) => {
    try {
      const track = await organizeSingleTrack(db, req.params.id);
      return { track, stats: db.getLibraryStats() };
    } catch (err) {
      return reply.code(400).send({
        error: err instanceof Error ? err.message : String(err),
      });
    }
  });

  app.post<{ Params: { id: string } }>('/api/tracks/:id/undo-organize', async (req, reply) => {
    try {
      const track = await undoOrganizeTrack(db, req.params.id);
      return { track, stats: db.getLibraryStats() };
    } catch (err) {
      return reply.code(400).send({
        error: err instanceof Error ? err.message : String(err),
      });
    }
  });

  app.post<{
    Body: { trackIds?: string[] };
  }>('/api/tracks/organize-all', async (req) => {
    void organizeBatchTracks(db, req.body?.trackIds).catch((err) => {
      console.error('[SonicTag] Background organizeBatchTracks failed:', err);
    });
    return { queued: true, stats: db.getLibraryStats() };
  });

  app.post<{
    Body: { trackIds?: string[] };
  }>('/api/tracks/undo-organize-all', async (req) => {
    void undoOrganizeBatchTracks(db, req.body?.trackIds).catch((err) => {
      console.error('[SonicTag] Background undoOrganizeBatchTracks failed:', err);
    });
    return { queued: true, stats: db.getLibraryStats() };
  });
}
