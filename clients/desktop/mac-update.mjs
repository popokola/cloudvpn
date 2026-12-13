import {execFile} from 'node:child_process';
import {promisify} from 'node:util';
import {lstat, mkdtemp, rm} from 'node:fs/promises';
import {basename, dirname, join, resolve} from 'node:path';

const run = promisify(execFile);

export async function replaceMacApp(resources, archive, version) {
  const app = resolve(resources, '../..');
  if (basename(app) !== 'CloudVPN.app' || app.includes('/AppTranslocation/')) {
    throw new Error('Déplace CloudVPN.app dans Applications et relance-la.');
  }
  const stage = await mkdtemp(join(dirname(app), '.cloudvpn-update-'));
  try {
    await run('/usr/bin/ditto', ['-x', '-k', archive, stage]);
    const next = join(stage, 'CloudVPN.app');
    if (!(await lstat(next)).isDirectory()) throw new Error('Application invalide.');
    const plist = join(next, 'Contents', 'Info.plist');
    for (const [key, expected] of [['CFBundleIdentifier', 'com.electron.cloudvpn'], ['CFBundleShortVersionString', version]]) {
      const {stdout} = await run('/usr/bin/plutil', ['-extract', key, 'raw', plist]);
      if (stdout.trim() !== expected) throw new Error('Version macOS incompatible.');
    }
    await run('/usr/bin/codesign', ['--verify', '--deep', '--strict', next]);
    await run(join(resources, 'cloudvpn-swap'), [app, next]);
  } finally {
    await rm(stage, {recursive: true, force: true}).catch(() => {});
  }
}
