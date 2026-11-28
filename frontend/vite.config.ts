import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import wails from '@wailsio/runtime/plugins/vite';
import type { Plugin } from 'vite';

/**
 * Production CSP: everything self-hosted (fonts are bundled locally, no
 * remote origins at all). Dev adds 'unsafe-inline' to script-src because
 * @vitejs/plugin-react injects an inline fast-refresh preamble into
 * index.html; the production build keeps the strict policy verbatim.
 */
const CSP_PROD =
  "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; img-src 'self' data:";
const CSP_DEV = CSP_PROD.replace("script-src 'self'", "script-src 'self' 'unsafe-inline'");

function cspPlugin(): Plugin {
  return {
    name: 'screego-launcher:csp',
    transformIndexHtml: {
      order: 'post',
      handler(html, ctx) {
        return html.replaceAll('%CSP%', ctx.server ? CSP_DEV : CSP_PROD);
      },
    },
  };
}

export default defineConfig({
  server: {
    host: '127.0.0.1',
    port: Number(process.env.WAILS_VITE_PORT) || 9245,
    strictPort: true,
  },
  plugins: [react(), cspPlugin(), wails('./bindings')],
  build: { outDir: 'dist' },
});
