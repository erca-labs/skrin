// Draws the launch images that iOS shows while the installed app starts, one per
// iPhone screen and colour scheme, and the <link> tags that point to them.
//
//   CHROME=/path/to/chrome node scripts/build-splash.mjs
//
// Run it after changing the mark or the background colours, or to add a screen.
import { execFile } from 'node:child_process';
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { promisify } from 'node:util';

const root = resolve(import.meta.dirname, '..');
const chrome = process.env.CHROME ?? 'google-chrome';
const mark = readFileSync(join(root, 'resources/images/brand/favicon.svg'), 'utf8');

// Width and height in points, and the pixel ratio.
const screens = [
    [440, 956, 3], // 16 and 17 Pro Max
    [430, 932, 3], // 14 Pro Max, 15 and 16 Plus, 15 Pro Max
    [428, 926, 3], // 12 and 13 Pro Max, 14 Plus
    [420, 912, 3], // Air
    [414, 896, 3], // XS Max, 11 Pro Max
    [414, 896, 2], // XR, 11
    [402, 874, 3], // 16 Pro, 17, 17 Pro
    [393, 852, 3], // 14 Pro, 15, 15 Pro, 16
    [390, 844, 3], // 12, 13, 14, 16e
    [375, 812, 3], // X, XS, 11 Pro, 12 and 13 mini
    [375, 667, 2], // SE
];
// --card from resources/css/app.css, which fills the screen on a phone.
const schemes = { light: '#ffffff', dark: '#141619' };

const work = mkdtempSync(join(tmpdir(), 'skrin-splash-'));
mkdirSync(join(root, 'public/splash'), { recursive: true });

const links = [];
for (const [width, height, ratio] of screens) {
    await Promise.all(
        Object.entries(schemes).map(async ([scheme, background]) => {
            const name = `${width * ratio}x${height * ratio}-${scheme}`;
            const page = join(work, `${name}.html`);
            writeFileSync(
                page,
                `<style>body{margin:0;height:100vh;display:grid;place-items:center;background:${background}}svg{width:80px}</style>${mark}`,
            );
            await promisify(execFile)(chrome, [
                '--headless',
                '--hide-scrollbars',
                `--user-data-dir=${join(work, name)}`,
                `--window-size=${width},${height}`,
                `--force-device-scale-factor=${ratio}`,
                `--screenshot=${join(root, 'public/splash', `${name}.png`)}`,
                page,
            ]);
        }),
    );
    for (const scheme of Object.keys(schemes)) {
        const media = `screen and (device-width: ${width}px) and (device-height: ${height}px) and (-webkit-device-pixel-ratio: ${ratio}) and (orientation: portrait) and (prefers-color-scheme: ${scheme})`;
        links.push(
            `<link rel="apple-touch-startup-image" media="${media}" href="/splash/${width * ratio}x${height * ratio}-${scheme}.png">`,
        );
    }
}
rmSync(work, { recursive: true });
writeFileSync(join(root, 'resources/views/partials/splash.html'), `${links.join('\n')}\n`);
