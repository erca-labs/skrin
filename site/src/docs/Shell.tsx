import { ArrowLeft, ArrowRight, ChevronDown, Menu, Monitor, Moon, Search, Sun, X } from 'lucide-react';
import { type ReactNode, useEffect, useMemo, useRef, useState } from 'react';

import { Mark } from '../Mark';
import { docHref, siteHref } from './path';
import type { DocPage, DocSectionGroup } from './types';

type ThemeMode = 'system' | 'light' | 'dark';

const THEME_STORAGE_KEY = 'skrin-docs-theme';

function applyTheme(mode: ThemeMode) {
    const root = document.documentElement;
    if (mode === 'system') {
        root.removeAttribute('data-theme');
    } else {
        root.setAttribute('data-theme', mode);
    }
}

interface SearchHit {
    page: DocPage;
    heading?: { id: string; title: string };
    score: number;
}

function searchDocs(pages: DocPage[], query: string): SearchHit[] {
    const q = query.trim().toLowerCase();
    if (!q) {
        return pages.slice(0, 8).map((page) => ({ page, score: 1 }));
    }

    const terms = q.split(/\s+/).filter(Boolean);
    const hits: SearchHit[] = [];

    for (const page of pages) {
        const titleText = page.title.toLowerCase();
        const sectionText = page.section.toLowerCase();
        const descText = page.description.toLowerCase();
        const keywordsText = page.keywords.join(' ').toLowerCase();
        const headingMatches = page.headings.filter((h) => terms.every((t) => h.title.toLowerCase().includes(t)));
        const haystack = `${titleText} ${sectionText} ${descText} ${keywordsText} ${page.headings
            .map((h) => h.title.toLowerCase())
            .join(' ')}`;

        let score = 0;
        if (terms.every((t) => titleText.includes(t))) score += 10;
        if (terms.every((t) => keywordsText.includes(t))) score += 6;
        if (terms.every((t) => descText.includes(t))) score += 4;
        if (terms.every((t) => haystack.includes(t))) score += 2;
        if (headingMatches.length > 0) score += 5;

        if (score > 0) {
            hits.push({ page, heading: headingMatches[0], score });
        }
    }

    return hits.sort((a, b) => b.score - a.score).slice(0, 12);
}

function SearchModal({ open, onClose, pages }: { open: boolean; onClose: () => void; pages: DocPage[] }) {
    const [query, setQuery] = useState('');
    const [activeIndex, setActiveIndex] = useState(0);
    const inputRef = useRef<HTMLInputElement>(null);

    const hits = useMemo(() => searchDocs(pages, query), [pages, query]);

    useEffect(() => {
        if (!open) return;
        setQuery('');
        setActiveIndex(0);
        const id = window.requestAnimationFrame(() => inputRef.current?.focus());
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.key === 'Escape') {
                event.preventDefault();
                onClose();
            }
        };
        document.addEventListener('keydown', onKeyDown);
        document.body.style.overflow = 'hidden';
        return () => {
            window.cancelAnimationFrame(id);
            document.removeEventListener('keydown', onKeyDown);
            document.body.style.overflow = '';
        };
    }, [open, onClose]);

    useEffect(() => {
        setActiveIndex(0);
    }, [query]);

    if (!open) return null;

    function navigate(hit: SearchHit) {
        onClose();
        window.location.href = docHref(hit.page.slug, hit.heading?.id);
    }

    function onInputKeyDown(event: React.KeyboardEvent<HTMLInputElement>) {
        if (event.key === 'ArrowDown') {
            event.preventDefault();
            setActiveIndex((prev) => (hits.length === 0 ? 0 : (prev + 1) % hits.length));
        } else if (event.key === 'ArrowUp') {
            event.preventDefault();
            setActiveIndex((prev) => (hits.length === 0 ? 0 : (prev - 1 + hits.length) % hits.length));
        } else if (event.key === 'Enter' && hits[activeIndex]) {
            event.preventDefault();
            navigate(hits[activeIndex]);
        }
    }

    return (
        <div className="docs-modal-backdrop" role="presentation" onClick={onClose}>
            <div
                className="docs-search-modal"
                role="dialog"
                aria-modal="true"
                aria-label="Search documentation"
                onClick={(event) => event.stopPropagation()}
            >
                <div className="docs-search-input-row">
                    <Search size={18} strokeWidth={1.75} className="docs-search-icon" aria-hidden="true" />
                    <input
                        ref={inputRef}
                        type="search"
                        value={query}
                        onChange={(event) => setQuery(event.target.value)}
                        onKeyDown={onInputKeyDown}
                        placeholder="Search guides, Docker, reverse proxy, backups…"
                        aria-label="Search documentation"
                    />
                    <button type="button" className="docs-icon-btn" aria-label="Close search" onClick={onClose}>
                        <X size={18} strokeWidth={1.75} aria-hidden="true" />
                    </button>
                </div>

                <div className="docs-search-results">
                    {hits.length === 0 ? (
                        <p className="docs-search-empty">No pages matched “{query}”.</p>
                    ) : (
                        <ul>
                            {hits.map((hit, index) => (
                                <li key={`${hit.page.slug}-${hit.heading?.id ?? 'page'}`}>
                                    <a
                                        href={docHref(hit.page.slug, hit.heading?.id)}
                                        className={
                                            index === activeIndex ? 'docs-search-hit is-active' : 'docs-search-hit'
                                        }
                                        onMouseEnter={() => setActiveIndex(index)}
                                        onClick={onClose}
                                    >
                                        <span className="docs-search-hit-meta">{hit.page.section}</span>
                                        <span className="docs-search-hit-title">
                                            {hit.page.title}
                                            {hit.heading ? ` — ${hit.heading.title}` : ''}
                                        </span>
                                        <span className="docs-search-hit-desc">{hit.page.description}</span>
                                    </a>
                                </li>
                            ))}
                        </ul>
                    )}
                </div>

                <div className="docs-search-footer">
                    <span>
                        <kbd>↑</kbd> <kbd>↓</kbd> to move
                    </span>
                    <span>
                        <kbd>Enter</kbd> to open
                    </span>
                    <span>
                        <kbd>Esc</kbd> to close
                    </span>
                </div>
            </div>
        </div>
    );
}

function SidebarNav({
    groups,
    currentSlug,
    onNavigate,
}: {
    groups: DocSectionGroup[];
    currentSlug: string;
    onNavigate?: () => void;
}) {
    const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});

    return (
        <nav aria-label="Documentation" className="docs-nav">
            {groups.map((group) => {
                const isCollapsed = collapsed[group.label] === true;
                return (
                    <div key={group.label} className="docs-nav-group">
                        <button
                            type="button"
                            className="docs-nav-group-btn"
                            aria-expanded={!isCollapsed}
                            onClick={() =>
                                setCollapsed((prev) => ({
                                    ...prev,
                                    [group.label]: !isCollapsed,
                                }))
                            }
                        >
                            <span>{group.label}</span>
                            <ChevronDown
                                size={14}
                                strokeWidth={2}
                                className={isCollapsed ? 'docs-nav-chevron is-collapsed' : 'docs-nav-chevron'}
                                aria-hidden="true"
                            />
                        </button>
                        {!isCollapsed && (
                            <ul className="docs-nav-list">
                                {group.pages.map((page) => {
                                    const active = page.slug === currentSlug;
                                    return (
                                        <li key={page.slug}>
                                            <a
                                                href={docHref(page.slug)}
                                                className={active ? 'docs-nav-link is-active' : 'docs-nav-link'}
                                                aria-current={active ? 'page' : undefined}
                                                onClick={onNavigate}
                                            >
                                                {page.navTitle}
                                            </a>
                                        </li>
                                    );
                                })}
                            </ul>
                        )}
                    </div>
                );
            })}
        </nav>
    );
}

function TableOfContents({ page }: { page: DocPage }) {
    const [activeId, setActiveId] = useState<string>(page.headings[0]?.id ?? '');

    useEffect(() => {
        if (page.headings.length === 0) return;

        const elements = page.headings
            .map((h) => document.getElementById(h.id))
            .filter((el): el is HTMLElement => el !== null);

        if (elements.length === 0) return;

        const observer = new IntersectionObserver(
            (entries) => {
                const visible = entries
                    .filter((entry) => entry.isIntersecting)
                    .sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top);
                if (visible[0]?.target.id) {
                    setActiveId(visible[0].target.id);
                }
            },
            { rootMargin: '-84px 0px -65% 0px', threshold: 0 },
        );

        for (const el of elements) {
            observer.observe(el);
        }

        return () => observer.disconnect();
    }, [page]);

    if (page.headings.length === 0) {
        return null;
    }

    return (
        <aside className="docs-toc" aria-label="On this page">
            <div className="docs-toc-inner">
                <p className="docs-toc-title">On this page</p>
                <ul>
                    {page.headings.map((heading) => (
                        <li key={heading.id} className={heading.level === 3 ? 'is-nested' : undefined}>
                            <a
                                href={`#${heading.id}`}
                                className={activeId === heading.id ? 'docs-toc-link is-active' : 'docs-toc-link'}
                            >
                                {heading.title}
                            </a>
                        </li>
                    ))}
                </ul>
            </div>
        </aside>
    );
}

export function DocsShell({
    groups,
    pages,
    page,
    prev,
    next,
    children,
}: {
    groups: DocSectionGroup[];
    pages: DocPage[];
    page: DocPage;
    prev?: DocPage;
    next?: DocPage;
    children: ReactNode;
}) {
    const [searchOpen, setSearchOpen] = useState(false);
    const [drawerOpen, setDrawerOpen] = useState(false);
    const [theme, setTheme] = useState<ThemeMode>('system');

    useEffect(() => {
        try {
            const stored = window.localStorage.getItem(THEME_STORAGE_KEY);
            if (stored === 'light' || stored === 'dark' || stored === 'system') {
                setTheme(stored);
                applyTheme(stored);
            }
        } catch {
            // Storage unavailable; stay on system preference.
        }
    }, []);

    useEffect(() => {
        const onKeyDown = (event: KeyboardEvent) => {
            if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
                event.preventDefault();
                setSearchOpen((prevOpen) => !prevOpen);
            } else if (
                event.key === '/' &&
                !searchOpen &&
                !(event.target instanceof HTMLInputElement) &&
                !(event.target instanceof HTMLTextAreaElement)
            ) {
                event.preventDefault();
                setSearchOpen(true);
            }
        };
        document.addEventListener('keydown', onKeyDown);
        return () => document.removeEventListener('keydown', onKeyDown);
    }, [searchOpen]);

    useEffect(() => {
        if (!drawerOpen) return;
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.key === 'Escape') setDrawerOpen(false);
        };
        document.addEventListener('keydown', onKeyDown);
        document.body.style.overflow = 'hidden';
        return () => {
            document.removeEventListener('keydown', onKeyDown);
            document.body.style.overflow = '';
        };
    }, [drawerOpen]);

    function cycleTheme() {
        const nextTheme: ThemeMode = theme === 'system' ? 'light' : theme === 'light' ? 'dark' : 'system';
        setTheme(nextTheme);
        applyTheme(nextTheme);
        try {
            window.localStorage.setItem(THEME_STORAGE_KEY, nextTheme);
        } catch {
            // Ignore storage errors.
        }
    }

    const themeLabel = theme === 'system' ? 'Theme: system' : theme === 'light' ? 'Theme: light' : 'Theme: dark';
    const ThemeIcon = theme === 'system' ? Monitor : theme === 'light' ? Sun : Moon;

    return (
        <div className="docs-app">
            <a href="#docs-main" className="docs-skip">
                Skip to content
            </a>

            <header className="docs-header">
                <div className="docs-header-left">
                    <button
                        type="button"
                        className="docs-icon-btn docs-menu-btn"
                        aria-label="Open documentation menu"
                        aria-expanded={drawerOpen}
                        onClick={() => setDrawerOpen(true)}
                    >
                        <Menu size={20} strokeWidth={1.75} aria-hidden="true" />
                    </button>

                    <a href={siteHref()} className="docs-brand" translate="no">
                        <Mark />
                        <span>skrin</span>
                    </a>
                    <span className="docs-brand-sep" aria-hidden="true" />
                    <a href={docHref('introduction')} className="docs-brand-docs">
                        Docs
                    </a>
                </div>

                <div className="docs-header-right">
                    <button
                        type="button"
                        className="docs-search-trigger"
                        onClick={() => setSearchOpen(true)}
                        aria-label="Search documentation"
                    >
                        <Search size={15} strokeWidth={1.85} aria-hidden="true" />
                        <span className="docs-search-placeholder">Search</span>
                        <kbd>⌘K</kbd>
                    </button>

                    <a href={siteHref()} className="docs-header-link">
                        Overview
                    </a>

                    <button
                        type="button"
                        className="docs-icon-btn"
                        onClick={cycleTheme}
                        aria-label={`${themeLabel}. Click to switch.`}
                        title={themeLabel}
                    >
                        <ThemeIcon size={17} strokeWidth={1.75} aria-hidden="true" />
                    </button>
                </div>
            </header>

            {drawerOpen && (
                <div className="docs-drawer-backdrop" role="presentation" onClick={() => setDrawerOpen(false)}>
                    <div
                        className="docs-drawer"
                        role="dialog"
                        aria-modal="true"
                        aria-label="Documentation navigation"
                        onClick={(event) => event.stopPropagation()}
                    >
                        <div className="docs-drawer-top">
                            <span className="docs-brand" translate="no">
                                <Mark />
                                <span>skrin</span>
                            </span>
                            <button
                                type="button"
                                className="docs-icon-btn"
                                aria-label="Close navigation"
                                onClick={() => setDrawerOpen(false)}
                            >
                                <X size={19} strokeWidth={1.75} aria-hidden="true" />
                            </button>
                        </div>
                        <div className="docs-drawer-scroll">
                            <SidebarNav
                                groups={groups}
                                currentSlug={page.slug}
                                onNavigate={() => setDrawerOpen(false)}
                            />
                        </div>
                    </div>
                </div>
            )}

            <div className="docs-frame">
                <aside className="docs-sidebar" aria-label="Sidebar">
                    <div className="docs-sidebar-inner">
                        <SidebarNav groups={groups} currentSlug={page.slug} />
                    </div>
                </aside>

                <main id="docs-main" className="docs-main">
                    <article className="docs-article">
                        <header className="docs-page-header">
                            <p className="docs-eyebrow">{page.section}</p>
                            <h1>{page.title}</h1>
                            <p className="docs-lead">{page.description}</p>
                        </header>

                        {page.headings.length > 0 && (
                            <details className="docs-mobile-toc">
                                <summary>On this page</summary>
                                <ul>
                                    {page.headings.map((heading) => (
                                        <li key={heading.id} className={heading.level === 3 ? 'is-nested' : undefined}>
                                            <a href={`#${heading.id}`}>{heading.title}</a>
                                        </li>
                                    ))}
                                </ul>
                            </details>
                        )}

                        <div className="docs-prose">{children}</div>

                        {(prev || next) && (
                            <nav className="docs-pagination" aria-label="Page navigation">
                                {prev ? (
                                    <a href={docHref(prev.slug)} className="docs-page-link is-prev">
                                        <span className="docs-page-link-label">
                                            <ArrowLeft size={14} strokeWidth={1.9} aria-hidden="true" />
                                            Previous
                                        </span>
                                        <span className="docs-page-link-title">{prev.navTitle}</span>
                                    </a>
                                ) : (
                                    <span />
                                )}
                                {next ? (
                                    <a href={docHref(next.slug)} className="docs-page-link is-next">
                                        <span className="docs-page-link-label">
                                            Next
                                            <ArrowRight size={14} strokeWidth={1.9} aria-hidden="true" />
                                        </span>
                                        <span className="docs-page-link-title">{next.navTitle}</span>
                                    </a>
                                ) : (
                                    <span />
                                )}
                            </nav>
                        )}

                        <footer className="docs-footer">
                            <p>Free and open source, AGPL-3.0.</p>
                            <a href={siteHref()}>Back to overview</a>
                        </footer>
                    </article>
                </main>

                <TableOfContents page={page} />
            </div>

            <SearchModal open={searchOpen} onClose={() => setSearchOpen(false)} pages={pages} />
        </div>
    );
}
