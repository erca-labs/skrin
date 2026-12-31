export const DEFAULT_DOC_SLUG = 'introduction';

export function docHref(slug: string, hash?: string): string {
    const clean = slug.replace(/^\/+|\/+$/g, '');
    const base = `/docs/${clean}/`;
    return hash ? `${base}#${hash.replace(/^#/, '')}` : base;
}

export function slugFromPathname(pathname: string): string {
    const trimmed = pathname.replace(/^\/+|\/+$/g, '');
    if (trimmed === '' || trimmed === 'docs') {
        return DEFAULT_DOC_SLUG;
    }
    if (trimmed.startsWith('docs/')) {
        const rest = trimmed.slice('docs/'.length).replace(/\/index\.html$/, '');
        return rest === '' ? DEFAULT_DOC_SLUG : rest;
    }
    return DEFAULT_DOC_SLUG;
}
