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
        description: '音视频处理与无损重封装核心工具',
        features: [
          '单文件整轨 CUE 专辑无损分轨整理',
          'FLAC / M4A / OGG / OPUS / WAV 音频内嵌标签写入（Embedded 模式）',
        ],
        unavailableImpact: [
          '「整理与写入」中的「写入音乐文件内部（Embedded）」模式将被置灰不可开启',
          '单文件整轨 CUE 曲目的「整理」分轨按钮将被置灰禁用',
        ],
        detail: '已就绪，相关功能均可正常使用',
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
    description: '音视频处理与无损重封装核心工具',
    features: [
      '单文件整轨 CUE 专辑无损分轨整理',
      'FLAC / M4A / OGG / OPUS / WAV 音频内嵌标签写入（Embedded 模式）',
    ],
    unavailableImpact: [
      '「整理与写入」中的「写入音乐文件内部（Embedded）」模式已置灰不可开启（仅可使用外置 Sidecar 模式）',
      '单文件整轨 CUE 曲目的「整理」分轨功能已置灰禁用（普通单曲整理不受影响）',
    ],
    detail: '未检测到 ffmpeg，上述依赖功能已自动置灰禁用；安装后点击「重新检测」即可启用',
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
    capabilities: {
      ffmpeg: ffmpeg.status === 'ok',
    },
    checks: [ffmpeg],
  };
}
