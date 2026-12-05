import path from 'path';
import react from '@vitejs/plugin-react';
import { defineConfig } from 'vitest/config';

export default defineConfig({
  plugins: [react()],
  resolve: {
    alias: {
      '@': path.resolve(import.meta.dirname, 'src'),
    },
  },
  test: {
    environment: 'jsdom',
    // Base UI sheets and menus make jsdom flows slow on loaded machines.
    testTimeout: 20_000,
    setupFiles: ['./src/test/setup.ts'],
    // Playwright specs run under `pnpm e2e`.
    exclude: ['e2e/**', 'node_modules/**', '.next/**'],
  },
});
