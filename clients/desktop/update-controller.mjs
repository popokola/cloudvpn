import {app, BrowserWindow, dialog, shell} from 'electron';
import {mkdir, writeFile, rm} from 'node:fs/promises';
import {dirname, join} from 'node:path';
import {checkUpdate, downloadUpdate, verifyUpdate} from './updates.mjs';
import {replaceMacApp} from './mac-update.mjs';

export function setupUpdates(handle, vpn) {
  const windows = process.platform === 'win32';
  const installed = app.getVersion();
  const origin = process.env.CLOUDVPN_API_ORIGIN ?? 'https://apicloudvpn.c6x.dev';
  const cache = join(app.getPath('userData'), 'pending-update');
  let update, path;
  let state = {installed, status: 'idle'};
  const publish = (status, error = '', progress = null) => {
    state = {installed, status, version: update?.version, error, progress};
    for (const win of BrowserWindow.getAllWindows()) {
      if (!win.webContents.isDestroyed()) win.webContents.send('cloudvpn:update-state', state);
    }
  };
  async function check() {
    if (!['idle', 'current', 'available', 'error'].includes(state.status)) return;
    publish('checking');
    try {
      update = await checkUpdate(origin, installed);
      publish(update ? 'available' : 'current');
    } catch (error) {
      publish('error', error.message === 'fetch failed' ? 'Vérifie ta connexion Internet.' : error.message);
    }
  }
  handle('cloudvpn:update-state', () => state);
  handle('cloudvpn:update-check', check);
  handle('cloudvpn:update-download', async () => {
    if (state.status !== 'available') return;
    publish('downloading');
    try {
      await mkdir(cache, {recursive: true, mode: 0o700});
      path = await downloadUpdate(update, cache, percent => {
        if (percent !== state.progress) publish('downloading', '', percent);
      });
      publish('ready');
    } catch {
      publish('available', 'Téléchargement ou vérification SHA-256 impossible. Réessaie.');
    }
  });
  handle('cloudvpn:update-install', async event => {
    if (state.status !== 'ready') return;
    if (!app.isPackaged) return publish('ready', 'Installation réservée à l’application compilée.');
    const active = () => vpn && vpn.status().status !== 'disconnected';
    const disconnect = 'Déconnecte le VPN avant de lancer l’installation.';
    if (active()) return publish('ready', disconnect);
    publish('installing');
    try {
      const {response} = await dialog.showMessageBox(BrowserWindow.fromWebContents(event.sender), {
        type: 'question', buttons: ['Plus tard', 'Installer'], defaultId: 0, cancelId: 0,
        message: 'Installer CloudVPN ' + update.version + ' ?',
        detail: windows ? 'CloudVPN va fermer et ouvrir l’installateur non signé. Windows demandera ton autorisation.'
          : 'Préversion sans tunnel VPN, non notarisée. CloudVPN va remplacer l’application et redémarrer.'
      });
      if (response !== 1) return publish('ready');
      try {
        await verifyUpdate(path, update.sha256);
      } catch {
        await rm(dirname(path), {recursive: true, force: true}).catch(() => {});
        path = null;
        return publish('available', 'Fichier absent ou modifié. Télécharge à nouveau la mise à jour.');
      }
      if (active()) return publish('ready', disconnect);
      if (windows) {
        await writeFile(path + ':Zone.Identifier', '[ZoneTransfer]\r\nZoneId=3\r\n');
        if (await shell.openPath(path)) throw new Error('Installer failed');
      } else {
        await replaceMacApp(process.resourcesPath, path, update.version);
        await rm(dirname(path), {recursive: true, force: true}).catch(() => {});
        app.relaunch();
      }
      app.quit();
    } catch {
      publish('ready', windows ? 'Impossible de lancer l’installateur. Vérifie les autorisations Windows.'
        : 'Installation impossible. Vérifie que CloudVPN.app est dans un dossier Applications accessible en écriture.');
    }
  });
  app.whenReady().then(async () => {
    // Drop previous installers and incomplete downloads after a restart.
    await rm(cache, {recursive: true, force: true}).catch(() => {});
    void check();
    setInterval(check, 6 * 3600000).unref();
  });
  return () => state.status === 'installing';
}
