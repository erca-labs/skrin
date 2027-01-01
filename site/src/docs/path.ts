export const DEFAULT_DOC_SLUG = 'introduction';

const rawBase = import.meta.env.BASE_URL || '/';
const BASE = rawBase.endsWith('/') ? rawBase : `${rawBase}/`;

export function siteHref(path = ''): string {
    return `${BASE}${path.replace(/^\/+/, '')}`;
}

export function docHref(slug: string, hash?: string): string {
    const clean = slug.replace(/^\/+|\/+$/g, '');
    const base = `${BASE}docs/${clean}/`;
    return hash ? `${base}#${hash.replace(/^#/, '')}` : base;
}

export function slugFromPathname(pathname: string): string {
    const normalizedBase = BASE.replace(/^\/+|\/+$/g, '');
    let trimmed = pathname.replace(/^\/+|\/+$/g, '');
    if (normalizedBase !== '' && (trimmed === normalizedBase || trimmed.startsWith(`${normalizedBase}/`))) {
        trimmed = trimmed.slice(normalizedBase.length).replace(/^\/+/, '');
    }
    if (trimmed === '' || trimmed === 'docs') {
        return DEFAULT_DOC_SLUG;
    }
    if (trimmed.startsWith('docs/')) {
        const rest = trimmed.slice('docs/'.length).replace(/\/index\.html$/, '');
        return rest === '' ? DEFAULT_DOC_SLUG : rest;
    }
    return DEFAULT_DOC_SLUG;
}
