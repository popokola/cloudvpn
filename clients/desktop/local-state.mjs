import {app, safeStorage} from 'electron';
import {spawn} from 'node:child_process';
import {once} from 'node:events';
import {readFileSync, renameSync, rmSync, writeFileSync} from 'node:fs';
import {join} from 'node:path';
import {buffer} from 'node:stream/consumers';

function read(name) {
  try {
    return readFileSync(join(app.getPath('userData'), name));
  } catch (error) {
    if (error.code === 'ENOENT') return null;
    throw error;
  }
}

function write(name, data) {
  const path = join(app.getPath('userData'), name);
  const temporary = path + '.tmp';
  writeFileSync(temporary, data, {mode: 0o600});
  renameSync(temporary, path);
}

const themes = ['system', 'light', 'dark'];

async function runVault(operation, input) {
  if (process.platform === 'win32') {
    if (!await safeStorage.isAsyncEncryptionAvailable()) throw new Error('Stockage sécurisé Windows indisponible.');
    return operation === 'seal' ? safeStorage.encryptStringAsync(input) : (await safeStorage.decryptStringAsync(input)).result;
  }
  const executable = join(process.resourcesPath, 'cloudvpn-session-vault');
  const child = spawn(executable, [operation], {stdio: ['pipe', 'pipe', 'ignore'], timeout: 5000});
  const result = once(child, 'close');
  child.stdin.on('error', () => {});
  child.stdin.end(input);
  const [[status], output] = await Promise.all([result, buffer(child.stdout)]);
  if (status !== 0) throw new Error('Le stockage sécurisé est indisponible.');
  return output;
}

export function loadTheme() {
  const saved = read('appearance')?.toString();
  return themes.includes(saved) ? saved : 'system';
}

export function saveTheme(theme) {
  if (!themes.includes(theme)) throw new Error('Apparence invalide.');
  write('appearance', theme);
}

const sessionFile = 'sealed-session';

export const rememberedSession = {
  async load(origin) {
    const encrypted = read(sessionFile);
    if (!encrypted) return null;
    const saved = JSON.parse(await runVault('open', encrypted));
    return saved.origin === origin ? saved.session ?? saved.cookie : null;
  },

  async save(origin, session, isCurrent) {
    const encrypted = await runVault('seal', JSON.stringify({origin, session}));
    if (isCurrent()) write(sessionFile, encrypted);
  },

  clear() {
    rmSync(join(app.getPath('userData'), sessionFile), {force: true});
  }
};
