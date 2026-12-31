// Draws the README header image (../docs/skrin.webp) and the GitHub social preview
// (../docs/share.png) from the app's own brand assets and screenshots.
// Run again whenever the mark, headline, or screenshots change:
// PLAYWRIGHT=/path/to/node_modules/playwright/index.mjs node site/share.mjs
import { readFile, writeFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';

const { chromium } = await import(process.env.PLAYWRIGHT ?? 'playwright');
const path = (relative) => fileURLToPath(new URL(relative, import.meta.url));

const fontB64 = (
    await readFile(path('../node_modules/@fontsource-variable/geist/files/geist-latin-wght-normal.woff2'))
).toString('base64');
const wallpaperB64 = (await readFile(path('src/pictures/wallpaper-light.webp'))).toString('base64');
const deskB64 = (await readFile(path('src/pictures/desk-light.webp'))).toString('base64');
const phoneB64 = (await readFile(path('src/pictures/phone-light.webp'))).toString('base64');
const markSvg = await readFile(path('../resources/images/brand/mark.svg'), 'utf8');

function html({ radius, width, height }) {
    return `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8" />
<style>
@font-face {
    font-family: 'Geist';
    src: url('data:font/woff2;base64,${fontB64}') format('woff2');
    font-weight: 100 900;
    font-style: normal;
}
* { box-sizing: border-box; margin: 0; padding: 0; }
html, body {
    width: ${width}px;
    height: ${height}px;
    overflow: hidden;
    background: transparent;
    font-family: 'Geist', sans-serif;
    -webkit-font-smoothing: antialiased;
}
.card {
    position: relative;
    width: ${width}px;
    height: ${height}px;
    border-radius: ${radius}px;
    overflow: hidden;
    background: #14365f;
}
.bg {
    position: absolute;
    inset: -20px;
    width: calc(100% + 40px);
    height: calc(100% + 40px);
    object-fit: cover;
    object-position: 60% 70%;
    filter: saturate(0.95) brightness(0.94);
}
.scrim {
    position: absolute;
    inset: 0;
    background:
        linear-gradient(100deg, rgba(11, 29, 54, 0.86) 0%, rgba(15, 41, 74, 0.68) 38%, rgba(17, 45, 82, 0.14) 68%, rgba(17, 45, 82, 0.04) 100%),
        linear-gradient(180deg, rgba(12, 31, 56, 0.16) 0%, rgba(12, 31, 56, 0.04) 45%, rgba(10, 25, 48, 0.34) 100%);
}
.copy {
    position: absolute;
    left: 64px;
    top: 0;
    bottom: 0;
    width: 470px;
    display: flex;
    flex-direction: column;
    justify-content: center;
    color: #ffffff;
    z-index: 2;
}
.wordmark {
    display: flex;
    align-items: center;
    gap: 11px;
    margin-bottom: 24px;
    font-size: 32px;
    font-weight: 600;
    letter-spacing: -0.035em;
    color: #ffffff;
}
.wordmark svg {
    width: 36px;
    height: 36px;
    fill: #ffffff;
    flex: none;
}
h1 {
    font-size: 64px;
    font-weight: 600;
    line-height: 1.04;
    letter-spacing: -0.042em;
    color: #ffffff;
}
.nowrap {
    white-space: nowrap;
}
.sub {
    margin-top: 24px;
    font-size: 21px;
    font-weight: 400;
    line-height: 1.35;
    letter-spacing: -0.01em;
    color: rgba(255, 255, 255, 0.88);
    white-space: nowrap;
}
.shots {
    position: absolute;
    inset: 0;
    z-index: 1;
}
.desk {
    position: absolute;
    left: 560px;
    top: 66px;
    width: 820px;
    border-radius: 18px;
    overflow: hidden;
    background: #ffffff;
    box-shadow: 0 28px 80px rgba(6, 20, 40, 0.42), 0 0 0 1px rgba(255, 255, 255, 0.22);
}
.desk img {
    display: block;
    width: 100%;
    height: auto;
}
.phone {
    position: absolute;
    left: 518px;
    top: 232px;
    width: 190px;
    border-radius: 28px;
    padding: 6px;
    background: rgba(17, 24, 39, 0.92);
    box-shadow: 0 24px 60px rgba(6, 20, 40, 0.48), 0 0 0 1px rgba(255, 255, 255, 0.16);
}
.phone img {
    display: block;
    width: 100%;
    height: auto;
    border-radius: 22px;
}
</style>
</head>
<body>
    <div class="card">
        <img class="bg" src="data:image/webp;base64,${wallpaperB64}" alt="" />
        <div class="scrim"></div>
        <div class="copy">
            <div class="wordmark">${markSvg}<span>skrin</span></div>
            <h1>Private,<br /><span class="nowrap">self-hosted</span><br />file sync.</h1>
            <p class="sub">Free and open source · Mac, browser, phone</p>
        </div>
        <div class="shots">
            <div class="desk">
                <img src="data:image/webp;base64,${deskB64}" alt="" />
            </div>
            <div class="phone">
                <img src="data:image/webp;base64,${phoneB64}" alt="" />
            </div>
        </div>
    </div>
</body>
</html>`;
}

const targets = [
    { file: '../docs/skrin.webp', width: 1280, height: 600, scale: 1.5, radius: 28, type: 'image/webp', quality: 0.9 },
    { file: '../docs/share.png', width: 1200, height: 630, scale: 1, radius: 0, type: 'image/png', quality: 1 },
];

const browser = await chromium.launch();
try {
    for (const target of targets) {
        const page = await browser.newPage({
            viewport: { width: target.width, height: target.height },
            deviceScaleFactor: target.scale,
        });
        await page.setContent(html(target), { waitUntil: 'load' });
        await page.evaluate(async () => {
            await document.fonts.ready;
            await Promise.all([...document.querySelectorAll('img')].map((img) => img.decode()));
        });
        const png = await page.screenshot({ omitBackground: target.radius > 0 });
        if (target.type === 'image/png') {
            await writeFile(path(target.file), png);
        } else {
            const data = await page.evaluate(
                async ([b64, type, quality]) => {
                    const img = new Image();
                    img.src = `data:image/png;base64,${b64}`;
                    await img.decode();
                    const canvas = Object.assign(document.createElement('canvas'), {
                        width: img.width,
                        height: img.height,
                    });
                    canvas.getContext('2d').drawImage(img, 0, 0);
                    return canvas.toDataURL(type, quality).split(',')[1];
                },
                [png.toString('base64'), target.type, target.quality],
            );
            await writeFile(path(target.file), Buffer.from(data, 'base64'));
        }
        await page.close();
        console.log(`Wrote ${target.file}`);
    }
} finally {
    await browser.close();
}
