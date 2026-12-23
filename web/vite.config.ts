/// <reference types="vitest/config" />
import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

// Backend address for the dev proxy; override with DEVTAKEOFF_API (e.g. http://127.0.0.1:8080).
const apiTarget = process.env.DEVTAKEOFF_API ?? 'http://127.0.0.1:7777';

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    strictPort: true,
    proxy: {
      '/api': { target: apiTarget, changeOrigin: false },
      '/health': { target: apiTarget, changeOrigin: false },
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    sourcemap: false,
    // Sunset UI is most of the bundle and is needed on first paint; served locally, so one chunk is fine.
    chunkSizeWarningLimit: 1200,
  },
  test: {
    environment: 'jsdom',
    globals: true,
    setupFiles: ['./src/test/setup.ts'],
    css: false,
    // Full-app render tests are slow when the machine is busy; keep them from flaking.
    testTimeout: 20000,
  },
});
