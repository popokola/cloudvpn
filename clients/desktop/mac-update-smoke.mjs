import {execFileSync} from 'node:child_process';
import {mkdtemp, mkdir, copyFile, rm, stat} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join, resolve} from 'node:path';
import assert from 'node:assert/strict';
import {replaceMacApp} from './mac-update.mjs';

const stage = await mkdtemp(join(tmpdir(), 'cv-swap-test-'));
try {
  const app = join(stage, 'CloudVPN.app');
  const resources = join(app, 'Contents', 'Resources');
  const source = resolve('release/CloudVPN-darwin-arm64/CloudVPN.app');
  const archive = join(stage, 'preview.zip');
  await mkdir(resources, {recursive: true});
  await copyFile(join(source, 'Contents/Resources/cloudvpn-swap'), join(resources, 'cloudvpn-swap'));
  execFileSync('/usr/bin/ditto', ['-c', '-k', '--keepParent', source, archive]);
  const before = (await stat(app)).ino;
  await assert.rejects(replaceMacApp(resources, archive, '0.0.0'), /incompatible/);
  assert.equal((await stat(app)).ino, before);
  const {default: {version}} = await import('./package.json', {with: {type: 'json'}});
  await replaceMacApp(resources, archive, version);
  assert.notEqual((await stat(app)).ino, before);
  execFileSync('/usr/bin/codesign', ['--verify', '--deep', '--strict', app]);
} finally {
  await rm(stage, {recursive: true, force: true});
}
