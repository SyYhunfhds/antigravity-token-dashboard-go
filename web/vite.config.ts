import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';

export default defineConfig({
  base: './',
  plugins: [react(), tailwindcss()],
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    sourcemap: false,
  },
  server: {
    port: 5173,
    proxy: {
      '/data.json': 'http://127.0.0.1:8787',
      '/meta.json': 'http://127.0.0.1:8787',
      '/turns.json': 'http://127.0.0.1:8787',
      '/__dashboard': 'http://127.0.0.1:8787',
    },
  },
});
