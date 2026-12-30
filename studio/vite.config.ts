import { defineConfig } from 'vite';

export default defineConfig({
  build: { outDir: '../web/dist', emptyOutDir: true, modulePreload: { polyfill: false } },
});
