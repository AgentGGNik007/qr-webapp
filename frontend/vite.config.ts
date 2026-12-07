import react from '@vitejs/plugin-react';
import { defineConfig } from 'vite';

export default defineConfig({
  plugins: [react()],
  // Die Rechtstexte liegen als Quelle unter ../docs
  server: { fs: { allow: ['..'] } },
  build: { assetsInlineLimit: 0 },
});
