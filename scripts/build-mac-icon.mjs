// Draws the Mac app's icon from resources/images/brand/app-icon.svg: macos/AppIcon.icns.
//
//   CHROME=/path/to/chrome node scripts/build-mac-icon.mjs
//
// Run it after changing that picture.
import { execFileSync } from 'node:child_process';
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';

const root = resolve(import.meta.dirname, '..');
const chrome = process.env.CHROME ?? 'google-chrome';
const icon = readFileSync(join(root, 'resources/images/brand/app-icon.svg'), 'utf8');
const work = mkdtempSync(join(tmpdir(), 'skrin-icon-'));

// Apple's icon grid: a rounded tile that leaves a margin around it, for its shadow.
const page = join(work, 'icon.html');
writeFileSync(
    page,
    `<style>body{margin:0;height:100vh;display:grid;place-items:center}svg{width:80.5vw;height:80.5vw;border-radius:18vw;box-shadow:0 0 0 .2vw #0c121e1a,0 1vw 1.6vw #0c121e4d}</style>${icon}`,
);

function draw(size) {
    const file = join(work, `${size}.png`);
    execFileSync(
        chrome,
        [
            '--headless',
            '--hide-scrollbars',
            '--default-background-color=00000000',
            `--user-data-dir=${join(work, 'profile')}`,
            `--window-size=${size},${size}`,
            `--screenshot=${file}`,
            page,
        ],
        { stdio: 'ignore' },
    );
    const png = readFileSync(file);
    if (png.readUInt32BE(16) !== size || png.readUInt32BE(20) !== size) {
        throw new Error(`Chrome drew the wrong size for ${size}`);
    }
    return png;
}

// An .icns file is a list of PNGs, each with a type that says its size.
const types = { ic11: 32, ic12: 64, ic07: 128, ic13: 256, ic08: 256, ic14: 512, ic09: 512, ic10: 1024 };
const pngs = new Map([...new Set(Object.values(types))].map((size) => [size, draw(size)]));
const entries = Object.entries(types).map(([type, size]) => entry(type, pngs.get(size)));

function entry(type, data) {
    const header = Buffer.alloc(8);
    header.write(type, 'latin1');
    header.writeUInt32BE(data.length + 8, 4);
    return Buffer.concat([header, data]);
}

writeFileSync(join(root, 'macos/AppIcon.icns'), entry('icns', Buffer.concat(entries)));
rmSync(work, { recursive: true });
