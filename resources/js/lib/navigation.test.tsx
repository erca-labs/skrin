import { act, renderHook, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';

import {
    folderOf,
    takeChargeOfHistory,
    sectionOf,
    useCloseOnBack,
    useFadeInPages,
    usePendingVisit,
    usePreloadedTabs,
} from '@/lib/navigation';

type Listener = (event: { detail: Record<string, unknown> }) => void;

const { listeners, prefetch } = vi.hoisted(() => ({
    listeners: new Map<string, Set<Listener>>(),
    prefetch: vi.fn(),
}));

vi.mock('@inertiajs/react', () => ({
    router: {
        prefetch,
        on: (type: string, listener: Listener) => {
            const all = listeners.get(type) ?? new Set();
            listeners.set(type, all.add(listener));

            return () => all.delete(listener);
        },
    },
}));

vi.mock('@/pages/Home', () => ({}));
vi.mock('@/pages/Shares', () => ({}));
vi.mock('@/pages/Trash', () => ({}));
vi.mock('@/pages/Devices', () => ({}));

function fire(type: string, visit: Record<string, unknown> = {}) {
    act(() => listeners.get(type)?.forEach((listener) => listener({ detail: { visit } })));
}

function wait(ms: number) {
    act(() => {
        vi.advanceTimersByTime(ms);
    });
}

function visitTo(path: string, overrides: Record<string, unknown> = {}) {
    return {
        id: path,
        method: 'get',
        prefetch: false,
        only: [],
        url: new URL(path, window.location.href),
        ...overrides,
    };
}

takeChargeOfHistory();

// Stands in for Inertia, which can show the page before any listener added after its own runs.
let showPage: (() => void) | undefined;
window.addEventListener('popstate', () => showPage?.());

beforeEach(() => {
    // Forgets what the previous test left behind, also in another file, since they share one window. A new entry drops
    // those that it went back from, which would otherwise hide the next one from the length. The prototype's function
    // goes around takeChargeOfHistory.
    History.prototype.pushState.call(window.history, null, '', '/');
    window.dispatchEvent(new PopStateEvent('popstate'));
    fire('navigate');
    vi.useFakeTimers();
    prefetch.mockClear();
});
afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
});

test('knows the section of every page', () => {
    expect(sectionOf('/')).toBe('files');
    expect(sectionOf('/folders/3')).toBe('files');
    expect(sectionOf('/history')).toBe('trash');
    expect(sectionOf('/devices')).toBe('devices');
    expect(sectionOf('/elsewhere')).toBeUndefined();
});

test('marks the next page at once and asks for a placeholder only when it is slow', () => {
    const { result } = renderHook(() => usePendingVisit());

    fire('before', visitTo('/shares'));
    expect(result.current).toEqual({ path: '/shares', slow: false });

    wait(200);
    expect(result.current).toEqual({ path: '/shares', slow: true });

    fire('finish', visitTo('/shares'));
    expect(result.current).toBeNull();
});

test('follows the last tap when an earlier visit is interrupted', () => {
    const { result } = renderHook(() => usePendingVisit());

    fire('before', visitTo('/shares'));
    fire('before', visitTo('/trash'));
    fire('finish', visitTo('/shares'));

    expect(result.current?.path).toBe('/trash');
});

test('ignores background requests and form posts', () => {
    const { result } = renderHook(() => usePendingVisit());

    fire('before', visitTo('/shares', { prefetch: true }));
    fire('before', visitTo('/shares', { only: ['stats'] }));
    fire('before', visitTo('/folders', { method: 'post' }));
    fire('before', visitTo('/'));

    expect(result.current).toBeNull();
});

test('preloads the other tabs after each page opens', () => {
    renderHook(() => usePreloadedTabs(true));

    wait(300);
    expect(prefetch.mock.calls.map(([href]) => href)).toEqual(['/shares', '/trash', '/devices']);

    prefetch.mockClear();
    fire('navigate');
    wait(300);
    expect(prefetch).toHaveBeenCalledTimes(3);
});

test('preloads on time while the user taps around quickly', () => {
    renderHook(() => usePreloadedTabs(true));

    wait(200);
    fire('navigate');
    wait(100);

    expect(prefetch).toHaveBeenCalledTimes(3);
});

test('leaves preloading for later while offline', () => {
    const online = vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(false);
    renderHook(() => usePreloadedTabs(true));

    wait(300);
    expect(prefetch).not.toHaveBeenCalled();
    online.mockRestore();
});

test('going back closes the preview and keeps the page', async () => {
    vi.useRealTimers();
    const close = vi.fn();
    const pageLoads = vi.fn();
    window.addEventListener('popstate', pageLoads);
    const before = window.history.length;

    const { rerender } = renderHook(({ open }) => useCloseOnBack(open, close), { initialProps: { open: true } });
    expect(window.history.length).toBe(before + 1);
    window.history.back();
    await waitFor(() => expect(close).toHaveBeenCalledOnce());
    rerender({ open: false });

    // Closing it with the button takes its history entry away again, without a page load.
    rerender({ open: true });
    const back = vi.spyOn(window.history, 'back');
    rerender({ open: false });
    expect(back).toHaveBeenCalledOnce();
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(pageLoads).not.toHaveBeenCalled();
    window.removeEventListener('popstate', pageLoads);
});

test('fades new pages in, but shows a page at once when going back', () => {
    const animate = vi.fn();
    const scrollTo = vi.spyOn(window, 'scrollTo').mockImplementation(() => undefined);
    vi.stubGlobal('matchMedia', () => ({ matches: false }));
    const content = { current: { children: [{ animate }] } as unknown as HTMLElement };
    const { rerender } = renderHook(({ url }) => useFadeInPages(content, url), { initialProps: { url: '/' } });

    rerender({ url: '/folders/1' });
    fire('navigate');
    expect(animate).toHaveBeenCalledOnce();

    showPage = () => rerender({ url: '/' });
    window.dispatchEvent(new PopStateEvent('popstate'));
    showPage = undefined;
    expect(animate).toHaveBeenCalledOnce();
    expect(scrollTo).toHaveBeenCalledOnce();
    vi.unstubAllGlobals();
});

test('a slow page takes its place in the history before the placeholder shows', () => {
    const { result } = renderHook(() => usePendingVisit());
    const before = window.history.length;

    fire('before', visitTo('/folders/1'));
    wait(149);
    expect(window.history.length).toBe(before);
    wait(1);
    expect(result.current?.slow).toBe(true);
    expect(window.history.length).toBe(before + 1);

    // Inertia adds the entry once the page has loaded, and the next page gets one of its own.
    window.history.pushState({ page: 'folder' }, '', '/folders/1');
    expect(window.history.length).toBe(before + 1);
    expect(window.location.pathname).toBe('/folders/1');
    window.history.pushState({ page: 'home' }, '', '/');
    expect(window.history.length).toBe(before + 2);
});

test.each([
    { installed: true, steps: 1 },
    { installed: false, steps: 3 },
])('tabs share one step back to Folders in the installed app (installed: $installed)', async ({ installed, steps }) => {
    vi.useRealTimers();
    vi.stubGlobal('matchMedia', () => ({ matches: installed }));
    // Inertia adds the entry of a page and then tells that it opened.
    const open = (path: string) => {
        fire('before', visitTo(path));
        window.history.pushState({ page: path }, '', path);
        fire('navigate');
    };
    window.history.pushState({ page: 'first' }, '', '/');
    const before = window.history.length;

    open('/shares');
    open('/trash');
    open('/account');
    expect(window.location.pathname).toBe('/account');
    expect(window.history.length).toBe(before + steps);

    if (installed) {
        open('/');
        // The newer Folders page takes over the first one's step.
        await waitFor(() => expect(window.history.state).toEqual({ page: '/' }));
        await new Promise((resolve) => setTimeout(resolve, 50));
        window.history.pushState({ page: 'next' }, '', '/folders/1');
        expect(window.history.length).toBe(before + 1);
    }
    vi.unstubAllGlobals();
});

test('finds the folder that a page belongs to', () => {
    expect(folderOf('/folders/12')).toBe(12);
    expect(folderOf('/folders/12?path=School%2F2026')).toBe(12);
    expect(folderOf('/')).toBeUndefined();
    expect(folderOf('/shares')).toBeUndefined();
});
