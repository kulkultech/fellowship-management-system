import { defineConfig, loadEnv } from 'vite';
import react from '@vitejs/plugin-react';
import path from 'node:path';

export default defineConfig(({ mode }) => {
  // Where the dev server sends /api and /uploads. Set API_PROXY_TARGET in apps/frontend/.env
  // when the backend runs on another port (for example when Jenkins already uses 8080).
  // No VITE_ prefix, so it stays out of the browser bundle.
  const env = loadEnv(mode, __dirname, '');
  const apiTarget = env.API_PROXY_TARGET || 'http://localhost:8080';

  return {
    plugins: [react()],
    define: {
      'process.env.IS_PREACT': JSON.stringify('false'),
    },
    resolve: {
      alias: {
        '@': path.resolve(__dirname, './src'),
      },
    },
    server: {
      port: 5173,
      proxy: {
        '/api': {
          target: apiTarget,
          changeOrigin: true,
          ws: true,
        },
        '/uploads': {
          target: apiTarget,
          changeOrigin: true,
        },
      },
    },
  };
});
