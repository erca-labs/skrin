import type { PendingVisit as Visit } from '@inertiajs/core';
import { router } from '@inertiajs/react';
import { type RefObject, useEffect, useLayoutEffect, useRef, useState } from 'react';

/** Visits that finish sooner than this open without a placeholder, which would only flash. */
const PLACEHOLDER_DELAY = 150;
/** Lets the page that just opened load its own data first. */
const PRELOAD_DELAY = 300;
const PRELOADED_FOR = '30s';

export type Section = 'files' | 'shares' | 'trash' | 'devices' | 'admin' | 'account';

const tabPages: Record<string, () => Promise<unknown>> = {
    '/': () => import('@/pages/Home'),
    '/shares': () => import('@/pages/Shares'),
    '/trash': () => import('@/pages/Trash'),
    '/devices': () => import('@/pages/Devices'),
};

/** Every section with a page of its own next to Folders. */
const otherTabs = ['shares', 'trash', 'devices', 'admin', 'account'] as const;

export function sectionOf(path: string): Section | undefined {
    if (path === '/' || path.startsWith('/folders/') || path === '/conflicts') {
        return 'files';
    }
    if (path === '/history') {
        return 'trash';
    }
    if (path === '/admin/people') {
        return 'admin';
    }

    return otherTabs.find((key) => path === `/${key}`);
}

/** The folder that a path leads to, if it leads to one. */
export function folderOf(path: string): number | undefined {
    const id = /^\/folders\/(\d+)/.exec(path)?.[1];

    return id === undefined ? undefined : Number(id);
}

export interface PendingVisit {
    path: string;
    /** True once the visit has taken long enough to show a placeholder. */
    slow: boolean;
}

/** Whether a visit takes the user to another page, unlike a preload, a save, or a partial reload. */
export function opensAnotherPage(visit: Visit) {
    const { pathname, search } = visit.url;
    const samePage = pathname === window.location.pathname && search === window.location.search;

    return visit.method === 'get' && !visit.prefetch && visit.only.length === 0 && !samePage;
}

/** The page the user is on their way to, from the tap until it opens. */
export function usePendingVisit(): PendingVisit | null {
    const [pending, setPending] = useState<PendingVisit | null>(null);

    useEffect(() => {
        let visitId: unknown;
        let timer: number | undefined;

        const clear = () => {
            window.clearTimeout(timer);
            visitId = undefined;
            setPending(null);
        };
        const stopBefore = router.on('before', ({ detail: { visit } }) => {
            if (!opensAnotherPage(visit)) {
                return;
            }
            const { pathname } = visit.url;
            window.clearTimeout(timer);
            visitId = visit.id;
            setPending({ path: pathname, slow: false });
            timer = window.setTimeout(() => {
                if (!visit.replace) {
                    addHistoryEntryEarly();
                }
                setPending({ path: pathname, slow: true });
            }, PLACEHOLDER_DELAY);
        });
        const stopFinish = router.on('finish', ({ detail: { visit } }) => {
            if (visit.id === visitId) {
                clear();
            }
        });
        const stopNavigate = router.on('navigate', clear);

        return () => {
            stopBefore();
            stopFinish();
            stopNavigate();
            window.clearTimeout(timer);
        };
    }, []);

    return pending;
}

/** Keeps the main tabs ready, so that tapping one opens it at once. */
export function usePreloadedTabs(enabled: boolean) {
    useEffect(() => {
        if (!enabled) {
            return;
        }
        let timer: number | undefined;
        const preload = () => {
            // Restarting the wait would keep fast taps from ever preloading the page they left.
            timer ??= window.setTimeout(() => {
                timer = undefined;
                if (!navigator.onLine) {
                    return;
                }
                for (const [href, loadPage] of Object.entries(tabPages)) {
                    if (href !== window.location.pathname) {
                        router.prefetch(href, {}, { cacheFor: PRELOADED_FOR });
                        void loadPage().catch(() => undefined);
                    }
                }
            }, PRELOAD_DELAY);
        };

        preload();
        const stop = router.on('navigate', preload);

        return () => {
            stop();
            window.clearTimeout(timer);
        };
    }, [enabled]);
}

/**
 * Lets each new page fade in quickly, so that a tap doesn't swap the screen with a hard cut. Going back shows the
 * page at once where it was left, since the phone has already animated the swipe.
 */
export function useFadeInPages(content: RefObject<HTMLElement | null>, url: string) {
    const shownUrl = useRef(url);

    useLayoutEffect(() => {
        if (shownUrl.current === url) {
            return;
        }
        shownUrl.current = url;
        if (goingBack) {
            // Inertia scrolls too, but not until a frame has shown the top of the page.
            const position = window.history.state?.documentScrollPosition;
            window.scrollTo(position?.left ?? 0, position?.top ?? 0);
            return;
        }
        if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
            return;
        }
        for (const element of content.current?.children ?? []) {
            element.animate({ opacity: [0, 1] }, { duration: 140, easing: 'ease-out' });
        }
    }, [content, url]);
}

/** What the next step back does instead of opening the previous page. */
let onNextBack: (() => void) | undefined;
/** Whether the page that's opening is one the user went back to, or forward. */
let goingBack = false;
/** Whether the page that's opening already has its history entry. */
let entryAdded = false;
/** Whether the page that's opening takes the place of the current tab in the history. */
let switchingTabs = false;
/** Whether the step back from the current page leads to Folders. */
let aboveFolders = false;

function isOtherTab(path: string) {
    return path === '/admin/people' || otherTabs.some((key) => path === `/${key}`);
}

/**
 * Adds the opening page's history entry now. iOS takes the picture that it shows during a swipe back when an entry is
 * added, so this has to happen while the current page still looks like itself, without a placeholder over it.
 */
function addHistoryEntryEarly() {
    if (!entryAdded && !switchingTabs) {
        window.history.pushState(window.history.state, '');
        entryAdded = true;
    }
}

/**
 * Lets the installed app's tabs share one step in the history, so that going back from any of them leads to Folders
 * and not through every tab since. In a browser, the back button still visits each page.
 */
function shareOneStepBetweenTabs() {
    router.on('before', ({ detail: { visit } }) => {
        if (opensAnotherPage(visit)) {
            const { pathname } = visit.url;
            switchingTabs =
                window.matchMedia('(display-mode: standalone)').matches &&
                isOtherTab(window.location.pathname) &&
                (pathname === '/' || isOtherTab(pathname));
        }
    });
    router.on('navigate', () => {
        if (aboveFolders && window.location.pathname === '/') {
            // The tab became Folders, right above the Folders it was opened from. Keep the newer page, in one step.
            const { state } = window.history;
            aboveFolders = false;
            onNextBack = () => window.history.replaceState(state, '');
            window.history.back();
        }
    });
}

/**
 * Lets the functions here step in before Inertia. Call it before Inertia starts: browsers call listeners on the window
 * in the order they were added, and Inertia's may have shown the page before the next listener runs.
 */
export function takeChargeOfHistory() {
    const pushState = window.history.pushState.bind(window.history);
    window.history.pushState = (...entry) => {
        if (entryAdded || switchingTabs) {
            entryAdded = false;
            switchingTabs = false;
            window.history.replaceState(...entry);
        } else {
            aboveFolders = window.location.pathname === '/';
            pushState(...entry);
        }
    };

    window.addEventListener('popstate', (event) => {
        entryAdded = false;
        if (onNextBack) {
            event.stopImmediatePropagation();
            const handle = onNextBack;
            onNextBack = undefined;
            handle();
        } else {
            goingBack = true;
            aboveFolders = false;
        }
    });
    router.on('navigate', () => {
        goingBack = false;
    });
    shareOneStepBetweenTabs();
}

/** Lets going back close what's open over the page, instead of leaving the page. */
export function useCloseOnBack(open: boolean, close: () => void) {
    const closeRef = useRef(close);
    useLayoutEffect(() => {
        closeRef.current = close;
    });

    // Before the first paint, so that the picture iOS shows during the swipe is of the page underneath.
    useLayoutEffect(() => {
        if (!open) {
            return;
        }
        const { href } = window.location;
        const closeThis = () => closeRef.current();
        onNextBack = closeThis;
        window.history.pushState(window.history.state, '');

        return () => {
            if (onNextBack !== closeThis) {
                return;
            }
            onNextBack = undefined;
            // Closed some other way, so take its step back out of the history, unless the user has left the page.
            if (window.location.href === href) {
                onNextBack = () => undefined;
                window.history.back();
            }
        };
    }, [open]);
}

/** Drops preloaded pages after every change, since they may still show what was there before. */
export function forgetPreloadedPagesAfterChanges() {
    router.on('finish', ({ detail: { visit } }) => {
        if (visit.method !== 'get') {
            router.flushAll();
        }
    });
}
