import '../css/app.css';
import { createInertiaApp, router } from '@inertiajs/react';
import type { ComponentType } from 'react';

import { forgetPreloadedPagesAfterChanges, takeChargeOfHistory } from '@/lib/navigation';
import { attachClientIdToInertia } from '@/lib/realtime';
import { folderUploadQueue, keepUploadsPersonal } from '@/lib/uploadQueue';

const pages = import.meta.glob<{ default: ComponentType }>(['./pages/**/*.tsx', '!./pages/**/*.test.tsx']);
const loadedPages = new Map<string, ComponentType>();

takeChargeOfHistory();

void createInertiaApp({
    serverHead: true,
    // A page that has been open before comes back without a wait, or the page the user swiped away would show once more.
    resolve: (name) =>
        loadedPages.get(name) ??
        pages[`./pages/${name}.tsx`]().then((page) => {
            loadedPages.set(name, page.default);

            return page.default;
        }),
    progress: {
        color: '#185fd2',
    },
});

forgetPreloadedPagesAfterChanges();
attachClientIdToInertia();

const openedPage = keepUploadsPersonal(folderUploadQueue);
router.on('navigate', ({ detail: { page } }) => {
    openedPage(page.component, (page.props.user as { id?: number } | undefined)?.id);
});

if ('serviceWorker' in navigator && window.isSecureContext) {
    window.addEventListener('load', () => {
        navigator.serviceWorker.register('/sw.js', { scope: '/' }).catch(() => {
            // Keep running normally when service worker registration is blocked.
        });
    });
}
