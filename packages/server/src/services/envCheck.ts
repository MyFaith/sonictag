import fsSync from 'node:fs';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { execFile } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';
import { DatabaseSync } from 'node:sqlite';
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

      // Resolve actual path if invoked via PATH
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
        description: '用于单文件整轨 CUE 专辑的无损分轨整理',
        detail: '已就绪，支持无损分轨',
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
    description: '用于单文件整轨 CUE 专辑的无损分轨整理',
    detail: '未检测到 ffmpeg（不影响普通单曲刮削与整理；如需整轨 CUE 分轨请安装 ffmpeg）',
  };
}

function checkNodeRuntime(): EnvCheckItem {
  const version = process.version;
  const major = parseInt(version.replace(/^v/, '').split('.')[0] || '0', 10);
  const ok = major >= 22;
  return {
    id: 'nodejs',
    name: 'Node.js 运行时',
    category: 'runtime',
    required: true,
    status: ok ? 'ok' : 'warn',
    version,
    path: process.execPath,
    description: '后端服务核心运行环境（要求 Node.js >= 22）',
    detail: ok ? '满足最低版本要求' : '建议升级至 Node.js 22+',
  };
}

function checkSqlite(): EnvCheckItem {
  try {
    const mem = new DatabaseSync(':memory:');
    const row = mem.prepare('SELECT sqlite_version() AS v').get() as { v: string };
    mem.close();
    return {
      id: 'sqlite',
      name: 'SQLite（node:sqlite）',
      category: 'runtime',
      required: true,
      status: 'ok',
      version: row?.v || 'built-in',
      description: '用于曲库索引、系统配置与任务日志持久化存储',
      detail: 'Node.js 原生内置引擎工作正常',
    };
  } catch (err) {
    return {
      id: 'sqlite',
      name: 'SQLite（node:sqlite）',
      category: 'runtime',
      required: true,
      status: 'missing',
      version: null,
      description: '用于曲库索引、系统配置与任务日志持久化存储',
      detail: err instanceof Error ? err.message : '无法初始化 node:sqlite',
    };
  }
}

function findPackageJsonVersion(pkgName: string): string | null {
  try {
    const resolvedUrl = import.meta.resolve(pkgName);
    let dir = path.dirname(fileURLToPath(resolvedUrl));
    for (let i = 0; i < 8; i++) {
      const candidate = path.join(dir, 'package.json');
      if (fsSync.existsSync(candidate)) {
        try {
          const pkg = JSON.parse(fsSync.readFileSync(candidate, 'utf8')) as {
            name?: string;
            version?: string;
          };
          if (pkg.name === pkgName) {
            return pkg.version?.trim() || 'installed';
          }
        } catch {
          // continue walking up
        }
      }
      const parent = path.dirname(dir);
      if (parent === dir) break;
      dir = parent;
    }
    return 'installed';
  } catch {
    return null;
  }
}

function checkNpmLibrary(
  id: string,
  pkgName: string,
  displayName: string,
  description: string
): EnvCheckItem {
  const version = findPackageJsonVersion(pkgName);
  if (version) {
    return {
      id,
      name: displayName,
      category: 'library',
      required: true,
      status: 'ok',
      version,
      description,
    };
  }
  return {
    id,
    name: displayName,
    category: 'library',
    required: true,
    status: 'missing',
    version: null,
    description,
    detail: `未找到依赖包 ${pkgName}`,
  };
}

export async function runEnvironmentChecks(): Promise<EnvironmentInfo> {
  const [ffmpeg] = await Promise.all([checkFfmpeg()]);

  const checks: EnvCheckItem[] = [
    checkNodeRuntime(),
    checkSqlite(),
    ffmpeg,
    checkNpmLibrary(
      'music-metadata',
      'music-metadata',
      'music-metadata',
      '解析音频文件内置标签、时长、采样率与封面信息'
    ),
    checkNpmLibrary(
      'node-id3',
      'node-id3',
      'node-id3',
      '在复制/移动内嵌模式下将标签、封面与歌词写入 MP3 文件'
    ),
    checkNpmLibrary(
      'opencc-js',
      'opencc-js',
      'opencc-js',
      '刮削结果繁体中文自动转简体中文引擎'
    ),
  ];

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
    checks,
  };
}
