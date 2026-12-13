import {setupUpdates} from './update-controller.mjs';
import {app, BrowserWindow, ipcMain, Menu, nativeTheme, screen, shell, systemPreferences} from 'electron';
import {join} from 'node:path';
import {setTimeout as delay} from 'node:timers/promises';
import {fileURLToPath, pathToFileURL} from 'node:url';
import {Usage} from './usage.mjs';
import {CloudVPNAPI} from './api.mjs';
import {loadTheme, rememberedSession, saveTheme} from './local-state.mjs';
// import {makeTunnel} from './tunnel.mjs';

const directory = fileURLToPath(new URL('.', import.meta.url));
const page = join(directory, 'dist', 'index.html');
const splashPage = join(directory, 'dist', 'splash.html');
const pageURL = pathToFileURL(page).href;
const windows = process.platform === 'win32';
const animated = windows || process.platform === 'darwin';
const network = windows ? new (await import('./windows-network.mjs')).WindowsNetwork() : null;
const api = new CloudVPNAPI(process.env.CLOUDVPN_API_ORIGIN,
  windows || (process.platform === 'darwin' && app.isPackaged) ? rememberedSession : undefined, network);
let usage;
const vpn = windows
  ? (await import('./windows-tunnel.mjs')).windowsTunnel(api, undefined, active => network.changeRoute(active),
    (sample, fresh, provider) => usage?.sample(sample, fresh, Date.now(), provider))
  : null;
const loginSize = {width: 500, height: 400, minWidth: 400, minHeight: 365};
const workspaceSize = {width: 1120, height: 750, minWidth: 962, minHeight: 723};

function handle(channel, action) {
  ipcMain.handle(channel, async (event, ...args) => {
    if (event.senderFrame?.url !== pageURL || event.senderFrame !== event.sender.mainFrame) {
      throw new Error('Origine non autorisée.');
    }
    try {
      return {data: await action(event, ...args)};
    } catch (error) {
      return {error: error.message};
    }
  });
}

let quitting = false;
app.on('before-quit', () => { quitting = true; });

const transitions = new WeakMap();

function animateWindow(window, opening) {
  const active = transitions.get(window);
  if (active) clearTimeout(active.timer);
  const bounds = active?.bounds ?? window.getBounds();
  const minimum = active?.minimum ?? window.getMinimumSize();
  const from = active?.amount ?? (opening ? 1 : 0);
  const transition = {bounds, minimum, opening, amount: from};
  transitions.set(window, transition);
  window.setMinimumSize(1, 1);
  window.webContents.send('cloudvpn:zoom', bounds.width, bounds.height);
  let start;

  function frame() {
    if (window.isDestroyed()) return;
    const progress = start === undefined ? 0
      : Math.min(1, (performance.now() - start) / (opening ? 240 : 190));
    if (progress === 1) {
      transitions.delete(window);
      if (!opening) return window.destroy();
      window.setBounds(bounds);
      window.setMinimumSize(...minimum);
      window.setOpacity(1);
      window.webContents.send('cloudvpn:zoom-end');
      return;
    }
    const eased = (1 - Math.cos(Math.PI * progress)) / 2;
    const amount = from + ((opening ? 0 : 1) - from) * eased;
    transition.amount = amount;
    const scale = 1 - 0.12 * amount;
    const width = Math.round(bounds.width * scale);
    const height = Math.round(bounds.height * scale);
    window.setBounds({
      x: bounds.x + Math.round((bounds.width - width) / 2),
      y: bounds.y + Math.round((bounds.height - height) / 2),
      width, height
    });
    window.setOpacity(1 - amount * amount);
    transition.timer = setTimeout(frame, 1000 / 60);
  }
  frame();
  // Showing a native window can block. Start the clock only once it's on screen.
  if (opening) window.show();
  start = performance.now();
}

function animateClose(window) {
  window.on('close', event => {
    if (quitting || (windows && window.isMaximized()) || !window.isVisible() || window.isMinimized() || window.isFullScreen()
      || systemPreferences.getAnimationSettings().prefersReducedMotion) return;
    event.preventDefault();
    if (transitions.get(window)?.opening !== false) animateWindow(window, false);
  });
}

function titleOverlay() {
  return {height: 34, color: '#00000000', symbolColor: nativeTheme.shouldUseDarkColors ? '#f2f2f4' : '#1d1d1f'};
}

function createWindow(workArea, reopening) {
  const size = reopening ? workspaceSize : loginSize;
  const window = new BrowserWindow({
    title: 'CloudVPN',
    width: Math.min(size.width, workArea.width),
    height: Math.min(size.height, workArea.height),
    center: true,
    minWidth: Math.min(size.minWidth, workArea.width),
    minHeight: Math.min(size.minHeight, workArea.height),
    titleBarStyle: process.platform === 'darwin' ? 'hiddenInset' : windows ? 'hidden' : 'default',
    ...(windows && {titleBarOverlay: titleOverlay()}),
    backgroundColor: nativeTheme.shouldUseDarkColors ? '#242426' : '#f5f5f7',
    show: false,
    webPreferences: {
      preload: join(directory, 'preload.cjs'),
      additionalArguments: reopening ? ['--cloudvpn-reopen'] : [],
      nodeIntegration: false,
      contextIsolation: true,
      sandbox: true
    }
  });
  if (windows) {
    const update = () => window.setTitleBarOverlay(titleOverlay());
    nativeTheme.on('updated', update);
    window.once('closed', () => nativeTheme.off('updated', update));
  }
  if (animated) animateClose(window);
  window.webContents.setWindowOpenHandler(() => ({action: 'deny'}));
  window.webContents.on('will-navigate', event => event.preventDefault());
  window.webContents.session.setPermissionRequestHandler((_contents, _permission, callback) => callback(false));
  return window;
}

function resizeWindow(event, size) {
  if (event.sender.isDestroyed()) return;
  const window = BrowserWindow.fromWebContents(event.sender);
  if (!window) return;

  // A manual login can still finish during the opening animation.
  const transition = transitions.get(window);
  if (transition && !transition.opening) return;
  const bounds = transition?.bounds ?? window.getBounds();
  const keepBounds = window.isFullScreen() || window.isMaximized();
  const {workArea} = screen.getDisplayMatching(bounds);
  const minimum = [Math.min(size.minWidth, workArea.width), Math.min(size.minHeight, workArea.height)];
  // The opening animation temporarily removes the minimum and restores it on its last frame.
  if (transition) transition.minimum = minimum;
  else window.setMinimumSize(...minimum);
  if (keepBounds) return;

  const width = Math.min(size.width, workArea.width);
  const height = Math.min(size.height, workArea.height);
  if (width === bounds.width && height === bounds.height) return;

  const x = Math.max(workArea.x, Math.min(
    bounds.x + Math.round((bounds.width - width) / 2), workArea.x + workArea.width - width));
  const y = Math.max(workArea.y, Math.min(
    bounds.y + Math.round((bounds.height - height) / 2), workArea.y + workArea.height - height));
  if (transition) {
    Object.assign(bounds, {x, y, width, height});
    window.webContents.send('cloudvpn:zoom', width, height);
    return;
  }
  window.setBounds({x, y, width, height}, process.platform === 'darwin' && window.isVisible());
}

function createSplash() {
  const splash = new BrowserWindow({
    width: 200,
    height: 200,
    center: true,
    show: false,
    frame: false,
    transparent: true,
    hasShadow: false,
    resizable: false,
    focusable: false,
    skipTaskbar: true,
    alwaysOnTop: true,
    paintWhenInitiallyHidden: false
  });
  splash.setIgnoreMouseEvents(true);
  splash.webContents.setWindowOpenHandler(() => ({action: 'deny'}));
  splash.webContents.on('will-navigate', event => event.preventDefault());
  return splash;
}

async function showSplash(splash) {
  try {
    await splash.loadFile(splashPage);
    if (splash.isDestroyed()) return;
    splash.showInactive();
    await delay(770);
  } catch (error) {
    if (!splash.isDestroyed()) console.error('Impossible de charger le splash CloudVPN.', error);
  }
}

function centerInWorkArea(window, workArea) {
  const [width, height] = window.getSize();
  window.setPosition(
    workArea.x + Math.round((workArea.width - width) / 2),
    workArea.y + Math.round((workArea.height - height) / 2)
  );
}

async function openWindow(withSplash = false) {
  const display = animated
    ? screen.getDisplayNearestPoint(screen.getCursorScreenPoint())
    : screen.getPrimaryDisplay();
  // Closing the last window on macOS leaves the session in the main process.
  const reopening = !withSplash && process.platform === 'darwin' && api.hasSession;
  const window = createWindow(display.workArea, reopening);
  const splash = withSplash ? createSplash() : null;
  if (animated) {
    centerInWorkArea(window, display.workArea);
    if (splash) centerInWorkArea(splash, display.workArea);
  }
  // ready-to-show can fire while React is still checking the saved session.
  // Wait for the chosen layout before taking the zoom's target bounds.
  const layoutReady = process.platform === 'darwin' && new Promise(resolve => {
    window.webContents.ipc.once('cloudvpn:layout-ready', resolve);
    window.once('closed', resolve);
  });
  const windowPainted = new Promise(resolve => {
    window.once('ready-to-show', resolve);
    window.once('closed', resolve);
  });
  try {
    await Promise.all([window.loadFile(page), windowPainted, layoutReady, splash && showSplash(splash)]);
  } catch (error) {
    if (!window.isDestroyed()) {
      console.error('Impossible de charger la fenêtre CloudVPN.', error);
      window.destroy();
    }
  } finally {
    if (splash && !splash.isDestroyed()) splash.destroy();
  }
  if (!window.isDestroyed()) {
    window.webContents.send('cloudvpn:animate-window');
    // On Dock reopen, only the compositor animates the workspace. Keep the
    // native frame fixed so resizing cannot race Chromium's layout.
    if (!reopening && animated && !systemPreferences.getAnimationSettings().prefersReducedMotion) {
      animateWindow(window, true);
    } else {
      window.show();
    }
  }
}

if (!app.requestSingleInstanceLock()) {
  app.quit();
} else {
  const installing = setupUpdates(handle, vpn);
  function track(account) {
    usage?.save();
    usage = account ? new Usage(app.getPath('userData'), process.env.CLOUDVPN_API_ORIGIN, account, api, windows) : null;
  }
  setInterval(() => {
    if (vpn && vpn.status().status !== 'connected') usage?.sample(null);
  }, 5000).unref();
  setInterval(() => usage?.sync(), 60000).unref();
  setInterval(() => usage?.save(), 15000).unref();
  app.on('before-quit', event => {
    if (!usage?.enabled) return;
    const final = usage;
    usage = null;
    final.save();
    event.preventDefault();
    Promise.race([final.sync(), delay(1800)]).finally(() => app.quit());
  });
  handle('cloudvpn:usage', async () => {
    const current = usage;
    const result = await current?.snapshot();
    if (!result || current !== usage) throw new Error('Session expirée.');
    return result;
  });
  handle('cloudvpn:login', async (event, email, password) => {
    const result = await api.login(email, password);
    track(result.account);
    resizeWindow(event, workspaceSize);
    return result;
  });
  handle('cloudvpn:restore', async event => {
    let account;
    try {
      account = await api.restore();
      track(account);
      return account;
    } finally {
      if (account) resizeWindow(event, workspaceSize);
      else if (process.platform === 'darwin') resizeWindow(event, loginSize);
    }
  });
  handle('cloudvpn:get-theme', () => nativeTheme.themeSource);
  handle('cloudvpn:set-theme', (_event, theme) => {
    saveTheme(theme);
    nativeTheme.themeSource = theme;
  });
  if (vpn) {
    handle('cloudvpn:tunnel', () => vpn.status());
    handle('cloudvpn:connect', (_, name) => {
      if (installing()) throw new Error('Installation en cours.');
      return vpn.connect(name);
    });
    handle('cloudvpn:disconnect', async () => {
      const state = await vpn.disconnect();
      usage?.sample(null);
      void usage?.sync();
      return state;
    });
    app.on('before-quit', () => vpn.dispose());
  }
  handle('cloudvpn:sessions', async event => {
    try {
      return vpn ? await vpn.pollProfiles() : {profiles: await api.sessions()};
    } catch (error) {
      if (error.status === 401) {
        vpn?.dispose();
        track(null);
        resizeWindow(event, loginSize);
        return {expired: true};
      }
      throw error;
    }
  });
  handle('cloudvpn:logout', async event => {
    if (vpn) await vpn.disconnect();
    await usage?.sync();
    track(null);
    await api.logout();
    resizeWindow(event, loginSize);
  });
  handle('cloudvpn:open-dashboard', async () => {
    const account = await api.me();
    if (account?.admin !== true) throw new Error('Accès réservé à l’administration.');
    await shell.openExternal('https://cloudvpn.c6x.dev/');
  });

  /* Intégration suspendue en attendant la signature de l’extension Network Extension.
  const tunnel = makeTunnel({platform: process.platform});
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

  handle('cloudvpn:tunnel', () => tunnel.status());
  handle('cloudvpn:connect', (_event, name) => changeTunnel(async () => {
    if (!(await tunnel.status()).available) throw new Error('Le module VPN macOS est indisponible.');
    const selected = (await api.sessions()).find(session => session.name === name && session.profile);
    const expires = Date.parse(selected?.expires) / 1000;
    if (!Number.isFinite(expires) || expires * 1000 <= Date.now()) {
      throw new Error('Ce profil VPN est indisponible ou expiré.');
    }
    return tunnel.connect(name, await api.profile(name), expires);
  }));
  handle('cloudvpn:disconnect', () => changeTunnel(() => tunnel.disconnect()));
  // Remplacer le gestionnaire de déconnexion du client par celui-ci à la reprise.
  handle('cloudvpn:logout', () => changeTunnel(async () => {
    const state = await tunnel.status();
    if (state.available && state.status !== 'disconnected') await tunnel.disconnect();
    await api.logout();
  }));
  */

  app.whenReady().then(() => {
    if (windows) Menu.setApplicationMenu(null);
    try {
      nativeTheme.themeSource = loadTheme();
    } catch (error) {
      console.error('Impossible de lire l’apparence de CloudVPN.', error);
    }
    return openWindow(true);
  });
  app.on('activate', () => {
    if (BrowserWindow.getAllWindows().length === 0) openWindow();
  });
  app.on('second-instance', () => BrowserWindow.getAllWindows().find(window => window.isFocusable() && window.isVisible())?.focus());
  app.on('window-all-closed', () => {
    if (process.platform !== 'darwin') app.quit();
  });
}
