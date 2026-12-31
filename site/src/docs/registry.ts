import { clientPages } from './pages/clients';
import { configurationPages } from './pages/configuration';
import { gettingStartedPages } from './pages/gettingStarted';
import { operationPages } from './pages/operations';
import { setupPages } from './pages/setup';
import type { DocPage, DocSectionGroup } from './types';

export const DOC_GROUPS: DocSectionGroup[] = [
    { label: 'Get started', pages: gettingStartedPages },
    { label: 'Setup', pages: setupPages },
    { label: 'Clients', pages: clientPages },
    { label: 'Configuration', pages: configurationPages },
    { label: 'Operations', pages: operationPages },
];

export const DOC_PAGES: DocPage[] = DOC_GROUPS.flatMap((group) => group.pages);

export function getDocPage(slug: string): { page: DocPage; prev?: DocPage; next?: DocPage } {
    const index = DOC_PAGES.findIndex((page) => page.slug === slug);
    const safeIndex = index === -1 ? 0 : index;
    return {
        page: DOC_PAGES[safeIndex]!,
        prev: safeIndex > 0 ? DOC_PAGES[safeIndex - 1] : undefined,
        next: safeIndex < DOC_PAGES.length - 1 ? DOC_PAGES[safeIndex + 1] : undefined,
    };
}
