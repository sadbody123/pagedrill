import { defineConfig } from 'vitest/config';
import react from '@vitejs/plugin-react';

export default defineConfig({
  plugins: [react()],
  root: 'frontend',
  build: {
    outDir: 'dist',
    emptyOutDir: true,
  },
  server: {
    host: '127.0.0.1',
    port: 5500,
  },
  preview: {
    host: '127.0.0.1',
    port: 5500,
  },
  test: {
    exclude: ['e2e/**', 'e2e-http/**', 'e2e-live/**', '**/node_modules/**', '**/dist/**'],
  },
});
