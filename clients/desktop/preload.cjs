const {contextBridge, ipcRenderer} = require('electron');

ipcRenderer.once('cloudvpn:animate-window', () => {
  document.documentElement.classList.add('window-entering');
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
  integratedTitleBar: process.platform === 'darwin',
  login: (email, password) => invoke('login', email, password),
  restoreSession: () => invoke('restore'),
  getTheme: () => invoke('get-theme'),
  setTheme: theme => invoke('set-theme', theme),
  sessions: () => invoke('sessions'),
  openDashboard: () => invoke('open-dashboard'),
  logout: () => invoke('logout')
}));
