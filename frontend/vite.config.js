import {execFileSync} from 'node:child_process';
import {readFileSync} from 'node:fs';
import {defineConfig, loadEnv} from 'vite';
import tailwindcss from '@tailwindcss/vite';

const localAPI = 'http://127.0.0.1:8080';
const version = JSON.parse(readFileSync(new URL('./package.json', import.meta.url), 'utf8')).version;

function buildSHA(value) {
  if (!value) {
    try {
      value = execFileSync('git', ['rev-parse', 'HEAD'], {
        cwd: new URL('.', import.meta.url),
        encoding: 'utf8',
        stdio: ['ignore', 'pipe', 'ignore']
      }).trim();
    } catch {
      return '';
    }
  }
  if (!/^[0-9a-f]{7,40}$/i.test(value)) throw new Error('VITE_BUILD_SHA doit contenir un SHA Git hexadécimal.');
  return value.slice(0, 7);
}

export default defineConfig(({mode}) => {
  const {VITE_API_ORIGIN, VITE_BUILD_SHA} = loadEnv(mode, process.cwd(), 'VITE_');
  return {
    plugins: [tailwindcss()],
    define: {
      __APP_VERSION__: JSON.stringify(version),
      __BUILD_SHA__: JSON.stringify(buildSHA(VITE_BUILD_SHA))
    },
    esbuild: {jsx: 'automatic'},
    server: VITE_API_ORIGIN ? undefined : {
      proxy: {
        '^/api/': {
          target: localAPI,
          changeOrigin: true,
          configure(proxy) {
            proxy.on('proxyReq', (outgoing, request) => {
              const {host, origin} = request.headers;
              if (/^(localhost|127\.0\.0\.1|\[::1\]):\d+$/.test(host || '') &&
                  origin === 'http://' + host) {
                outgoing.setHeader('Origin', localAPI);
              }
            });
          }
        }
      }
    }
  };
});
