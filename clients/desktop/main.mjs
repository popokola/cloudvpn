import {app, BrowserWindow, ipcMain} from 'electron';
import {join} from 'node:path';
import {fileURLToPath, pathToFileURL} from 'node:url';
import {CloudVPNAPI} from './api.mjs';
import {makeTunnel} from './tunnel.mjs';

const directory = fileURLToPath(new URL('.', import.meta.url));
const page = join(directory, 'dist', 'index.html');
const pageURL = pathToFileURL(page).href;
const api = new CloudVPNAPI(process.env.CLOUDVPN_API_ORIGIN);
const tunnel = makeTunnel({
  platform: process.platform,
  resourcesPath: process.resourcesPath,
  projectPath: directory,
  packaged: app.isPackaged
});

function handle(channel, action) {
  ipcMain.handle(channel, async (event, ...args) => {
    if (event.senderFrame?.url !== pageURL || event.senderFrame !== event.sender.mainFrame) {
      throw new Error('Origine non autorisée.');
    }
    try {
      return {data: await action(...args)};
    } catch (error) {
      return {error: error.message};
    }
  });
}

function createWindow() {
  const window = new BrowserWindow({
    title: 'CloudVPN',
    width: 900,
    height: 680,
    minWidth: 420,
    minHeight: 440,
    backgroundColor: '#f6f7fa',
    webPreferences: {
      preload: join(directory, 'preload.cjs'),
      nodeIntegration: false,
      contextIsolation: true,
      sandbox: true
    }
  });
  window.webContents.setWindowOpenHandler(() => ({action: 'deny'}));
  window.webContents.on('will-navigate', event => event.preventDefault());
  window.webContents.session.setPermissionRequestHandler((_contents, _permission, callback) => callback(false));
  window.loadFile(page);
}

if (!app.requestSingleInstanceLock()) {
  app.quit();
} else {
  let changingTunnel = false;
  async function changeTunnel(action) {
    if (changingTunnel) throw new Error('Le changement de connexion est déjà en cours.');
    changingTunnel = true;
    try {
      return await action();
    } finally {
      changingTunnel = false;
    }
  }

  handle('cloudvpn:login', (email, password) => api.login(email, password));
  handle('cloudvpn:sessions', () => api.sessions());
  handle('cloudvpn:tunnel', () => tunnel.status());
  handle('cloudvpn:connect', name => changeTunnel(async () => {
    if (!(await tunnel.status()).available) throw new Error('Le module VPN macOS est indisponible.');
    const selected = (await api.sessions()).find(session => session.name === name && session.profile);
    const expires = Date.parse(selected?.expires) / 1000;
    if (!Number.isFinite(expires) || expires * 1000 <= Date.now()) {
      throw new Error('Ce profil VPN est indisponible ou expiré.');
    }
    return tunnel.connect(name, await api.profile(name), expires);
  }));
  handle('cloudvpn:disconnect', () => changeTunnel(() => tunnel.disconnect()));
  handle('cloudvpn:logout', () => changeTunnel(async () => {
    const state = await tunnel.status();
    if (state.available && state.status !== 'disconnected') await tunnel.disconnect();
    await api.logout();
  }));

  app.whenReady().then(createWindow);
  app.on('activate', () => {
    if (BrowserWindow.getAllWindows().length === 0) createWindow();
  });
  app.on('second-instance', () => BrowserWindow.getAllWindows()[0]?.focus());
  app.on('window-all-closed', () => {
    if (process.platform !== 'darwin') app.quit();
  });
}
