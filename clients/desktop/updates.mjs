import {createHash} from 'node:crypto';
import {createReadStream, createWriteStream} from 'node:fs';
import {mkdtemp, rm} from 'node:fs/promises';
import {join} from 'node:path';
import {pipeline} from 'node:stream/promises';

const repository = 'popokola/cloudvpn';
const targets = {
  'win32-x64': {platform: 'windows', file: 'CloudVPN-Setup-x64.exe'},
  'darwin-arm64': {platform: 'macos', file: 'CloudVPN-macOS-arm64-preview.zip'}
};
const versionPattern = /^(0|[1-9]\d{0,7})\.(0|[1-9]\d{0,7})\.(0|[1-9]\d{0,7})$/;

export function newer(candidate, installed) {
  if (!versionPattern.test(candidate) || !versionPattern.test(installed)) throw new Error('Version invalide.');
  const current = installed.split('.').map(Number);
  for (const [i, part] of candidate.split('.').entries()) {
    if (+part !== current[i]) return +part > current[i];
  }
  return false;
}

export async function checkUpdate(origin, installed, os = process.platform, arch = process.arch, request = fetch) {
  const target = targets[os + '-' + arch];
  if (!target) throw new Error('Plateforme non prise en charge.');
  const {platform, file} = target;
  const options = {headers: {}, redirect: 'error', signal: AbortSignal.timeout(15000)};
  let response = await request(origin + '/api/updates?platform=' + platform + '&arch=' + arch, options);
  let version, sha256;
  if (response.status === 404) {
    // Older CloudVPN servers do not expose the updates route yet.
    response = await request('https://api.github.com/repos/' + repository + '/releases/latest', options);
    if (!response.ok) throw new Error('GitHub indisponible.');
    const release = await response.json();
    if (release.draft || release.prerelease || !release.tag_name?.startsWith('v')) throw new Error('Release invalide.');
    version = release.tag_name.slice(1);
    const digest = release.assets.find(asset => asset.name === file)?.digest;
    if (digest?.startsWith('sha256:')) sha256 = digest.slice(7);
  } else {
    if (response.status === 429) throw new Error('Trop de vérifications. Réessaie dans une minute.');
    if (!response.ok) throw new Error('Service de mises à jour indisponible.');
    const info = await response.json();
    if (info.platform !== platform || info.arch !== arch || info.preview !== (os === 'darwin')) {
      throw new Error('Paquet incompatible.');
    }
    ({version, sha256} = info);
  }
  if (!newer(version, installed)) return null;
  if (!/^[a-f0-9]{64}$/.test(sha256)) throw new Error('Empreinte invalide.');
  // Never take a URL or a file name from the renderer or the API.
  return {version, sha256, file, url: 'https://github.com/' + repository + '/releases/download/v' + version + '/' + file};
}

export async function verifyUpdate(path, expected) {
  const hash = createHash('sha256');
  for await (const chunk of createReadStream(path)) hash.update(chunk);
  if (hash.digest('hex') !== expected) throw new Error('Empreinte SHA-256 incorrecte.');
}

export async function downloadUpdate(update, root, progress, request = fetch) {
  const response = await request(update.url, {signal: AbortSignal.timeout(15 * 60000)});
  if (!response.ok || !response.body) throw new Error('Téléchargement impossible.');
  const directory = await mkdtemp(join(root, 'cloudvpn-update-'));
  const path = join(directory, update.file);
  try {
    let bytes = 0;
    const total = Number(response.headers.get('content-length'));
    await pipeline(response.body, async function* (stream) {
      for await (const chunk of stream) {
        bytes += chunk.length;
        if (bytes > 512 * 1024 * 1024) throw new Error('Paquet trop volumineux.');
        progress(total ? Math.min(99, Math.floor(100 * bytes / total)) : null);
        yield chunk;
      }
    }, createWriteStream(path, {flags: 'wx', mode: 0o600}));
    await verifyUpdate(path, update.sha256);
    return path;
  } catch (error) {
    await rm(directory, {force: true, recursive: true});
    throw error;
  }
}
