import test from 'node:test';
import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import {mkdtemp, readdir, rm, writeFile} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {checkUpdate, downloadUpdate, newer, verifyUpdate} from './updates.mjs';

const origin = 'https://cloudvpn.example';
const sha256 = createHash('sha256').update('test').digest('hex');
const info = {version: '0.1.5', platform: 'windows', arch: 'x64', preview: false, sha256,
  downloadUrl: 'https://example.org/file'};

test('numeric versions never downgrade and reject malformed releases', () => {
  assert.ok(newer('0.1.10', '0.1.9'));
  assert.ok(!newer('0.1.4', '0.1.4'));
  assert.ok(!newer('0.2.5', '1.0.0'));
  assert.throws(() => newer('0.1.5/other', '0.1.4'));
});

test('pin download origin, platform and file name', async () => {
  const request = async body => checkUpdate(origin, '0.1.4', 'win32', 'x64', async () => Response.json(body));
  assert.equal((await request(info)).url, 'https://github.com/popokola/cloudvpn/releases/download/v0.1.5/CloudVPN-Setup-x64.exe');
  assert.equal(await request({...info, version: '0.1.3'}), null);
  await assert.rejects(request({...info, arch: 'arm64'}));
  await assert.rejects(request({...info, sha256: 'abc'}));
  await assert.rejects(request({...info, preview: true}));
});

test('legacy API fallback serves Apple Silicon preview only on 404', async () => {
  const urls = [];
  const update = await checkUpdate(origin, '0.1.4', 'darwin', 'arm64', async url => {
    urls.push(url);
    if (urls.length === 1) return new Response(null, {status: 404});
    return Response.json({tag_name: 'v0.1.5', assets: [
      {name: 'CloudVPN-macOS-arm64-preview.zip', digest: 'sha256:' + sha256}
    ]});
  });
  assert.equal(update.version, '0.1.5');
  assert.deepEqual(urls, [origin + '/api/updates?platform=macos&arch=arm64',
    'https://api.github.com/repos/popokola/cloudvpn/releases/latest']);
  for (const status of [429, 503]) {
    let calls = 0;
    await assert.rejects(checkUpdate(origin, '0.1.4', 'win32', 'x64', async () => {
      calls++;
      return new Response(null, {status});
    }));
    assert.equal(calls, 1);
  }
});

test('remove broken downloads and detect tampering before installation', async t => {
  const root = await mkdtemp(join(tmpdir(), 'cv-test-'));
  t.after(() => rm(root, {force: true, recursive: true}));
  const update = {sha256, file: 'setup.exe'};
  const get = text => downloadUpdate(update, root, () => {}, async () => new Response(text));
  await assert.rejects(get('bad'), /SHA-256/);
  assert.deepEqual(await readdir(root), []);
  const path = await get('test');
  await writeFile(path, 'changed');
  await assert.rejects(verifyUpdate(path, sha256), /SHA-256/);
});
