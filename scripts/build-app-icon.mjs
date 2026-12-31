// Draws the icons of the installed web app from resources/images/brand/app-icon.svg.
//
//   CHROME=/path/to/chrome node scripts/build-app-icon.mjs
//
// Run it after changing the mark or the icon colours. The drawings fill the whole square, because phones cut the
// corners themselves.
import { execFileSync } from 'node:child_process';
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';

const root = resolve(import.meta.dirname, '..');
const chrome = process.env.CHROME ?? 'google-chrome';
const icon = readFileSync(join(root, 'resources/images/brand/app-icon.svg'), 'utf8');
const work = mkdtempSync(join(tmpdir(), 'skrin-icon-'));
const page = join(work, 'icon.html');
writeFileSync(page, `<style>body{margin:0}svg{display:block;width:100vw}</style>${icon}`);

for (const [name, size] of Object.entries({ 'apple-touch-icon': 180, 'icon-192': 192, 'icon-512': 512 })) {
    execFileSync(
        chrome,
        [
            '--headless',
            '--hide-scrollbars',
            `--user-data-dir=${join(work, 'profile')}`,
            `--window-size=${size},${size}`,
            `--screenshot=${join(root, 'public', `${name}.png`)}`,
            page,
        ],
        { stdio: 'ignore' },
    );
}
rmSync(work, { recursive: true });
