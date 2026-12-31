import { readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { gzipSync } from 'node:zlib';

import inertia from '@inertiajs/vite';
import tailwindcss from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import laravel from 'laravel-vite-plugin';
import { defineConfig, lazyPlugins, type Plugin } from 'vite-plus';

/** Puts a gzipped copy next to each script and stylesheet, for handlers/assets to serve. */
function gzipAssets(): Plugin {
    return {
        name: 'gzip-assets',
        apply: 'build',
        writeBundle({ dir }) {
            const assets = join(dir ?? '', 'assets');
            for (const file of readdirSync(assets).filter((name) => /\.(js|css)$/.test(name))) {
                writeFileSync(join(assets, `${file}.gz`), gzipSync(readFileSync(join(assets, file)), { level: 9 }));
            }
        },
    };
}

export default defineConfig({
    lint: {
        ignorePatterns: ['public/**', 'site/dist/**', 'storage/**', 'docs/**', '.agents/**', '.claude/**'],
        options: { denyWarnings: true, typeAware: true, typeCheck: true },
    },
    fmt: {
        printWidth: 120,
        tabWidth: 4,
        singleQuote: true,
        ignorePatterns: [
            '**/*.md',
            'resources/views/**',
            'public/**',
            'site/dist/**',
            'docs/**',
            '.agents/**',
            '.claude/**',
        ],
    },
    plugins: lazyPlugins(() => [
        ...(process.env.VITEST
            ? []
            : [
                  laravel({
                      input: ['resources/css/app.css', 'resources/js/app.tsx'],
                      refresh: false,
                      detectTls: false,
                  }),
              ]),
        inertia(),
        react(),
        tailwindcss(),
        gzipAssets(),
    ]),
    test: {
        alias: { '@': fileURLToPath(new URL('./resources/js', import.meta.url)) },
        environment: 'jsdom',
        testTimeout: 15_000,
        include: ['resources/js/**/*.test.{ts,tsx}'],
        setupFiles: ['resources/js/test/setup.ts'],
    },
    server: {
        host: 'localhost',
        watch: { ignored: ['**/storage/**'] },
    },
});
