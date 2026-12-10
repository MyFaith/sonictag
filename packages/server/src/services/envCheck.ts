import fs from 'node:fs/promises';
import os from 'node:os';
import { execFile } from 'node:child_process';
import { promisify } from 'node:util';
import type { EnvCheckItem, EnvironmentInfo } from '@sonictag/shared';

const execFileAsync = promisify(execFile);

async function isExecutable(filePath: string): Promise<boolean> {
  try {
    await fs.access(filePath);
    return true;
  } catch {
    return false;
  }
}

async function checkFfmpeg(): Promise<EnvCheckItem> {
  const candidates = [
    process.env.FFMPEG_PATH,
    '/opt/homebrew/bin/ffmpeg',
    '/usr/local/bin/ffmpeg',
    '/usr/bin/ffmpeg',
    'ffmpeg',
  ].filter(Boolean) as string[];

  for (const bin of candidates) {
    if (bin !== 'ffmpeg' && !(await isExecutable(bin))) {
      continue;
    }
    try {
      const { stdout } = await execFileAsync(bin, ['-version'], {
        timeout: 5000,
      });
      const firstLine = stdout.split(/\r?\n/)[0]?.trim() || '';
      const verMatch = firstLine.match(/ffmpeg version\s+([^\s]+)/i);
      const version = verMatch ? verMatch[1] : 'installed';

      let resolvedPath = bin;
      if (bin === 'ffmpeg') {
        try {
          const whichCmd = process.platform === 'win32' ? 'where' : 'which';
          const res = await execFileAsync(whichCmd, ['ffmpeg'], { timeout: 3000 });
          resolvedPath = res.stdout.split(/\r?\n/)[0]?.trim() || 'ffmpeg';
        } catch {
          resolvedPath = 'ffmpeg';
        }
      }

      return {
        id: 'ffmpeg',
        name: 'FFmpeg',
        category: 'binary',
        required: false,
        status: 'ok',
        version,
        path: resolvedPath,
        description: '用于单文件整轨 CUE 专辑的无损分轨整理，以及部分无损格式标签内嵌写入',
        detail: '已就绪',
      };
    } catch {
      // Try next candidate
    }
  }

  return {
    id: 'ffmpeg',
    name: 'FFmpeg',
    category: 'binary',
    required: false,
    status: 'warn',
    version: null,
    path: null,
    description: '用于单文件整轨 CUE 专辑的无损分轨整理，以及部分无损格式标签内嵌写入',
    detail: '未检测到 ffmpeg（不影响普通单曲刮削与硬链接整理；如需整轨 CUE 分轨请安装 ffmpeg）',
  };
}

export async function runEnvironmentChecks(): Promise<EnvironmentInfo> {
  const ffmpeg = await checkFfmpeg();

  const platformLabel =
    process.platform === 'darwin'
      ? `macOS ${os.release()}`
      : process.platform === 'linux'
        ? `Linux ${os.release()}`
        : `${process.platform} ${os.release()}`;

  return {
    checkedAt: new Date().toISOString(),
    platform: platformLabel,
    arch: process.arch,
    nodeVersion: process.version,
    checks: [ffmpeg],
  };
}
