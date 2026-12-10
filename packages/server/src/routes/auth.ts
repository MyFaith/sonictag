import type { FastifyInstance } from 'fastify';
import type { AppDatabase } from '../db.js';
import {
  checkLoginRateLimit,
  clearLoginFailures,
  clearSessionCookie,
  getAuthStatus,
  hashPassword,
  isRequestAuthenticated,
  issueSessionCookie,
  recordLoginFailure,
  validatePasswordStrength,
  verifyPassword,
} from '../services/auth.js';

export function registerAuthRoutes(app: FastifyInstance, db: AppDatabase): void {
  app.get('/api/auth/status', async (req) => {
    return getAuthStatus(db, req);
  });

  // Initial password setup (only permitted when no password has been set yet)
  app.post<{ Body: { password?: string } }>('/api/auth/setup', async (req, reply) => {
    const existing = db.getAuthConfig();
    if (existing) {
      return reply.code(400).send({ error: '访问密码已设置，请使用登录或修改密码功能' });
    }

    const password = typeof req.body?.password === 'string' ? req.body.password : '';
    const err = validatePasswordStrength(password);
    if (err) {
      return reply.code(400).send({ error: err });
    }

    const { hash, salt } = hashPassword(password);
    const updatedAt = new Date().toISOString();
    db.saveAuthConfig({ passwordHash: hash, passwordSalt: salt, updatedAt });
    db.clearAllAuthSessions();
    issueSessionCookie(db, req, reply);

    return {
      needsPasswordSetup: false,
      authenticated: true,
      passwordUpdatedAt: updatedAt,
    };
  });

  app.post<{ Body: { password?: string } }>('/api/auth/login', async (req, reply) => {
    const config = db.getAuthConfig();
    if (!config) {
      return reply.code(403).send({
        error: '尚未设置访问密码，请先设置密码',
        code: 'PASSWORD_SETUP_REQUIRED',
      });
    }

    const ip = req.ip || 'unknown';
    const limit = checkLoginRateLimit(ip);
    if (!limit.allowed) {
      return reply.code(429).send({
        error: `登录失败次数过多，请在 ${Math.ceil((limit.retryAfterSec || 60) / 60)} 分钟后重试`,
      });
    }

    const password = typeof req.body?.password === 'string' ? req.body.password : '';
    if (!password || !verifyPassword(password, config.passwordHash, config.passwordSalt)) {
      recordLoginFailure(ip);
      return reply.code(401).send({ error: '密码不正确，请重新输入' });
    }

    clearLoginFailures(ip);
    issueSessionCookie(db, req, reply);

    return {
      needsPasswordSetup: false,
      authenticated: true,
      passwordUpdatedAt: config.updatedAt,
    };
  });

  app.post('/api/auth/logout', async (req, reply) => {
    clearSessionCookie(db, req, reply);
    return {
      needsPasswordSetup: !db.getAuthConfig(),
      authenticated: false,
      passwordUpdatedAt: db.getAuthConfig()?.updatedAt || null,
    };
  });

  app.post<{ Body: { currentPassword?: string; newPassword?: string } }>(
    '/api/auth/change-password',
    async (req, reply) => {
      const config = db.getAuthConfig();
      if (!config) {
        return reply.code(403).send({
          error: '尚未设置访问密码，请先完成首次密码设置',
          code: 'PASSWORD_SETUP_REQUIRED',
        });
      }

      if (!isRequestAuthenticated(db, req)) {
        return reply.code(401).send({ error: '登录状态已失效，请重新登录', code: 'UNAUTHORIZED' });
      }

      const currentPassword =
        typeof req.body?.currentPassword === 'string' ? req.body.currentPassword : '';
      const newPassword =
        typeof req.body?.newPassword === 'string' ? req.body.newPassword : '';

      if (!currentPassword || !verifyPassword(currentPassword, config.passwordHash, config.passwordSalt)) {
        return reply.code(400).send({ error: '当前密码不正确' });
      }

      const err = validatePasswordStrength(newPassword);
      if (err) {
        return reply.code(400).send({ error: err });
      }

      if (currentPassword === newPassword) {
        return reply.code(400).send({ error: '新密码不能与当前密码相同' });
      }

      const { hash, salt } = hashPassword(newPassword);
      const updatedAt = new Date().toISOString();
      db.saveAuthConfig({ passwordHash: hash, passwordSalt: salt, updatedAt });
      // Invalidate all previous sessions and issue a fresh session for the current browser
      db.clearAllAuthSessions();
      issueSessionCookie(db, req, reply);

      return {
        needsPasswordSetup: false,
        authenticated: true,
        passwordUpdatedAt: updatedAt,
      };
    }
  );
}
