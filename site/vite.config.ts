import { fileURLToPath } from 'node:url';

import react from '@vitejs/plugin-react';
import { defineConfig, type Plugin } from 'vite-plus';

const root = fileURLToPath(new URL('.', import.meta.url));
const entry = (relative: string) => fileURLToPath(new URL(relative, import.meta.url));

/** Serves site/docs.html for /docs and /docs/* during `npm run dev:site`. */
function docsDevFallback(): Plugin {
    return {
        name: 'docs-dev-fallback',
        configureServer(server) {
            server.middlewares.use((req, _res, next) => {
                const rawUrl = req.url ?? '';
                const pathname = rawUrl.split('?')[0] ?? '';
                if (pathname === '/docs' || pathname.startsWith('/docs/')) {
                    if (!pathname.includes('.')) {
                        req.url = '/docs.html';
                    }
                }
                next();
            });
        },
    };
}

export default defineConfig({
    base: process.env.SITE_BASE || '/',
    root,
    plugins: [react(), docsDevFallback()],
    build: {
        emptyOutDir: true,
        rollupOptions: {
            input: {
                index: entry('index.html'),
                docs: entry('docs.html'),
            },
        },
    },
});
