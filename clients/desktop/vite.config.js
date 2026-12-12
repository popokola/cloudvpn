import {defineConfig} from 'vite';
import {resolve} from 'node:path';

export default defineConfig({
  base: './',
  esbuild: {jsx: 'automatic'},
  build: {
    rollupOptions: {
      input: {
        app: resolve(import.meta.dirname, 'index.html'),
        splash: resolve(import.meta.dirname, 'splash.html')
      }
    }
  }
});
