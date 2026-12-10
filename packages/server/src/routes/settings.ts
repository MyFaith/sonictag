import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import type { FastifyInstance } from 'fastify';
import {
  renderPathTemplate,
  type AiSettings,
  type AppSettings,
  type DirectoryEntry,
  type TrackMetadata,
} from '@sonictag/shared';
import type { AppDatabase } from '../db.js';
import { activeTasks } from '../services/activeTasks.js';
import { testAiConnection } from '../services/ai.js';
import type { AutomationManager } from '../services/automation.js';
import { getCurrentVersion } from '../services/version.js';
import { runEnvironmentChecks } from '../services/envCheck.js';

const SAMPLE_META: TrackMetadata = {
  title: '爱在西元前',
  artist: '周杰伦',
  albumArtist: '周杰伦',
  album: '范特西',
  year: 2001,
  trackNumber: 1,
  totalTracks: 10,
  discNumber: 1,
  genre: 'Pop',
};

export function registerSettingsRoutes(
  app: FastifyInstance,
  db: AppDatabase,
  automation?: AutomationManager
): void {
  app.get('/api/settings', async () => {
    return { settings: db.getSettings() };
  });

  app.put<{ Body: Partial<AppSettings> }>('/api/settings', async (req) => {
    const updated = db.saveSettings(req.body || {});
    automation?.reload();
    return {
      settings: updated,
      automationStatus: automation?.getStatus(),
    };
  });

  app.post<{ Body: Partial<AiSettings> }>(
    '/api/settings/ai/test',
    async (req, reply) => {
      const current = db.getSettings().ai;
      const merged: AiSettings = {
        ...current,
        ...(req.body || {}),
        enabled: true,
      };
      try {
        const result = await testAiConnection(merged);
        return { ok: true, ...result };
      } catch (err) {
        reply.code(400);
        return {
          ok: false,
          error: err instanceof Error ? err.message : String(err),
        };
      }
    }
  );

  app.get('/api/automation/status', async () => {
    return {
      status: automation?.getStatus() ?? {
        enabled: false,
        running: false,
        watching: false,
        watchDir: null,
        lastRunAt: null,
        lastResult: null,
        nextScheduledAt: null,
      },
    };
  });

  app.post('/api/automation/run-now', async (_req, reply) => {
    if (!automation) {
      return reply.code(503).send({ error: '自动化服务未初始化' });
    }
    const settings = db.getSettings();
    if (!settings.automation.enabled) {
      return reply.code(400).send({ error: '请先开启并保存自动化总开关' });
    }
    const status = await automation.runNow();
    return { status, stats: db.getLibraryStats() };
  });

  app.post<{
    Body: {
      pathTemplate?: string;
      folderTemplate?: string;
      fileTemplate?: string;
      sampleMeta?: TrackMetadata;
      ext?: string;
    };
  }>('/api/settings/preview-template', async (req) => {
    const current = db.getSettings();
    const template =
      req.body?.pathTemplate ??
      ([req.body?.folderTemplate, req.body?.fileTemplate].filter(Boolean).join('/') ||
        current.pathTemplate);
    const rendered = renderPathTemplate(
      template,
      req.body?.sampleMeta ?? SAMPLE_META,
      req.body?.ext ?? '.flac'
    );
    return { preview: rendered };
  });

  app.get<{ Querystring: { dir?: string } }>('/api/fs/browse', async (req, reply) => {
    const requested = req.query.dir?.trim() || os.homedir();
    const resolved = path.resolve(requested);

    try {
      const stat = await fs.stat(resolved);
      if (!stat.isDirectory()) {
        return reply.code(400).send({ error: '不是有效的目录路径' });
      }

      const dirEntries = await fs.readdir(resolved, { withFileTypes: true });
      const entries: DirectoryEntry[] = dirEntries
        .filter((e) => e.isDirectory() && !e.name.startsWith('.'))
        .map((e) => ({
          name: e.name,
          path: path.join(resolved, e.name),
          isDirectory: true,
        }))
        .sort((a, b) => a.name.localeCompare(b.name));

      const parent = path.dirname(resolved);
      return {
        current: resolved,
        parent: parent !== resolved ? parent : null,
        entries,
      };
    } catch (err) {
      return reply.code(400).send({
        error: err instanceof Error ? err.message : '无法读取目录',
      });
    }
  });

  app.get('/api/tasks', async () => {
    return { tasks: db.listTaskHistory(50) };
  });

  app.delete('/api/tasks', async () => {
    const cleared = db.clearTaskHistory();
    return { cleared, tasks: db.listTaskHistory(50) };
  });

  app.get('/api/tasks/active', async () => {
    return { activeTasks: activeTasks.list() };
  });

  app.get('/api/version', async () => {
    return { version: getCurrentVersion() };
  });

  app.get('/api/environment', async () => {
    const environment = await runEnvironmentChecks();
    return { environment };
  });
}
