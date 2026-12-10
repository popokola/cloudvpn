import {defineConfig, loadEnv} from 'vite';
import tailwindcss from '@tailwindcss/vite';

const localAPI = 'http://127.0.0.1:8080';

export default defineConfig(({mode}) => {
  const {VITE_API_ORIGIN} = loadEnv(mode, process.cwd(), 'VITE_');
  return {
    plugins: [tailwindcss()],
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
