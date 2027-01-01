// Skrin service worker: caches only versioned build assets and static app
// chrome, shows /opening.html while a page is slow to arrive, and falls back to
// /offline.html for failed navigations. User files, uploads, shares, and
// authenticated Inertia responses always go straight to the network.
const CACHE_NAME = 'skrin-v4';
const OFFLINE_URL = '/offline.html';
const OPENING_URL = '/opening.html';
const PRECACHE_URLS = [
    OFFLINE_URL,
    OPENING_URL,
    '/site.webmanifest',
    '/favicon.svg',
    '/icon-192.png',
    '/icon-512.png',
    '/apple-touch-icon.png',
];
const PRECACHE_SET = new Set(PRECACHE_URLS);

// The app's own pages. A download must never get /opening.html in its place.
const APP_PAGE = /^\/(folders\/\d+|shares|trash|history|conflicts|devices|account|admin|admin\/people)?$/;
// Most pages arrive well before this, and then open without /opening.html.
const OPENING_DELAY = 400;
// How long a page that arrived late is kept for /opening.html to pick up.
const LATE_PAGE_LIFETIME = 10_000;
// Pages that /opening.html is waiting for, by address.
const latePages = new Map();

self.addEventListener('install', (event) => {
    event.waitUntil(
        caches
            .open(CACHE_NAME)
            .then((cache) => cache.addAll(PRECACHE_URLS))
            .then(() => self.skipWaiting()),
    );
});

self.addEventListener('activate', (event) => {
    event.waitUntil(
        caches
            .keys()
            .then((keys) => Promise.all(keys.filter((key) => key !== CACHE_NAME).map((key) => caches.delete(key))))
            .then(() => self.clients.claim()),
    );
});

self.addEventListener('fetch', (event) => {
    const { request } = event;
    if (request.method !== 'GET') {
        return;
    }

    const url = new URL(request.url);
    if (url.origin !== self.location.origin) {
        return;
    }

    // Never intercept Inertia partial/page XHR payloads.
    if (request.headers.has('X-Inertia')) {
        return;
    }

    // /opening.html asks when its page has arrived. The answer is empty: the page comes with the reload after it.
    if (request.headers.has('X-Skrin-Opening')) {
        const late = latePages.get(addressOf(url));
        event.respondWith(Promise.resolve(late?.page).then(() => new Response(null, { status: 204 })));
        return;
    }

    // Network-first for HTML navigations with a calm offline fallback.
    if (request.mode === 'navigate') {
        event.respondWith(APP_PAGE.test(url.pathname) ? openAppPage(event, url) : fetchPage(request));
        return;
    }

    // Cache-first only for hashed Vite assets and precached static shell files.
    const isHashedAsset = url.pathname.startsWith('/build/assets/');
    if (!isHashedAsset && !PRECACHE_SET.has(url.pathname)) {
        return;
    }

    event.respondWith(
        caches.match(request).then((cached) => {
            if (cached) {
                return cached;
            }
            return fetch(request).then((response) => {
                if (response.ok && response.type === 'basic') {
                    const copy = response.clone();
                    event.waitUntil(caches.open(CACHE_NAME).then((cache) => cache.put(request, copy)));
                }
                return response;
            });
        }),
    );
});

function addressOf(url) {
    return url.pathname + url.search;
}

function fetchPage(request) {
    return fetch(request).catch(async () => (await caches.match(OFFLINE_URL)) || Response.error());
}

/**
 * Opens one of the app's pages, and shows /opening.html when it takes long. An installed app has nothing of its own to
 * show until the first response, so on a phone whose connection is still waking up the screen would stay black.
 */
async function openAppPage(event, url) {
    const address = addressOf(url);
    const arrived = latePages.get(address);
    latePages.delete(address);
    // One that hasn't arrived yet is left behind: the user tried again, and a new request may get through sooner.
    if (arrived?.at && Date.now() - arrived.at < LATE_PAGE_LIFETIME) {
        return arrived.page;
    }

    const late = { page: fetchPage(event.request), at: 0 };
    const opening = await Promise.race([
        late.page.then(() => undefined),
        new Promise((resolve) => setTimeout(resolve, OPENING_DELAY)).then(() => caches.match(OPENING_URL)),
    ]);
    if (!opening) {
        return late.page;
    }

    latePages.set(address, late);
    event.waitUntil(
        late.page.then(() => {
            late.at = Date.now();
        }),
    );

    return opening;
}
