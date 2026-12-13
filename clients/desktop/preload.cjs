const {contextBridge, ipcRenderer} = require('electron');

ipcRenderer.once('cloudvpn:animate-window', () => {
  document.documentElement.classList.add('window-entering');
});

// Keep the final layout throughout both directions of the window zoom.
let zoomWidth = 0;
function scaleContent() {
  document.getElementById('root').style.transform = 'scale(' + window.innerWidth / zoomWidth + ')';
}

ipcRenderer.on('cloudvpn:zoom', (_event, width, height) => {
  const root = document.getElementById('root');
  zoomWidth = width;
  root.style.width = width + 'px';
  root.style.setProperty('--window-height', height + 'px');
  root.style.transformOrigin = 'top left';
  document.body.style.overflow = 'hidden';
  window.addEventListener('resize', scaleContent);
  scaleContent();
});

ipcRenderer.once('cloudvpn:zoom-end', () => {
  window.removeEventListener('resize', scaleContent);
  const root = document.getElementById('root');
  for (const property of ['width', '--window-height', 'transform-origin', 'transform']) {
    root.style.removeProperty(property);
  }
  document.body.style.removeProperty('overflow');
});

async function invoke(operation, ...args) {
  const result = await ipcRenderer.invoke('cloudvpn:' + operation, ...args);
  if (result.error) throw new Error(result.error);
  return result.data;
}

contextBridge.exposeInMainWorld('cloudvpn', Object.freeze({
  ...(process.platform === 'win32' && {
    tunnel: () => invoke('tunnel'),
    connect: name => invoke('connect', name),
    disconnect: () => invoke('disconnect')
  }),
  updateState: () => invoke('update-state'),
  checkUpdate: () => invoke('update-check'),
  downloadUpdate: () => invoke('update-download'),
  installUpdate: () => invoke('update-install'),
  onUpdate: callback => {
    const listener = (_, state) => callback(state);
    ipcRenderer.on('cloudvpn:update-state', listener);
    return () => ipcRenderer.removeListener('cloudvpn:update-state', listener);
  },
  integratedTitleBar: ['darwin', 'win32'].includes(process.platform),
  login: (email, password) => invoke('login', email, password),
  restoreSession: () => invoke('restore'),
  layoutReady: () => {
    const workspace = document.querySelector('.workspace');
    if (workspace && process.argv.includes('--cloudvpn-reopen') && !matchMedia('(prefers-reduced-motion: reduce)').matches) {
      workspace.animate([
        {transform: 'scale(.98)', opacity: .8},
        {transform: 'scale(1)', opacity: 1}
      ], {duration: 180, easing: 'cubic-bezier(.2, .7, .3, 1)'});
    }
    ipcRenderer.send('cloudvpn:layout-ready');
  },
  getTheme: () => invoke('get-theme'),
  setTheme: theme => invoke('set-theme', theme),
  usage: () => invoke('usage'),
  sessions: () => invoke('sessions'),
  openDashboard: () => invoke('open-dashboard'),
  logout: () => invoke('logout')
}));
