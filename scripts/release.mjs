#!/usr/bin/env node
import fs from 'node:fs';
import path from 'node:path';
import { execFileSync } from 'node:child_process';

const rootDir = process.cwd();
const arg = (process.argv[2] || '').trim();

if (!arg) {
  console.error('用法: pnpm release <patch|minor|major|x.y.z>');
  console.error('示例: pnpm release patch   (1.0.0 -> 1.0.1)');
  console.error('示例: pnpm release 1.1.0');
  process.exit(1);
}

const pkgPaths = [
  'package.json',
  'packages/shared/package.json',
  'packages/web/package.json',
].map((p) => path.join(rootDir, p));
const cargoTomlPath = path.join(rootDir, 'packages/server/Cargo.toml');

const rootPkg = JSON.parse(fs.readFileSync(pkgPaths[0], 'utf8'));
const currentVersion = rootPkg.version;

function computeNextVersion(cur, input) {
  const cleaned = input.replace(/^v/i, '');
  if (/^\d+\.\d+\.\d+$/.test(cleaned)) {
    return cleaned;
  }
  const parts = cur.split('.').map((n) => parseInt(n, 10));
  if (parts.length !== 3 || parts.some((n) => Number.isNaN(n))) {
    throw new Error(`当前版本号格式异常: ${cur}`);
  }
  if (input === 'patch') return `${parts[0]}.${parts[1]}.${parts[2] + 1}`;
  if (input === 'minor') return `${parts[0]}.${parts[1] + 1}.0`;
  if (input === 'major') return `${parts[0] + 1}.0.0`;
  throw new Error(`不支持的版本参数: ${input}（请使用 patch / minor / major / x.y.z）`);
}

function run(cmd, args) {
  execFileSync(cmd, args, { cwd: rootDir, stdio: 'inherit' });
}

// Ensure working tree is clean before releasing
const status = execFileSync('git', ['status', '--porcelain'], {
  cwd: rootDir,
  encoding: 'utf8',
}).trim();
if (status) {
  console.error('当前有未提交的改动，请先提交代码后再发版。');
  process.exit(1);
}

const nextVersion = computeNextVersion(currentVersion, arg);
const tag = `v${nextVersion}`;

console.log(`准备发布版本: ${currentVersion} -> ${nextVersion} (${tag})`);

for (const filePath of pkgPaths) {
  const data = JSON.parse(fs.readFileSync(filePath, 'utf8'));
  data.version = nextVersion;
  fs.writeFileSync(filePath, `${JSON.stringify(data, null, 2)}\n`, 'utf8');
}

const cargoRaw = fs.readFileSync(cargoTomlPath, 'utf8');
const cargoUpdated = cargoRaw.replace(/^version\s*=\s*"[^"]+"/m, `version = "${nextVersion}"`);
fs.writeFileSync(cargoTomlPath, cargoUpdated, 'utf8');

run('git', ['add', ...pkgPaths, cargoTomlPath]);
const stagedDiff = execFileSync('git', ['diff', '--cached', '--name-only'], {
  cwd: rootDir,
  encoding: 'utf8',
}).trim();
if (stagedDiff) {
  run('git', ['commit', '-m', `chore(release): ${tag}`]);
}
run('git', ['tag', tag]);
run('git', ['push', 'origin', 'master', '--tags']);
run('gh', ['release', 'create', tag, '--title', tag, '--generate-notes']);

console.log(`\n✓ 已发布 GitHub Release ${tag}，GitHub Actions 正在自动编译并推送 Docker 镜像！`);
