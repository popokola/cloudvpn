import {checkedProfile, decodeProfileQR} from './windows-profile.mjs';
import {spawn} from 'node:child_process';
import {createInterface} from 'node:readline';
import {join} from 'node:path';

export function windowsTunnel(api, launch = () => spawn(
  join(process.resourcesPath, 'vpn', 'CloudVPNService.exe'), ['client'],
  {windowsHide: true, stdio: ['pipe', 'pipe', 'ignore']}
), changeRoute = () => {}, onTraffic = () => {}) {
  let routeVersion = 0;
  let provider;
  let relay, pending, timer, generation = 0;
  let state = {status: 'disconnected'};
  const unavailable = 'Service VPN inaccessible. Vérifie l’installation de CloudVPN et l’état du réseau Windows.';

  function finish(next, error) {
    clearTimeout(timer);
    if (pending || state.status === 'connected') {
      routeVersion++;
      changeRoute(next.status === 'connected');
    }
    state = next;
    if (error) pending?.reject(new Error(error));
    else pending?.resolve(state);
    pending = null;
  }

  function close(error) {
    const child = relay;
    relay = null;
    child?.stdin.end();
    finish({status: error ? 'unknown' : 'disconnected', error}, error);
  }

  function startRelay() {
    const child = launch();
    relay = child;
    const failed = () => { if (relay === child) close(unavailable); };
    child.on('error', failed);
    child.on('close', failed);
    child.stdin.on('error', failed);
    createInterface({input: child.stdout}).on('line', line => {
      if (relay !== child) return;
      let message;
      try { message = JSON.parse(line); } catch { return failed(); }
      const {status, error} = message;
      if (status === 'traffic') {
        if (state.status === 'connected') onTraffic(message.traffic, false, provider);
        return;
      }
      if (status === 'error') return finish(pending?.previous ?? state, error);
      if (status === 'disconnected') {
        relay = null;
        child.stdin.end();
        finish({status, error}, error);
      } else if (status === 'connected' && pending?.name) {
        provider = pending.provider;
        finish({status, name: pending.name, destination: pending.destination});
        onTraffic(message.traffic, true, provider);
      } else if (status === 'connecting' && pending?.name) {
        state = {...state, waiting: true};
      } else failed();
    });
  }

  function command(profile, configuration, expires) {
    const previous = state;
    routeVersion++;
    if (!relay) startRelay();
    state = {status: profile ? 'connecting' : 'disconnecting', destination: profile?.destination};
    return new Promise((resolve, reject) => {
      pending = {resolve, reject, previous, name: profile?.name, provider: profile?.provider, destination: profile?.destination};
      timer = setTimeout(() => close(unavailable), 60000);
      relay.stdin.write(JSON.stringify({action: profile ? 'connect' : 'disconnect', configuration, expires}) + '\n');
    });
  }

  let preparing = null;
  return {
    status: () => preparing ?? state,
    async pollProfiles() {
      if (preparing || pending) return {changing: true};
      const version = routeVersion;
      try {
        const profiles = await api.sessions();
        return version === routeVersion ? {profiles} : {changing: true};
      } catch (error) {
        if (error.status !== 401 && (version !== routeVersion || pending)) return {changing: true};
        throw error;
      }
    },
    async connect(name) {
      if (preparing || pending) throw new Error('Une connexion est déjà en cours.');
      preparing = {status: 'checking'};
      const attempt = generation;
      try {
        const profile = (await api.sessions()).find(p => p.name === name && p.profile && !p.busy);
        const expires = Date.parse(profile?.expires);
        if (!(expires > Date.now())) throw new Error('Ce VPN est indisponible ou expiré.');
        if (generation !== attempt) throw new Error('Connexion annulée.');
        preparing = {status: 'downloading', destination: profile.destination};
        const downloaded = await api.profile(name, decodeProfileQR);
        const configuration = checkedProfile(downloaded, profile.ip);
        if (generation !== attempt || expires <= Date.now()) throw new Error('Connexion annulée.');
        return command(profile, configuration, expires);
      } finally {
        preparing = null;
      }
    },
    async disconnect() {
      generation++;
      if (pending) {
        pending.reject(new Error('Connexion annulée.'));
        pending = null;
        clearTimeout(timer);
        // Closing the relay also stops a tunnel still waiting for a handshake.
        close();
        return state;
      }
      if (!relay && state.status === 'disconnected') return state;
      return command();
    },
    dispose() { generation++; close(); }
  };
}
