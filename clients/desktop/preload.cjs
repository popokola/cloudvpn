const {contextBridge, ipcRenderer} = require('electron');

async function invoke(operation, ...args) {
  const result = await ipcRenderer.invoke('cloudvpn:' + operation, ...args);
  if (result.error) throw new Error(result.error);
  return result.data;
}

contextBridge.exposeInMainWorld('cloudvpn', Object.freeze({
  login: (email, password) => invoke('login', email, password),
  sessions: () => invoke('sessions'),
  tunnel: () => invoke('tunnel'),
  connect: name => invoke('connect', name),
  disconnect: () => invoke('disconnect'),
  logout: () => invoke('logout')
}));
