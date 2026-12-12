import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import crypto from 'node:crypto';
import { renderPathTemplate } from '@sonictag/shared';
import { createServer } from './index.js';
import { convertMetadataToSimplified } from './services/scraper/chinese.js';
import {
  buildSearchKeyword,
  scoreCandidate,
} from './services/scraper/base.js';
import {
  inferAlbumFromRelativePath,
  inferArtistFromRelativePath,
  isMixedOrCompilationFolder,
} from './services/scraper/manager.js';
import { alignAlbumToLocalTracks, pickBestAlignedAlbum } from './services/scraper/albumSearch.js';
import { resolveAiEndpoint } from './services/ai.js';
import { extractLyricsSnippet } from './services/aiAudit.js';
import { parseMetadataFromPath, resolveEffectiveQueryMeta } from './services/pathMeta.js';
import { getCurrentVersion } from './services/version.js';

function sha256(buf: Buffer): string {
  return crypto.createHash('sha256').update(buf).digest('hex');
}

test('convertMetadataToSimplified converts Traditional Chinese fields and lyrics', () => {
  const res = convertMetadataToSimplified({
    title: '斷了的弦',
    artist: '周杰倫',
    album: '葉惠美',
    genre: '華語流行音樂',
    lyrics: '[00:01.00] 尋找周杰倫的軌跡',
  });
  assert.equal(res.title, '断了的弦');
  assert.equal(res.artist, '周杰伦');
  assert.equal(res.album, '叶惠美');
  assert.equal(res.genre, '华语流行音乐');
  assert.equal(res.lyrics, '[00:01.00] 寻找周杰伦的轨迹');
});

test('renderPathTemplate renders variables, supports flat paths, and sanitizes illegal characters', () => {
  const nested = renderPathTemplate(
    '{albumArtist}/{album} ({year})/{track2} - {title}',
    {
      albumArtist: '周杰伦',
      album: '范特西: 特别版/Live',
      year: 2001,
      trackNumber: 3,
      title: '双截棍?*',
    },
    '.flac'
  );
  assert.equal(nested.relativePath, '周杰伦/范特西_ 特别版_Live (2001)/03 - 双截棍__.flac');

  const flat = renderPathTemplate(
    '{artist} - {title}',
    {
      artist: '周杰伦',
      title: '晴天',
    },
    '.mp3'
  );
  assert.deepEqual(flat.folderSegments, []);
  assert.equal(flat.relativePath, '周杰伦 - 晴天.mp3');

  // Single-disc omits {discPrefix} and {discDir}
  const singlePrefix = renderPathTemplate(
    '{albumArtist}/{album} ({year})/{discPrefix}{track2} - {title}',
    { albumArtist: '周杰伦', album: '范特西', year: 2001, trackNumber: 1, discNumber: 1, totalDiscs: 1, title: '爱在西元前' },
    '.flac'
  );
  assert.equal(singlePrefix.relativePath, '周杰伦/范特西 (2001)/01 - 爱在西元前.flac');

  const singleDir = renderPathTemplate(
    '{albumArtist}/{album} ({year})/{discDir}/{track2} - {title}',
    { albumArtist: '周杰伦', album: '范特西', year: 2001, trackNumber: 1, discNumber: 1, totalDiscs: 1, title: '爱在西元前' },
    '.flac'
  );
  assert.equal(singleDir.relativePath, '周杰伦/范特西 (2001)/01 - 爱在西元前.flac');

  // Multi-disc includes {discPrefix} and {discDir}
  const multiPrefix = renderPathTemplate(
    '{albumArtist}/{album} ({year})/{discPrefix}{track2} - {title}',
    { albumArtist: '陶喆', album: '黑色柳丁', year: 2002, trackNumber: 1, discNumber: 2, totalDiscs: 2, title: '讨厌红楼梦' },
    '.flac'
  );
  assert.equal(multiPrefix.relativePath, '陶喆/黑色柳丁 (2002)/2-01 - 讨厌红楼梦.flac');

  const multiDir = renderPathTemplate(
    '{albumArtist}/{album} ({year})/{discDir}/{track2} - {title}',
    { albumArtist: '陶喆', album: '黑色柳丁', year: 2002, trackNumber: 1, discNumber: 2, totalDiscs: 2, title: '讨厌红楼梦' },
    '.flac'
  );
  assert.equal(multiDir.relativePath, '陶喆/黑色柳丁 (2002)/CD2/01 - 讨厌红楼梦.flac');
});

test('incremental scan + manual metadata + PT-safe hardlink & copy organize workflow', async () => {
  const tmpRoot = await fs.mkdtemp(path.join(os.tmpdir(), 'sonictag-test-'));
  const sourceDir = path.join(tmpRoot, 'source');
  const targetDir = path.join(tmpRoot, 'target');
  await fs.mkdir(path.join(sourceDir, 'Fantasy'), { recursive: true });
  await fs.mkdir(targetDir, { recursive: true });

  // Create dummy audio files
  const file1 = path.join(sourceDir, 'Fantasy', '01 - 爱在西元前.flac');
  const file1Bytes = Buffer.from('fLaC-mock-audio-content-track-1-for-pt-seeding-check');
  await fs.writeFile(file1, file1Bytes);
  const originalHash = sha256(file1Bytes);

  const { app } = await createServer(':memory:', { disableAuth: true });

  try {
    // 1. Save settings
    const saveRes = await app.inject({
      method: 'PUT',
      url: '/api/settings',
      payload: {
        sourceDir,
        targetDir,
        organizeMode: 'hardlink',
        metadataWriteMode: 'sidecar',
        hardlinkPtSafe: true,
        hardlinkWriteSidecar: true,
        pathTemplate: '{albumArtist}/{album} ({year})/{track2} - {title}',
      },
    });
    assert.equal(saveRes.statusCode, 200);

    // 2. First incremental scan
    const scan1 = await app.inject({ method: 'POST', url: '/api/tracks/scan' });
    assert.equal(scan1.statusCode, 200);
    const scan1Body = scan1.json();
    assert.equal(scan1Body.result.totalFound, 1);
    assert.equal(scan1Body.result.addedOrUpdated, 1);
    assert.equal(scan1Body.stats.pendingScrape, 1);

    // 3. Second incremental scan should skip unchanged file
    const scan2 = await app.inject({ method: 'POST', url: '/api/tracks/scan' });
    const scan2Body = scan2.json();
    assert.equal(scan2Body.result.skippedUnchanged, 1);
    assert.equal(scan2Body.result.addedOrUpdated, 0);

    // 4. Fetch track & verify unscraped track CANNOT be organized
    const listRes = await app.inject({ method: 'GET', url: '/api/tracks' });
    const tracks = listRes.json().tracks;
    assert.equal(tracks.length, 1);
    const trackId = tracks[0].id;

    const blockedOrg = await app.inject({
      method: 'POST',
      url: `/api/tracks/${trackId}/organize`,
    });
    assert.equal(blockedOrg.statusCode, 400);
    assert.ok(blockedOrg.json().error.includes('尚未刮削'));

    // Simulate scraped metadata
    const patchRes = await app.inject({
      method: 'PATCH',
      url: `/api/tracks/${trackId}/metadata`,
      payload: {
        title: '爱在西元前',
        artist: '周杰伦',
        albumArtist: '周杰伦',
        album: '范特西',
        year: 2001,
        trackNumber: 1,
        lyrics: '[00:00.00] 古巴比伦王颁布了汉摩拉比法典',
      },
    });
    assert.equal(patchRes.statusCode, 200);
    assert.equal(patchRes.json().track.status, 'pending_organize');

    // 5. Organize in hardlink PT-safe mode
    const orgRes = await app.inject({
      method: 'POST',
      url: `/api/tracks/${trackId}/organize`,
    });
    assert.equal(orgRes.statusCode, 200);
    const orgTrack = orgRes.json().track;
    assert.equal(orgTrack.status, 'organized');
    assert.ok(orgTrack.targetPath.endsWith('周杰伦/范特西 (2001)/01 - 爱在西元前.flac'));

    // Verify same inode (hardlink) and byte-for-byte identical hash (PT seeding intact!)
    const [srcStat, dstStat] = await Promise.all([
      fs.stat(file1),
      fs.stat(orgTrack.targetPath),
    ]);
    assert.equal(srcStat.ino, dstStat.ino);
    const afterBytes = await fs.readFile(file1);
    assert.equal(sha256(afterBytes), originalHash);

    // Verify sidecar .lrc and .nfo exist
    const targetDirOfTrack = path.dirname(orgTrack.targetPath);
    const lrcContent = await fs.readFile(
      path.join(targetDirOfTrack, '01 - 爱在西元前.lrc'),
      'utf8'
    );
    assert.ok(lrcContent.includes('汉摩拉比法典'));
    const nfoContent = await fs.readFile(
      path.join(targetDirOfTrack, '01 - 爱在西元前.nfo'),
      'utf8'
    );
    assert.ok(nfoContent.includes('<album>范特西</album>'));

    // 5. Modify metadata after organize -> status becomes pending_organize;
    //    re-organizing removes old hardlink & sidecars so no duplicate hardlinks remain!
    const oldTargetPath = orgTrack.targetPath;
    const editRes = await app.inject({
      method: 'PATCH',
      url: `/api/tracks/${trackId}/metadata`,
      payload: {
        title: '双截棍',
        album: '范特西重制版',
      },
    });
    assert.equal(editRes.statusCode, 200);
    assert.equal(editRes.json().track.status, 'pending_organize');

    const reOrgRes = await app.inject({
      method: 'POST',
      url: `/api/tracks/${trackId}/organize`,
      payload: {},
    });
    assert.equal(reOrgRes.statusCode, 200);
    const newTargetPath = reOrgRes.json().track.targetPath;
    assert.notEqual(newTargetPath, oldTargetPath);

    // Old hardlink & sidecars must be removed
    await assert.rejects(() => fs.access(oldTargetPath));
    await assert.rejects(() => fs.access(path.join(targetDirOfTrack, '01 - 爱在西元前.nfo')));
    await assert.rejects(() => fs.access(path.join(targetDirOfTrack, '01 - 爱在西元前.lrc')));

    // New hardlink exists and still shares inode with original source file
    const newStat = await fs.stat(newTargetPath);
    assert.equal(srcStat.ino, newStat.ino);

    // 6. Undo organize -> deletes organized hardlink & sidecars, keeps source file intact
    const undoRes = await app.inject({
      method: 'POST',
      url: `/api/tracks/${trackId}/undo-organize`,
      payload: {},
    });
    assert.equal(undoRes.statusCode, 200);
    const undoTrack = undoRes.json().track;
    assert.equal(undoTrack.status, 'pending_organize');
    assert.equal(undoTrack.targetPath, null);
    await assert.rejects(() => fs.access(newTargetPath));
    // Source file must remain completely untouched
    assert.equal(sha256(await fs.readFile(file1)), originalHash);
  } finally {
    await app.close();
    await fs.rm(tmpRoot, { recursive: true, force: true });
  }
});

test('automation settings persistence, validation, and run-now pipeline', async () => {
  const tmpRoot = await fs.mkdtemp(path.join(os.tmpdir(), 'sonictag-auto-'));
  const sourceDir = path.join(tmpRoot, 'source');
  const targetDir = path.join(tmpRoot, 'target');
  const dbPath = path.join(tmpRoot, 'test.sqlite');

  await fs.mkdir(sourceDir, { recursive: true });
  await fs.mkdir(targetDir, { recursive: true });
  await fs.writeFile(path.join(sourceDir, '01 - Test Auto.flac'), Buffer.from('fLaC-auto-test'));

  const { app } = await createServer(dbPath, { disableAuth: true });
  try {
    // 1. Default automation is disabled -> run-now returns 400
    const blockedRes = await app.inject({ method: 'POST', url: '/api/automation/run-now' });
    assert.equal(blockedRes.statusCode, 400);

    // 2. Enable automation with autoScan only (poll mode) & clamp invalid values
    const saveRes = await app.inject({
      method: 'PUT',
      url: '/api/settings',
      payload: {
        sourceDir,
        targetDir,
        automation: {
          enabled: true,
          autoScan: {
            enabled: true,
            mode: 'poll',
            intervalMinutes: 0, // should clamp to 1
            settleDelaySeconds: 1, // should clamp to 3
            runOnStartup: false,
          },
          autoScrape: {
            enabled: false,
            scope: 'new_only',
            maxPerRun: 20,
            skipFailed: true,
          },
          autoOrganize: {
            enabled: false,
            scope: 'new_only',
            minMatchScore: 120, // should clamp to 100
            requireCover: true,
            requireLyrics: false,
            maxPerRun: 10,
          },
        },
      },
    });
    assert.equal(saveRes.statusCode, 200);
    const savedAuto = saveRes.json().settings.automation;
    assert.equal(savedAuto.enabled, true);
    assert.equal(savedAuto.autoScan.intervalMinutes, 1);
    assert.equal(savedAuto.autoScan.settleDelaySeconds, 3);
    assert.equal(savedAuto.autoOrganize.minMatchScore, 100);

    // 3. Run automation now -> scans new track
    const runRes = await app.inject({ method: 'POST', url: '/api/automation/run-now' });
    assert.equal(runRes.statusCode, 200);
    const runBody = runRes.json();
    assert.equal(runBody.stats.total, 1);
    assert.ok(runBody.status.lastResult.includes('扫描新增 1 首'));

    // 4. Status endpoint reflects enabled state and nextScheduledAt
    const statusRes = await app.inject({ method: 'GET', url: '/api/automation/status' });
    assert.equal(statusRes.statusCode, 200);
    assert.equal(statusRes.json().status.enabled, true);
    assert.ok(statusRes.json().status.nextScheduledAt);
  } finally {
    await app.close();
    await fs.rm(tmpRoot, { recursive: true, force: true });
  }
});

test('version utility and /api/version endpoint', async () => {
  assert.ok(/^\d+\.\d+\.\d+/.test(getCurrentVersion()));

  const tmpRoot = await fs.mkdtemp(path.join(os.tmpdir(), 'sonictag-ver-test-'));
  const dbPath = path.join(tmpRoot, 'test.sqlite');
  const { app } = await createServer(dbPath, { disableAuth: true });

  try {
    const res = await app.inject({ method: 'GET', url: '/api/version' });
    assert.equal(res.statusCode, 200);
    assert.equal(res.json().version, getCurrentVersion());

    const envRes = await app.inject({ method: 'GET', url: '/api/environment' });
    assert.equal(envRes.statusCode, 200);
    const env = envRes.json().environment;
    assert.ok(Array.isArray(env.checks));
    assert.equal(env.checks.length, 1);
    assert.equal(env.checks[0].id, 'ffmpeg');
  } finally {
    await app.close();
    await fs.rm(tmpRoot, { recursive: true, force: true });
  }
});

test('auth: mandatory initial setup, route guard, login, change password, logout', async () => {
  const { app } = await createServer(':memory:');

  try {
    // 1. Fresh DB requires mandatory password setup
    const status1 = await app.inject({ method: 'GET', url: '/api/auth/status' });
    assert.equal(status1.statusCode, 200);
    assert.equal(status1.json().needsPasswordSetup, true);
    assert.equal(status1.json().authenticated, false);

    // 2. Protected endpoints are blocked before password setup
    const blockedBeforeSetup = await app.inject({ method: 'GET', url: '/api/tracks' });
    assert.equal(blockedBeforeSetup.statusCode, 403);
    assert.equal(blockedBeforeSetup.json().code, 'PASSWORD_SETUP_REQUIRED');

    // 3. Setup rejects short password
    const shortSetup = await app.inject({
      method: 'POST',
      url: '/api/auth/setup',
      payload: { password: '123' },
    });
    assert.equal(shortSetup.statusCode, 400);

    // 4. Valid initial password setup issues session cookie
    const setupRes = await app.inject({
      method: 'POST',
      url: '/api/auth/setup',
      payload: { password: 'InitialPassword123' },
    });
    assert.equal(setupRes.statusCode, 200);
    assert.equal(setupRes.json().authenticated, true);
    assert.equal(setupRes.json().needsPasswordSetup, false);
    const setCookieHeader = String(setupRes.headers['set-cookie'] || '');
    const cookiePair1 = setCookieHeader.split(';')[0];
    assert.ok(cookiePair1.startsWith('sonictag_session='));

    // 5. Repeat setup is forbidden once password exists
    const repeatSetup = await app.inject({
      method: 'POST',
      url: '/api/auth/setup',
      payload: { password: 'AnotherPassword123' },
    });
    assert.equal(repeatSetup.statusCode, 400);

    // 6. Protected endpoint works with cookie, blocked without cookie
    const authedTracks = await app.inject({
      method: 'GET',
      url: '/api/tracks',
      headers: { cookie: cookiePair1 },
    });
    assert.equal(authedTracks.statusCode, 200);

    const unauthedTracks = await app.inject({ method: 'GET', url: '/api/tracks' });
    assert.equal(unauthedTracks.statusCode, 401);

    // 7. Login with wrong vs correct password
    const badLogin = await app.inject({
      method: 'POST',
      url: '/api/auth/login',
      payload: { password: 'WrongPassword' },
    });
    assert.equal(badLogin.statusCode, 401);

    const goodLogin = await app.inject({
      method: 'POST',
      url: '/api/auth/login',
      payload: { password: 'InitialPassword123' },
    });
    assert.equal(goodLogin.statusCode, 200);
    const cookiePair2 = String(goodLogin.headers['set-cookie'] || '').split(';')[0];
    assert.ok(cookiePair2.startsWith('sonictag_session='));

    // 8. Change password invalidates previous sessions and issues fresh cookie
    const changeRes = await app.inject({
      method: 'POST',
      url: '/api/auth/change-password',
      headers: { cookie: cookiePair2 },
      payload: {
        currentPassword: 'InitialPassword123',
        newPassword: 'UpdatedPassword456',
      },
    });
    assert.equal(changeRes.statusCode, 200);
    const cookiePair3 = String(changeRes.headers['set-cookie'] || '').split(';')[0];
    assert.ok(cookiePair3.startsWith('sonictag_session='));

    // Old session cookie1 is now invalidated
    const revokedCheck = await app.inject({
      method: 'GET',
      url: '/api/tracks',
      headers: { cookie: cookiePair1 },
    });
    assert.equal(revokedCheck.statusCode, 401);

    // New session cookie3 works
    const freshCheck = await app.inject({
      method: 'GET',
      url: '/api/tracks',
      headers: { cookie: cookiePair3 },
    });
    assert.equal(freshCheck.statusCode, 200);

    // 9. Logout clears session
    const logoutRes = await app.inject({
      method: 'POST',
      url: '/api/auth/logout',
      headers: { cookie: cookiePair3 },
    });
    assert.equal(logoutRes.statusCode, 200);
    const afterLogout = await app.inject({
      method: 'GET',
      url: '/api/tracks',
      headers: { cookie: cookiePair3 },
    });
    assert.equal(afterLogout.statusCode, 401);
  } finally {
    await app.close();
  }
});

test('scraper scoring: normalizes Traditional/Simplified Chinese and penalizes album mismatch', () => {
  const query = {
    title: '全是爱',
    artist: 'Beyond',
    album: '海闊天空',
    duration: 240,
  };

  const rightAlbum = scoreCandidate(query, {
    title: '全是爱',
    artist: 'BEYOND',
    album: '海阔天空',
    duration: 240,
  });
  const wrongAlbum = scoreCandidate(query, {
    title: '全是爱',
    artist: 'BEYOND',
    album: '凭著爱',
    duration: 240,
  });

  assert.equal(rightAlbum.score, 100);
  assert.ok(rightAlbum.reason.includes('专辑一致'));
  assert.ok(wrongAlbum.score < 82, `expected wrong album score < 82, got ${wrongAlbum.score}`);
});

test('inferAlbumFromRelativePath and buildSearchKeyword handle folder hints and album search', () => {
  assert.equal(
    inferAlbumFromRelativePath('Beyond - 海闊天空 (1993) [FLAC]/05 - 全是爱.flac'),
    '海闊天空'
  );
  assert.equal(
    inferAlbumFromRelativePath('Beyond - 海闊天空 (1993)/CD1/01.flac'),
    '海闊天空'
  );
  assert.equal(inferAlbumFromRelativePath('01 - single.flac'), undefined);

  assert.equal(
    buildSearchKeyword({
      title: '全是爱',
      artist: 'Beyond',
      album: '海阔天空',
    }),
    '全是爱 Beyond 海阔天空'
  );
  assert.equal(
    inferArtistFromRelativePath('Alan Tam - Good Time sacd 24-88 flac/01.flac'),
    'Alan Tam'
  );
});

test('scraper scoring: penalizes mismatched artist and recognizes dynamic artistAliases', () => {
  const wrongArtist = scoreCandidate(
    {
      title: 'Safe And Sound',
      artist: 'Alan Tam',
      artistAliases: ['谭咏麟'],
      album: 'Good Time',
      duration: 240,
    },
    {
      title: 'Safe And Sound',
      artist: 'Chris Cornell',
      album: 'Good Time',
      duration: 240,
    }
  );
  assert.ok(
    wrongArtist.score < 55,
    `expected mismatched artist score < 55, got ${wrongArtist.score}`
  );

  const aliasArtist = scoreCandidate(
    {
      title: '一生中最爱',
      artist: 'Alan Tam',
      artistAliases: ['谭咏麟'],
      album: 'Good Time',
      duration: 240,
    },
    {
      title: '一生中最爱',
      artist: '谭咏麟',
      album: 'Good Time',
      duration: 240,
    }
  );
  assert.equal(aliasArtist.score, 100);

  const wrongTitleSameAlbum = scoreCandidate(
    {
      title: '長城',
      artist: 'Beyond',
      album: '繼續革命',
      duration: 290,
    },
    {
      title: '可否冲破',
      artist: 'BEYOND',
      album: '继续革命',
      duration: 287,
    }
  );
  assert.ok(
    wrongTitleSameAlbum.score < 55,
    `expected wrong-title same-album score < 55, got ${wrongTitleSameAlbum.score}`
  );

  const liveAlbumHit = scoreCandidate(
    {
      title: '獻世 (Cantonese Live Version)',
      artist: 'Jay Chou (周杰倫)',
      album: 'Huo Yuan Chia (霍元甲)',
      duration: 274,
    },
    {
      title: '献世 (Live)',
      artist: '周杰伦',
      album: '霍元甲',
      duration: 274,
    }
  );
  const albumlessSingle = scoreCandidate(
    {
      title: '獻世 (Cantonese Live Version)',
      artist: 'Jay Chou (周杰倫)',
      album: 'Huo Yuan Chia (霍元甲)',
      duration: 274,
    },
    {
      title: '献世',
      artist: '周杰伦',
      album: undefined,
      duration: 259,
    }
  );
  assert.ok(
    liveAlbumHit.score >= 90 && liveAlbumHit.score > albumlessSingle.score,
    `expected live album hit (${liveAlbumHit.score}) >= 90 and > albumless single (${albumlessSingle.score})`
  );
});

test('alignAlbumToLocalTracks aligns English-titled tracks to Chinese album by trackNumber and duration', () => {
  const makeTrack = (id: string, title: string, trackNumber: number, duration: number) =>
    ({
      id,
      sourcePath: `/music/${id}.flac`,
      relativePath: `Alan Tam - Good Time/${id}.flac`,
      fileName: `${id}.flac`,
      ext: '.flac',
      fileSize: 1000,
      mtimeMs: 1000,
      status: 'pending_scrape' as const,
      originalMeta: {
        title,
        artist: 'Alan Tam',
        album: 'Good Time',
        trackNumber,
        duration,
      },
      scrapedMeta: null,
      matchedSource: null,
      albumGroupKey: 'dir::alan tam - good time',
      targetPath: null,
      organizedAt: null,
      organizeMode: null,
      lastError: null,
      candidates: [],
      createdAt: '',
      updatedAt: '',
    });

  const localTracks = [
    makeTrack('t1', 'Untangled', 1, 215),
    makeTrack('t2', 'Safe And Sound', 2, 248),
    makeTrack('t3', 'Positive', 3, 230),
  ];

  const aligned = alignAlbumToLocalTracks(
    localTracks,
    {
      sourceId: 'netease',
      albumId: '999',
      albumTitle: 'Good Time',
      albumArtist: '谭咏麟',
      year: 1999,
      tracks: [
        { sourceTrackId: 's1', title: '千载不变', artist: '谭咏麟', trackNumber: 1, duration: 215 },
        { sourceTrackId: 's2', title: '幻影', artist: '谭咏麟', trackNumber: 2, duration: 248 },
        { sourceTrackId: 's3', title: '正能量', artist: '谭咏麟', trackNumber: 3, duration: 230 },
      ],
    },
    'Good Time',
    ['Alan Tam', '谭咏麟']
  );

  assert.ok(aligned);
  assert.equal(aligned.matches.get('t1')?.title, '千载不变');
  assert.equal(aligned.matches.get('t2')?.title, '幻影');
  assert.equal(aligned.matches.get('t3')?.title, '正能量');
});

test('alignAlbumToLocalTracks does not steal another track by duration when remote track is missing', () => {
  const makeTrack = (id: string, title: string, trackNumber: number, duration: number) => ({
    id,
    sourcePath: `/music/Beyond - 繼續革命/${trackNumber}. ${title}.flac`,
    relativePath: `Beyond - 繼續革命/${trackNumber}. ${title}.flac`,
    fileName: `${trackNumber}. ${title}.flac`,
    ext: '.flac',
    fileSize: 1000,
    mtimeMs: 1000,
    status: 'pending_scrape' as const,
    originalMeta: { title, artist: 'Beyond', album: '繼續革命', trackNumber, discNumber: 1, duration },
    scrapedMeta: null,
    matchedSource: null,
    albumGroupKey: 'beyond::繼續革命',
    targetPath: null,
    organizedAt: null,
    organizeMode: null,
    lastError: null,
    candidates: [],
    createdAt: '',
    updatedAt: '',
  });

  const localTracks = [
    makeTrack('t1', '長城', 1, 290),
    makeTrack('t2', '農民', 2, 316),
    makeTrack('t9', '繼續沉醉', 9, 288),
  ];

  const aligned = alignAlbumToLocalTracks(
    localTracks,
    {
      sourceId: 'netease',
      albumId: '34238',
      albumTitle: '继续革命',
      albumArtist: 'Beyond',
      year: 1992,
      tracks: [
        // Track 1 (长城) is missing on remote
        { sourceTrackId: 's2', title: '农民', artist: 'Beyond', trackNumber: 2, duration: 317 },
        { sourceTrackId: 's9', title: '继续沉醉', artist: 'Beyond', trackNumber: 9, duration: 288 },
      ],
    },
    '繼續革命',
    ['Beyond']
  );

  assert.ok(aligned);
  assert.equal(aligned.matches.get('t1'), undefined);
  assert.equal(aligned.matches.get('t2')?.title, '农民');
  assert.equal(aligned.matches.get('t9')?.title, '继续沉醉');
});

test('pickBestAlignedAlbum prefers a lower-priority source with 100% track coverage over partial higher-priority source', () => {
  const makeTrack = (id: string, title: string, trackNumber: number, duration: number) => ({
    id,
    sourcePath: `/music/Beyond - 繼續革命/${trackNumber}. ${title}.flac`,
    relativePath: `Beyond - 繼續革命/${trackNumber}. ${title}.flac`,
    fileName: `${trackNumber}. ${title}.flac`,
    ext: '.flac',
    fileSize: 1000,
    mtimeMs: 1000,
    status: 'pending_scrape' as const,
    originalMeta: { title, artist: 'Beyond', album: '繼續革命', trackNumber, discNumber: 1, duration },
    scrapedMeta: null,
    matchedSource: null,
    albumGroupKey: 'beyond::繼續革命',
    targetPath: null,
    organizedAt: null,
    organizeMode: null,
    lastError: null,
    candidates: [],
    createdAt: '',
    updatedAt: '',
  });

  const localTracks = [
    makeTrack('t1', '長城', 1, 290),
    makeTrack('t2', '農民', 2, 316),
    makeTrack('t9', '繼續沉醉', 9, 288),
  ];

  const picked = pickBestAlignedAlbum(
    localTracks,
    [
      {
        sourceId: 'netease',
        albumId: '34238',
        albumTitle: '继续革命',
        albumArtist: 'Beyond',
        year: 1992,
        tracks: [
          { sourceTrackId: 'n2', title: '农民', artist: 'Beyond', trackNumber: 2, duration: 317 },
          { sourceTrackId: 'n9', title: '继续沉醉', artist: 'Beyond', trackNumber: 9, duration: 288 },
        ],
      },
      {
        sourceId: 'itunes',
        albumId: '1705353849',
        albumTitle: '繼續革命',
        albumArtist: 'Beyond',
        year: 1992,
        tracks: [
          { sourceTrackId: 'i1', title: '長城', artist: 'Beyond', trackNumber: 1, duration: 291 },
          { sourceTrackId: 'i2', title: '農民', artist: 'Beyond', trackNumber: 2, duration: 317 },
          { sourceTrackId: 'i9', title: '繼續沉醉', artist: 'Beyond', trackNumber: 9, duration: 288 },
        ],
      },
    ],
    '繼續革命',
    ['Beyond'],
    ['netease', 'qq', 'itunes']
  );

  assert.ok(picked);
  assert.equal(picked.release.sourceId, 'itunes');
  assert.equal(picked.matches.size, 3);
  assert.equal(picked.matches.get('t1')?.title, '長城');
});

test('resolveAiEndpoint handles base URLs and full endpoint URLs for all 3 API types', () => {
  assert.equal(
    resolveAiEndpoint('https://api.openai.com/v1', 'openai'),
    'https://api.openai.com/v1/chat/completions'
  );
  assert.equal(
    resolveAiEndpoint('https://api.deepseek.com/', 'openai'),
    'https://api.deepseek.com/v1/chat/completions'
  );
  assert.equal(
    resolveAiEndpoint('https://custom.proxy/v1/chat/completions', 'openai'),
    'https://custom.proxy/v1/chat/completions'
  );
  assert.equal(
    resolveAiEndpoint('https://api.anthropic.com', 'anthropic'),
    'https://api.anthropic.com/v1/messages'
  );
  assert.equal(
    resolveAiEndpoint('https://api.openai.com/v1', 'openai-responses'),
    'https://api.openai.com/v1/responses'
  );
});

test('parseMetadataFromPath extracts artist, album, year, discNumber, and trackNumber for CD1/CD2 and tagless files', () => {
  const sourceDir = '/music/source';

  const cd1 = parseMetadataFromPath(
    '/music/source/Beyond - 海闊天空 (1993) FLAC/CD1/01 - 海闊天空.flac',
    sourceDir
  );
  assert.equal(cd1.title, '海闊天空');
  assert.equal(cd1.artist, 'Beyond');
  assert.equal(cd1.album, '海闊天空');
  assert.equal(cd1.year, 1993);
  assert.equal(cd1.discNumber, 1);
  assert.equal(cd1.trackNumber, 1);

  const cd2 = parseMetadataFromPath(
    '/music/source/Beyond - 海闊天空 (1993) FLAC/CD2/02. 情人.flac',
    sourceDir
  );
  assert.equal(cd2.title, '情人');
  assert.equal(cd2.artist, 'Beyond');
  assert.equal(cd2.album, '海闊天空');
  assert.equal(cd2.discNumber, 2);
  assert.equal(cd2.trackNumber, 2);

  const nested = parseMetadataFromPath(
    '/music/source/张信哲/知道 (1992) FLAC/03. 难以抗拒你容颜.flac',
    sourceDir
  );
  assert.equal(nested.title, '难以抗拒你容颜');
  assert.equal(nested.artist, '张信哲');
  assert.equal(nested.album, '知道');
  assert.equal(nested.year, 1992);
  assert.equal(nested.trackNumber, 3);

  const placeholderResolved = resolveEffectiveQueryMeta(
    '光良 - 台北下着雨的星期天 (2013) [FLAC]/CD1/01.台北下着雨的星期天.flac',
    '01.台北下着雨的星期天.flac',
    {
      title: 'Track01',
      artist: '未知艺术家',
      album: '未知标题',
    }
  );
  assert.equal(placeholderResolved.title, '台北下着雨的星期天');
  assert.equal(placeholderResolved.artist, '光良');
  assert.equal(placeholderResolved.album, '台北下着雨的星期天');
});

test('extractLyricsSnippet strips headers and timestamps and audit endpoints require explicit trackIds', async () => {
  const snippet = extractLyricsSnippet(
    '[ti:轨迹]\n[ar:周杰伦]\n[00:19.51]怎么隐藏我的悲伤\n[00:32.08]你的发香散的匆忙'
  );
  assert.equal(snippet, '怎么隐藏我的悲伤 / 你的发香散的匆忙');

  const { app } = await createServer(':memory:', { disableAuth: true });
  try {
    const emptyCheck = await app.inject({
      method: 'POST',
      url: '/api/audit/check',
      payload: { trackIds: [] },
    });
    assert.equal(emptyCheck.statusCode, 400);

    const listRes = await app.inject({
      method: 'GET',
      url: '/api/audit/tracks',
    });
    assert.equal(listRes.statusCode, 200);
    const body = listRes.json() as { tracks: unknown[] };
    assert.ok(Array.isArray(body.tracks));
  } finally {
    await app.close();
  }
});

test('isMixedOrCompilationFolder detects multi-album dumps while keeping real albums intact', () => {
  const mk = (
    relativePath: string,
    album?: string,
    trackNumber?: number,
    discNumber = 1
  ) =>
    ({
      id: relativePath,
      sourcePath: `/m/${relativePath}`,
      relativePath,
      fileName: path.basename(relativePath),
      ext: '.flac',
      fileSize: 1000,
      mtimeMs: 0,
      status: 'pending_scrape',
      originalMeta: { title: path.basename(relativePath, '.flac'), album, trackNumber, discNumber },
      scrapedMeta: null,
      matchedSource: null,
      albumGroupKey: 'dir::test',
      targetPath: null,
      organizedAt: null,
      organizeMode: null,
      lastError: null,
      candidates: [],
      createdAt: '',
      updatedAt: '',
    }) as any;

  // Real single album -> false
  assert.equal(
    isMixedOrCompilationFolder([
      mk('周杰伦 - 范特西/01 - 爱在西元前.flac', '范特西', 1),
      mk('周杰伦 - 范特西/02 - 爸我回来了.flac', '范特西', 2),
      mk('周杰伦 - 范特西/03 - 简单爱.flac', '范特西', 3),
    ]),
    false
  );

  // Mixed original albums in same folder -> true
  assert.equal(
    isMixedOrCompilationFolder([
      mk('下载音乐/爱在西元前.flac', '范特西', 1),
      mk('下载音乐/七里香.flac', '七里香', 4),
    ]),
    true
  );

  // Compilation folder name -> true
  assert.equal(
    isMixedOrCompilationFolder([
      mk('车载无损热歌合集/01. 轨迹.flac', undefined, 1),
      mk('车载无损热歌合集/02. 海阔天空.flac', undefined, 2),
    ]),
    true
  );

  // Multiple duplicate track numbers on same disc -> true
  assert.equal(
    isMixedOrCompilationFolder([
      mk('混装/01 - A.flac', undefined, 1),
      mk('混装/01 - B.flac', undefined, 1),
      mk('混装/02 - C.flac', undefined, 2),
      mk('混装/02 - D.flac', undefined, 2),
    ]),
    true
  );
});
