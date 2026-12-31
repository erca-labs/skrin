// Builds the landing page and documentation into site/dist, with each page's HTML prerendered.
import { mkdir, readFile, rm, writeFile } from 'node:fs/promises';
import { dirname } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

import { build } from 'vite';

const path = (relative) => fileURLToPath(new URL(relative, import.meta.url));
const configFile = path('vite.config.ts');
const serverDir = path('dist-server');
const empty = '<div id="root"></div>';

function escapeAttr(value) {
    return value.replaceAll('&', '&amp;').replaceAll('"', '&quot;').replaceAll('<', '&lt;').replaceAll('>', '&gt;');
}

function escapeText(value) {
    return value.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;');
}

await build({ configFile });
await build({
    configFile,
    build: {
        ssr: true,
        outDir: serverDir,
        copyPublicDir: false,
        rollupOptions: {
            input: {
                prerender: path('src/prerender.tsx'),
                docs: path('src/docs/prerender.tsx'),
            },
        },
    },
});

const { render } = await import(pathToFileURL(`${serverDir}/prerender.js`).href);
const landingTemplate = await readFile(path('dist/index.html'), 'utf8');
if (!landingTemplate.includes(empty)) {
    throw new Error(`site/index.html has no ${empty} to render the page into.`);
}
await writeFile(
    path('dist/index.html'),
    landingTemplate.replace(empty, () => `<div id="root">${render()}</div>`),
);

const { listDocSlugs, renderDoc } = await import(pathToFileURL(`${serverDir}/docs.js`).href);
const docsTemplate = await readFile(path('dist/docs.html'), 'utf8');
if (!docsTemplate.includes(empty)) {
    throw new Error(`site/docs.html has no ${empty} to render docs into.`);
}

for (const slug of listDocSlugs()) {
    const doc = renderDoc(slug);
    const outPath = path(`dist/docs/${slug}/index.html`);
    await mkdir(dirname(outPath), { recursive: true });
    const html = docsTemplate
        .replace(/<title>[^<]*<\/title>/, () => `<title>${escapeText(doc.title)}</title>`)
        .replace(
            /<meta\s+name="description"\s+content="[^"]*"\s*\/>/,
            () => `<meta name="description" content="${escapeAttr(doc.description)}" />`,
        )
        .replace(empty, () => `<div id="root">${doc.html}</div>`);
    await writeFile(outPath, html);
}

// Keep a fallback /docs/index.html pointing to Introduction for static hosts without Caddy redirects.
const introDoc = renderDoc('introduction');
await writeFile(
    path('dist/docs/index.html'),
    docsTemplate
        .replace(/<title>[^<]*<\/title>/, () => `<title>${escapeText(introDoc.title)}</title>`)
        .replace(
            /<meta\s+name="description"\s+content="[^"]*"\s*\/>/,
            () => `<meta name="description" content="${escapeAttr(introDoc.description)}" />`,
        )
        .replace(empty, () => `<div id="root">${introDoc.html}</div>`),
);

await rm(path('dist/docs.html'), { force: true });
await rm(serverDir, { recursive: true });
