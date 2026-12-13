import {packager} from '@electron/packager';
import {execFileSync} from 'node:child_process';
import {mkdtempSync, rmSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {join} from 'node:path';

const temporary = mkdtempSync(join(tmpdir(), 'cloudvpn-vault-'));
const swap = join(temporary, 'cloudvpn-swap');
const vault = join(temporary, 'cloudvpn-session-vault');
try {
  execFileSync('xcrun', [
    'swiftc', '-O', '-target', 'arm64-apple-macosx14.0',
    '-module-cache-path', join(temporary, 'module-cache'),
    join(import.meta.dirname, 'session-vault.swift'), '-o', vault
  ], {stdio: 'inherit'});

  execFileSync('xcrun', [
    'swiftc', '-O', '-target', 'arm64-apple-macosx14.0',
    '-module-cache-path', join(temporary, 'module-cache'),
    join(import.meta.dirname, 'swap-app.swift'), '-o', swap
  ], {stdio: 'inherit'});

  await packager({
    dir: import.meta.dirname,
    name: 'CloudVPN',
    icon: 'CloudVPN.icns',
    platform: 'darwin',
    arch: 'arm64',
    out: 'release',
    overwrite: true,
    asar: true,
    extraResource: [vault, swap],
    ignore: /^\/release(\/|$)/,
    electronZipDir: process.env.CLOUDVPN_ELECTRON_ZIP_DIR,
    osxSign: {
      identity: '-',
      identityValidation: false,
      preAutoEntitlements: false,
      preEmbedProvisioningProfile: false,
      continueOnError: false,
      // The local ad hoc signature has no Team ID for library validation.
      optionsForFile: () => ({hardenedRuntime: false})
    }
  });
} finally {
  rmSync(temporary, {recursive: true, force: true});
}
