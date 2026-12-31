import type { ReactNode } from 'react';

export interface DocHeadingItem {
    id: string;
    title: string;
    level: 2 | 3;
}

export interface DocPage {
    /** URL slug under /docs/, e.g. "introduction" or "setup/docker". */
    slug: string;
    /** Sidebar group label, e.g. "Get started". */
    section: string;
    /** Sidebar and breadcrumb label. */
    navTitle: string;
    /** Main page H1 title. */
    title: string;
    /** Lead description shown beneath H1 and in meta description / search. */
    description: string;
    /** Table of contents entries matching anchored headings inside the page. */
    headings: DocHeadingItem[];
    /** Extra search keywords for quick discovery in the search modal. */
    keywords: string[];
    /** Page body rendered inside the article column. */
    content: ReactNode;
}

export interface DocSectionGroup {
    label: string;
    pages: DocPage[];
}
