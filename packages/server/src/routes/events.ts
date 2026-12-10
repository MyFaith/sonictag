import type { FastifyInstance } from 'fastify';
import type { ActiveTaskState, TaskProgressEvent } from '@sonictag/shared';
import { eventHub } from '../services/events.js';
import { activeTasks } from '../services/activeTasks.js';

export function registerEventRoutes(app: FastifyInstance): void {
  app.get('/api/events', (req, reply) => {
    reply.raw.writeHead(200, {
      'Content-Type': 'text/event-stream',
      'Cache-Control': 'no-cache',
      Connection: 'keep-alive',
      'X-Accel-Buffering': 'no',
    });

    reply.raw.write(`event: connected\ndata: ${JSON.stringify({ ok: true })}\n\n`);
    reply.raw.write(
      `event: active-tasks\ndata: ${JSON.stringify(activeTasks.list())}\n\n`
    );

    const onProgress = (evt: TaskProgressEvent) => {
      reply.raw.write(`event: progress\ndata: ${JSON.stringify(evt)}\n\n`);
    };

    const onActiveTasks = (list: ActiveTaskState[]) => {
      reply.raw.write(`event: active-tasks\ndata: ${JSON.stringify(list)}\n\n`);
    };

    eventHub.on('progress', onProgress);
    eventHub.on('active-tasks', onActiveTasks);

    const heartbeat = setInterval(() => {
      reply.raw.write(': keepalive\n\n');
    }, 20000);

    req.raw.on('close', () => {
      clearInterval(heartbeat);
      eventHub.off('progress', onProgress);
      eventHub.off('active-tasks', onActiveTasks);
    });
  });
}
