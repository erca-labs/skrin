import './docs.css';

import { createRoot, hydrateRoot } from 'react-dom/client';

import { slugFromPathname } from './path';
import { DOC_GROUPS, DOC_PAGES, getDocPage } from './registry';
import { DocsShell } from './Shell';

export function DocsApp({ slug }: { slug: string }) {
    const { page, prev, next } = getDocPage(slug);
    return (
        <DocsShell groups={DOC_GROUPS} pages={DOC_PAGES} page={page} prev={prev} next={next}>
            {page.content}
        </DocsShell>
    );
}

const root = document.getElementById('root');
if (root) {
    const slug = slugFromPathname(window.location.pathname);
    const app = <DocsApp slug={slug} />;
    if (root.hasChildNodes()) {
        hydrateRoot(root, app);
    } else {
        createRoot(root).render(app);
    }
}
