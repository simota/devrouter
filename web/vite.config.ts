import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';

export default defineConfig({
  plugins: [svelte()],
  // public/ holds only .keep. emptyOutDir deletes the committed
  // internal/devrouter/web/dist/.keep, which lets Go build without the
  // frontend (`//go:embed web/dist/*` needs a file); copying it back keeps the
  // build output and the working tree in step.
  publicDir: 'public',
  build: {
    outDir: '../internal/devrouter/web/dist',
    emptyOutDir: true,
    rollupOptions: {
      output: {
        entryFileNames: 'assets/[name].js',
        chunkFileNames: 'assets/[name].js',
        assetFileNames: 'assets/[name].[ext]',
      },
    },
  },
  server: {
    // `pnpm run dev` (make dev) expects `devrouter ui` on its default address.
    proxy: {
      '/api': {
        target: 'http://localhost:19847',
        changeOrigin: true,
        ws: true,
      },
    },
  },
});
