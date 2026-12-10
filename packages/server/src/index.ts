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
import { AutomationManager } from './services/automation.js';

export async function createServer(dbPath?: string) {
  const app = Fastify({ logger: false });
  const db = new AppDatabase(dbPath);
  const automation = new AutomationManager(db);

  await app.register(cors, { origin: true });

  app.get('/api/health', async () => ({
    status: 'ok',
    service: 'sonictag',
    timestamp: new Date().toISOString(),
  }));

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
