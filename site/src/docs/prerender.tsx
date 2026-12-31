import './docs.css';

import { renderToString } from 'react-dom/server';

import { DOC_GROUPS, DOC_PAGES, getDocPage } from './registry';
import { DocsShell } from './Shell';

export interface PrerenderedDoc {
    slug: string;
    title: string;
    description: string;
    html: string;
}

export function listDocSlugs(): string[] {
    return DOC_PAGES.map((page) => page.slug);
}

export function renderDoc(slug: string): PrerenderedDoc {
    const { page, prev, next } = getDocPage(slug);
    const html = renderToString(
        <DocsShell groups={DOC_GROUPS} pages={DOC_PAGES} page={page} prev={prev} next={next}>
            {page.content}
        </DocsShell>,
    );
    return {
        slug: page.slug,
        title: `${page.title} — Skrin Docs`,
        description: page.description,
        html,
    };
}
