import {existsSync} from 'node:fs';
import {spawn} from 'node:child_process';
import {join} from 'node:path';

// The signed host owns the system extension and lives in Applications.
export function makeTunnel({platform}) {
  const contents = '/Applications/CloudVPNTunnel.app/Contents';
  const executable = join(contents, 'MacOS', 'CloudVPNTunnel');
  const extension = join(contents, 'Library/SystemExtensions/dev.c6x.cloudvpn.tunnelhost.packet-tunnel.systemextension');

  function available() {
    return platform === 'darwin' && existsSync(executable) && existsSync(extension);
  }

  function run(action, input) {
    if (!available()) {
      return Promise.reject(new Error('Le module VPN signé pour ce système est indisponible.'));
    }
    return new Promise((resolve, reject) => {
      // Allow the native approval dialog (120 s) and the tunnel handshake (30 s).
      const timeout = ['activate', 'deactivate', 'connect'].includes(action) ? 165000 : 45000;
      const process = spawn(executable, [action], {stdio: ['pipe', 'pipe', 'ignore'], timeout});
      let output = '';
      process.stdout.setEncoding('utf8');
      process.stdout.on('data', chunk => {
        output += chunk;
        if (output.length > 4096) process.kill();
      });
      process.stdin.on('error', () => {});
      process.on('error', () => reject(new Error('Impossible de lancer le module VPN macOS.')));
      process.on('close', () => {
        try {
          const result = JSON.parse(output);
          if (typeof result.error === 'string') {
            reject(new Error(result.error));
          } else if (typeof result.status === 'string') {
            resolve({...result, available: true});
          } else {
            reject(new Error('Réponse inattendue du module VPN.'));
          }
        } catch {
          reject(new Error('Le module VPN n’a pas répondu. Vérifie sa signature dans Xcode.'));
        }
      });
      process.stdin.end(input === undefined ? undefined : JSON.stringify(input));
    });
  }

  return {
    activate: () => run('activate'),
    deactivate: () => run('deactivate'),
    status: () => available() ? run('status') : Promise.resolve({status: 'unavailable', available: false}),
    connect: (name, configuration, expires) => run('connect', {name, configuration, expires}),
    disconnect: () => available() ? run('disconnect') : Promise.resolve({status: 'unavailable', available: false})
  };
}
