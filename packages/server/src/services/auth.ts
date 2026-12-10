import crypto from 'node:crypto';
import type { FastifyReply, FastifyRequest } from 'fastify';
import type { AuthStatus } from '@sonictag/shared';
import type { AppDatabase } from '../db.js';

export const SESSION_COOKIE_NAME = 'sonictag_session';
const SESSION_TTL_SECONDS = 30 * 24 * 60 * 60; // 30 days
const MIN_PASSWORD_LENGTH = 6;
const MAX_PASSWORD_LENGTH = 128;

// Simple in-memory per-IP login failure tracking for public internet protection
const LOGIN_WINDOW_MS = 15 * 60 * 1000;
const MAX_LOGIN_FAILURES = 10;
const loginFailures = new Map<string, { count: number; resetAt: number }>();

export function validatePasswordStrength(password: string): string | null {
  if (!password || password.length < MIN_PASSWORD_LENGTH) {
    return `密码长度不能少于 ${MIN_PASSWORD_LENGTH} 位`;
  }
  if (password.length > MAX_PASSWORD_LENGTH) {
    return `密码长度不能超过 ${MAX_PASSWORD_LENGTH} 位`;
  }
  return null;
}

export function hashPassword(password: string, salt?: string): {
  hash: string;
  salt: string;
} {
  const actualSalt = salt || crypto.randomBytes(16).toString('hex');
  const derived = crypto.scryptSync(password, actualSalt, 64).toString('hex');
  return { hash: derived, salt: actualSalt };
}

export function verifyPassword(
  password: string,
  expectedHash: string,
  salt: string
): boolean {
  const derived = crypto.scryptSync(password, salt, 64);
  const expected = Buffer.from(expectedHash, 'hex');
  if (derived.length !== expected.length) return false;
  return crypto.timingSafeEqual(derived, expected);
}

function hashSessionToken(rawToken: string): string {
  return crypto.createHash('sha256').update(rawToken).digest('hex');
}

export function parseSessionCookie(req: FastifyRequest): string | null {
  const cookieHeader = req.headers.cookie;
  if (!cookieHeader) return null;
  const parts = cookieHeader.split(';');
  for (const part of parts) {
    const idx = part.indexOf('=');
    if (idx <= 0) continue;
    const key = part.slice(0, idx).trim();
    if (key === SESSION_COOKIE_NAME) {
      return decodeURIComponent(part.slice(idx + 1).trim());
    }
  }
  return null;
}

function isSecureRequest(req: FastifyRequest): boolean {
  const proto = req.headers['x-forwarded-proto'];
  if (typeof proto === 'string' && proto.split(',')[0]?.trim() === 'https') {
    return true;
  }
  return req.protocol === 'https';
}

export function issueSessionCookie(
  db: AppDatabase,
  req: FastifyRequest,
  reply: FastifyReply
): void {
  const rawToken = crypto.randomBytes(32).toString('hex');
  const tokenHash = hashSessionToken(rawToken);
  const expiresAt = new Date(Date.now() + SESSION_TTL_SECONDS * 1000).toISOString();
  db.createAuthSession(tokenHash, expiresAt);

  const attrs = [
    `${SESSION_COOKIE_NAME}=${encodeURIComponent(rawToken)}`,
    'Path=/',
    'HttpOnly',
    'SameSite=Lax',
    `Max-Age=${SESSION_TTL_SECONDS}`,
  ];
  if (isSecureRequest(req)) {
    attrs.push('Secure');
  }
  reply.header('Set-Cookie', attrs.join('; '));
}

export function clearSessionCookie(
  db: AppDatabase,
  req: FastifyRequest,
  reply: FastifyReply
): void {
  const rawToken = parseSessionCookie(req);
  if (rawToken) {
    db.deleteAuthSession(hashSessionToken(rawToken));
  }
  const attrs = [
    `${SESSION_COOKIE_NAME}=`,
    'Path=/',
    'HttpOnly',
    'SameSite=Lax',
    'Max-Age=0',
  ];
  if (isSecureRequest(req)) {
    attrs.push('Secure');
  }
  reply.header('Set-Cookie', attrs.join('; '));
}

export function isRequestAuthenticated(db: AppDatabase, req: FastifyRequest): boolean {
  const config = db.getAuthConfig();
  if (!config) return false;
  const rawToken = parseSessionCookie(req);
  if (!rawToken) return false;
  return db.hasValidAuthSession(hashSessionToken(rawToken));
}

export function getAuthStatus(db: AppDatabase, req: FastifyRequest): AuthStatus {
  const config = db.getAuthConfig();
  if (!config) {
    return {
      needsPasswordSetup: true,
      authenticated: false,
      passwordUpdatedAt: null,
    };
  }
  return {
    needsPasswordSetup: false,
    authenticated: isRequestAuthenticated(db, req),
    passwordUpdatedAt: config.updatedAt,
  };
}

export function checkLoginRateLimit(ip: string): { allowed: boolean; retryAfterSec?: number } {
  const now = Date.now();
  const entry = loginFailures.get(ip);
  if (!entry || now >= entry.resetAt) {
    return { allowed: true };
  }
  if (entry.count >= MAX_LOGIN_FAILURES) {
    return {
      allowed: false,
      retryAfterSec: Math.max(1, Math.ceil((entry.resetAt - now) / 1000)),
    };
  }
  return { allowed: true };
}

export function recordLoginFailure(ip: string): void {
  const now = Date.now();
  const entry = loginFailures.get(ip);
  if (!entry || now >= entry.resetAt) {
    loginFailures.set(ip, { count: 1, resetAt: now + LOGIN_WINDOW_MS });
  } else {
    entry.count += 1;
  }
}

export function clearLoginFailures(ip: string): void {
  loginFailures.delete(ip);
}
