import { readFileSync } from 'node:fs';
import { join } from 'node:path';

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const source = readFileSync(join(process.cwd(), 'public/sw.js'), 'utf8');
const origin = 'https://skrin.test';

/** Starts public/sw.js with a network that answers when the test says so. */
function startServiceWorker() {
    const listeners = new Map<string, (event: unknown) => void>();
    const requests: { resolve: (body: string) => void; reject: () => void }[] = [];
    const network = vi.fn(
        () =>
            new Promise((resolve, reject) => {
                requests.push({ resolve, reject: () => reject(new TypeError('Load failed')) });
            }),
    );
    const closed = new Set<string>();
    const scope = {
        clients: { get: async (id: string) => (closed.has(id) ? undefined : { id }) },
        location: { origin },
        addEventListener: (type: string, listener: (event: unknown) => void) => listeners.set(type, listener),
    };
    const caches = { match: async (url: string) => url };
    // eslint-disable-next-line no-new-func, typescript/no-implied-eval -- A service worker is a script, not a module.
    new Function('self', 'caches', 'fetch', source)(scope, caches, network);

    const send = (path: string, { mode = 'navigate', headers = {}, clientId = '' } = {}) => {
        let response: Promise<unknown> | undefined;
        listeners.get('fetch')?.({
            clientId,
            request: { url: origin + path, method: 'GET', mode, headers: new Headers(headers) },
            respondWith: (answer: Promise<unknown>) => {
                response = answer;
            },
            waitUntil: () => undefined,
        });

        return response;
    };

    return {
        requests,
        open: (path: string) => send(path),
        /** What the opening page in a window does. */
        waitForPage: async (path: string, clientId = 'window') =>
            send(path, { mode: 'cors', headers: { 'X-Skrin-Opening': '1' }, clientId }),
        close: (clientId: string) => closed.add(clientId),
    };
}

/** What a promise has come to so far. */
async function soFar(promise: Promise<unknown> | undefined) {
    await vi.advanceTimersByTimeAsync(0);

    return Promise.race([promise, Promise.resolve('waiting')]);
}

describe('service worker', () => {
    beforeEach(() => {
        vi.useFakeTimers();
    });
    afterEach(() => {
        vi.useRealTimers();
    });

    it('opens a page that arrives soon without the opening page', async () => {
        const worker = startServiceWorker();
        const response = worker.open('/');
        await vi.advanceTimersByTimeAsync(300);
        worker.requests[0].resolve('home');

        expect(await response).toBe('home');
    });

    it('shows the opening page for a slow one, and hands it over without a second request', async () => {
        const worker = startServiceWorker();
        const response = worker.open('/');
        await vi.advanceTimersByTimeAsync(400);
        expect(await response).toBe('/opening.html');

        const arrival = worker.waitForPage('/');
        expect(await soFar(arrival)).toBe('waiting');
        worker.requests[0].resolve('home');
        expect(await arrival).toMatchObject({ status: 204 });

        expect(await worker.open('/')).toBe('home');
        expect(worker.requests).toHaveLength(1);
    });

    it('gives each of two windows that open the same slow page its own', async () => {
        const worker = startServiceWorker();
        void worker.open('/');
        await vi.advanceTimersByTimeAsync(100);
        void worker.open('/');
        await vi.advanceTimersByTimeAsync(400);
        const first = worker.waitForPage('/');
        const second = worker.waitForPage('/');

        worker.requests[0].resolve('home');
        worker.requests[1].resolve('home too');
        await Promise.all([first, second]);

        const opened = [await worker.open('/'), await worker.open('/')];
        expect(opened).toContain('home');
        expect(opened).toContain('home too');
        expect(worker.requests).toHaveLength(2);
    });

    it('leaves the page of one window alone when another gets its own first', async () => {
        const worker = startServiceWorker();
        void worker.open('/');
        void worker.open('/');
        await vi.advanceTimersByTimeAsync(400);
        const arrivals = [worker.waitForPage('/'), worker.waitForPage('/')];

        worker.requests[0].resolve('home');
        await Promise.race(arrivals);
        expect(await worker.open('/')).toBe('home');

        worker.requests[1].resolve('home too');
        await Promise.all(arrivals);
        expect(await worker.open('/')).toBe('home too');
        expect(worker.requests).toHaveLength(2);
    });

    it('sends a new request when the user tries again', async () => {
        const worker = startServiceWorker();
        void worker.open('/');
        await vi.advanceTimersByTimeAsync(8000);

        const response = worker.open('/');
        worker.requests[1].resolve('home');

        expect(await response).toBe('home');
    });

    it('throws a late page away when the window that waited for it is gone', async () => {
        const worker = startServiceWorker();
        void worker.open('/');
        await vi.advanceTimersByTimeAsync(400);
        const arrival = worker.waitForPage('/', 'first');

        // The user tried again and got the page, or closed the window and someone else signed in.
        worker.close('first');
        worker.requests[0].resolve('old');
        await arrival;

        const response = worker.open('/');
        worker.requests[1].resolve('new');
        expect(await response).toBe('new');
    });

    it('throws a late page away when no window waited for it', async () => {
        const worker = startServiceWorker();
        void worker.open('/');
        await vi.advanceTimersByTimeAsync(400);
        worker.requests[0].resolve('old');
        await vi.advanceTimersByTimeAsync(0);

        const response = worker.open('/');
        worker.requests[1].resolve('new');
        expect(await response).toBe('new');
    });

    it('does not show a late page that was left for long', async () => {
        const worker = startServiceWorker();
        void worker.open('/');
        await vi.advanceTimersByTimeAsync(400);
        const arrival = worker.waitForPage('/');
        worker.requests[0].resolve('old');
        await arrival;
        await vi.advanceTimersByTimeAsync(11_000);

        const response = worker.open('/');
        worker.requests[1].resolve('new');

        expect(await response).toBe('new');
    });

    it('says that the server is out of reach when the late page fails', async () => {
        const worker = startServiceWorker();
        void worker.open('/folders/3');
        await vi.advanceTimersByTimeAsync(400);
        worker.requests[0].reject();
        await worker.waitForPage('/folders/3');

        expect(await worker.open('/folders/3')).toBe('/offline.html');
    });

    it.each(['/folders/3/download', '/s/abc/download', '/auth/oidc/redirect'])('only waits for %s', async (path) => {
        const worker = startServiceWorker();
        const response = worker.open(path);
        await vi.advanceTimersByTimeAsync(5000);

        expect(await soFar(response)).toBe('waiting');
    });
});
