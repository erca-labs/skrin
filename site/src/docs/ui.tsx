import { AlertTriangle, Check, Copy, Info, Lightbulb, Link2, OctagonAlert } from 'lucide-react';
import { type ReactNode, useId, useRef, useState } from 'react';

export function DocHeading({ id, level = 2, children }: { id: string; level?: 2 | 3; children: ReactNode }) {
    const Tag = level === 2 ? 'h2' : 'h3';
    return (
        <Tag id={id} className={level === 2 ? 'docs-h2' : 'docs-h3'}>
            <span>{children}</span>
            <a href={`#${id}`} className="docs-anchor" aria-label={`Link to section ${id}`}>
                <Link2 size={16} strokeWidth={1.75} aria-hidden="true" />
            </a>
        </Tag>
    );
}

export function DocCode({ label, language, children }: { label?: string; language?: string; children: string }) {
    const [copied, setCopied] = useState(false);
    const codeRef = useRef<HTMLElement>(null);
    const header = label ?? language;
    const text = children.replace(/^\n+|\n+$/g, '');

    async function copy() {
        try {
            await navigator.clipboard.writeText(text);
            setCopied(true);
            window.setTimeout(() => setCopied(false), 1800);
        } catch {
            if (codeRef.current) {
                const selection = window.getSelection();
                const range = document.createRange();
                range.selectNodeContents(codeRef.current);
                selection?.removeAllRanges();
                selection?.addRange(range);
            }
        }
    }

    return (
        <div className="docs-code">
            <div className="docs-code-top">
                <span className="docs-code-label">{header ?? 'Code'}</span>
                <button
                    type="button"
                    className="docs-copy"
                    aria-label={header ? `Copy ${header}` : 'Copy code'}
                    onClick={() => void copy()}
                >
                    {copied ? (
                        <Check size={14} strokeWidth={2} aria-hidden="true" />
                    ) : (
                        <Copy size={14} strokeWidth={1.75} aria-hidden="true" />
                    )}
                    <span aria-live="polite">{copied ? 'Copied' : 'Copy'}</span>
                </button>
            </div>
            <pre tabIndex={0} aria-label={header ?? 'Code snippet'}>
                <code ref={codeRef}>{text}</code>
            </pre>
        </div>
    );
}

export interface DocTabItem {
    id: string;
    label: string;
    content: ReactNode;
}

export function DocTabs({ label, items }: { label: string; items: DocTabItem[] }) {
    const baseId = useId();
    const [activeId, setActiveId] = useState(items[0]?.id ?? '');
    const tabRefs = useRef<Array<HTMLButtonElement | null>>([]);
    const current = items.find((item) => item.id === activeId) ?? items[0];

    function onKeyDown(index: number, event: React.KeyboardEvent<HTMLButtonElement>) {
        let next = index;
        if (event.key === 'ArrowRight') next = (index + 1) % items.length;
        else if (event.key === 'ArrowLeft') next = (index - 1 + items.length) % items.length;
        else if (event.key === 'Home') next = 0;
        else if (event.key === 'End') next = items.length - 1;
        else return;

        event.preventDefault();
        const target = items[next];
        if (target) {
            setActiveId(target.id);
            tabRefs.current[next]?.focus();
        }
    }

    return (
        <div className="docs-tabs">
            <div className="docs-tablist" role="tablist" aria-label={label}>
                {items.map((item, index) => {
                    const selected = item.id === current?.id;
                    return (
                        <button
                            key={item.id}
                            ref={(el) => {
                                tabRefs.current[index] = el;
                            }}
                            id={`${baseId}-tab-${item.id}`}
                            type="button"
                            role="tab"
                            aria-selected={selected}
                            aria-controls={`${baseId}-panel-${item.id}`}
                            tabIndex={selected ? 0 : -1}
                            className={selected ? 'docs-tab is-active' : 'docs-tab'}
                            onClick={() => setActiveId(item.id)}
                            onKeyDown={(event) => onKeyDown(index, event)}
                        >
                            {item.label}
                        </button>
                    );
                })}
            </div>
            {current && (
                <div
                    id={`${baseId}-panel-${current.id}`}
                    role="tabpanel"
                    aria-labelledby={`${baseId}-tab-${current.id}`}
                    className="docs-tabpanel"
                >
                    {current.content}
                </div>
            )}
        </div>
    );
}

type AsideVariant = 'note' | 'tip' | 'caution' | 'danger';

const ASIDE_META: Record<AsideVariant, { title: string; icon: typeof Info }> = {
    note: { title: 'Note', icon: Info },
    tip: { title: 'Tip', icon: Lightbulb },
    caution: { title: 'Caution', icon: AlertTriangle },
    danger: { title: 'Important', icon: OctagonAlert },
};

export function DocAside({
    variant = 'note',
    title,
    children,
}: {
    variant?: AsideVariant;
    title?: string;
    children: ReactNode;
}) {
    const meta = ASIDE_META[variant];
    const Icon = meta.icon;
    return (
        <aside className={`docs-aside is-${variant}`}>
            <div className="docs-aside-title">
                <Icon size={16} strokeWidth={1.9} aria-hidden="true" />
                <span>{title ?? meta.title}</span>
            </div>
            <div className="docs-aside-body">{children}</div>
        </aside>
    );
}

export function DocSteps({ children }: { children: ReactNode }) {
    return <ol className="docs-steps">{children}</ol>;
}

export function DocStep({ title, children }: { title: string; children: ReactNode }) {
    return (
        <li className="docs-step">
            <h3 className="docs-step-title">{title}</h3>
            <div className="docs-step-body">{children}</div>
        </li>
    );
}

export function DocCardGrid({ cols = 2, children }: { cols?: 2 | 3; children: ReactNode }) {
    return <div className={cols === 3 ? 'docs-cards cols-3' : 'docs-cards'}>{children}</div>;
}

export function DocCard({
    title,
    description,
    href,
    icon,
}: {
    title: string;
    description: ReactNode;
    href?: string;
    icon?: ReactNode;
}) {
    const inner = (
        <>
            {icon && <span className="docs-card-icon">{icon}</span>}
            <span className="docs-card-title">{title}</span>
            <span className="docs-card-desc">{description}</span>
        </>
    );

    if (href) {
        return (
            <a className="docs-card is-link" href={href}>
                {inner}
            </a>
        );
    }

    return <div className="docs-card">{inner}</div>;
}

export function DocTable({ headers, rows }: { headers: string[]; rows: Array<Array<ReactNode>> }) {
    return (
        <div className="docs-table-wrap">
            <table className="docs-table">
                <thead>
                    <tr>
                        {headers.map((header) => (
                            <th key={header} scope="col">
                                {header}
                            </th>
                        ))}
                    </tr>
                </thead>
                <tbody>
                    {rows.map((row, rowIndex) => (
                        <tr key={rowIndex}>
                            {row.map((cell, cellIndex) => (
                                <td key={cellIndex}>{cell}</td>
                            ))}
                        </tr>
                    ))}
                </tbody>
            </table>
        </div>
    );
}

export function DocBadge({ tone = 'neutral', children }: { tone?: 'neutral' | 'blue' | 'up'; children: ReactNode }) {
    return <span className={`docs-badge is-${tone}`}>{children}</span>;
}

export function DocShot({
    light,
    dark,
    alt,
    caption,
    size,
}: {
    light: string;
    dark: string;
    alt: string;
    caption?: string;
    size: [number, number];
}) {
    return (
        <figure className="docs-figure">
            <picture>
                <source media="(prefers-color-scheme: dark)" srcSet={dark} />
                <img src={light} width={size[0]} height={size[1]} alt={alt} loading="lazy" decoding="async" />
            </picture>
            {caption && <figcaption>{caption}</figcaption>}
        </figure>
    );
}
