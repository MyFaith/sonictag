import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import Fastify from 'fastify';
import cors from '@fastify/cors';
import fastifyStatic from '@fastify/static';
import { AppDatabase } from './db.js';
import { registerTrackRoutes } from './routes/tracks.js';
import { registerSettingsRoutes } from './routes/settings.js';
import { registerEventRoutes } from './routes/events.js';
import { registerAuthRoutes } from './routes/auth.js';
import { AutomationManager } from './services/automation.js';
import { isRequestAuthenticated } from './services/auth.js';

const PUBLIC_API_PATHS = new Set([
  '/api/health',
  '/api/version',
  '/api/auth/status',
  '/api/auth/setup',
  '/api/auth/login',
  '/api/auth/logout',
]);

export async function createServer(
  dbPath?: string,
  options?: { disableAuth?: boolean }
) {
  const app = Fastify({ logger: false });
  const db = new AppDatabase(dbPath);
  const automation = new AutomationManager(db);

  await app.register(cors, { origin: true, credentials: true });

  if (!options?.disableAuth) {
    app.addHook('onRequest', async (req, reply) => {
      const urlPath = (req.url || '').split('?')[0];
      if (!urlPath.startsWith('/api/')) return;
      if (PUBLIC_API_PATHS.has(urlPath)) return;

      const authConfig = db.getAuthConfig();
      if (!authConfig) {
        return reply.code(403).send({
          error: '尚未设置访问密码，请先设置密码',
          code: 'PASSWORD_SETUP_REQUIRED',
        });
      }

      if (!isRequestAuthenticated(db, req)) {
        return reply.code(401).send({
          error: '请先登录',
          code: 'UNAUTHORIZED',
        });
      }
    });
  }

  app.get('/api/health', async () => ({
    status: 'ok',
    service: 'sonictag',
    timestamp: new Date().toISOString(),
  }));

  registerAuthRoutes(app, db);
  registerTrackRoutes(app, db);
  registerSettingsRoutes(app, db, automation);
  registerEventRoutes(app);

  automation.start();

  // Serve built Vue SPA if present (production mode)
  const __dirname = path.dirname(fileURLToPath(import.meta.url));
  const webDist = path.resolve(__dirname, '../../web/dist');
  if (fs.existsSync(webDist)) {
    await app.register(fastifyStatic, {
      root: webDist,
      prefix: '/',
    });
    app.setNotFoundHandler((_req, reply) => {
      return reply.sendFile('index.html');
    });
  }

  app.addHook('onClose', async () => {
    automation.stop();
    db.close();
  });

  return { app, db, automation };
}

const isMain =
  process.argv[1] &&
  path.resolve(process.argv[1]) === fileURLToPath(import.meta.url);

if (isMain) {
  const port = parseInt(process.env.PORT || '3840', 10);
  const host = process.env.HOST || '0.0.0.0';
  const { app } = await createServer();
  await app.listen({ port, host });
  console.log(`SonicTag server listening at http://127.0.0.1:${port}`);
}
