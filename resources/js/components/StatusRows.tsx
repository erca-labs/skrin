import { CircleAlertIcon, CircleCheckIcon } from 'lucide-react';
import type { ReactNode } from 'react';

import { RowLabel } from '@/components/RowLabel';
import { StatusDot } from '@/components/StatusDot';
import { formatBytes } from '@/lib/format';
import { cn } from '@/lib/utils';

/** One fact about the server: what it's about with more about it below, and how it is at the right edge. */
export function StatusRow({
    label,
    icon,
    children,
    detail,
}: {
    label: string;
    /** A DeviceIcon. What isn't a thing of its own has none. */
    icon?: ReactNode;
    children: ReactNode;
    detail?: ReactNode;
}) {
    return (
        <div className="flex items-center justify-between gap-4 py-2.5 max-md:border-b max-md:border-border max-md:last:border-b-0 md:py-1.5">
            <dt className="min-w-0">
                <RowLabel icon={icon} name={label}>
                    {detail}
                </RowLabel>
            </dt>
            <dd className="max-w-3/5 shrink-0 text-right text-sm break-words text-muted-foreground tabular-nums">
                {children}
            </dd>
        </div>
    );
}

/** How full a disk is, in words and as a bar. */
export function DiskRow({
    label,
    free,
    total,
    low = false,
}: {
    label: string;
    /** In bytes, or null when the disk couldn't be read. */
    free: number | null;
    total: number | null;
    low?: boolean;
}) {
    const known = free !== null && total !== null && total > 0;

    return (
        <div className="grid gap-2 py-2.5 md:py-2">
            <div className="flex items-baseline justify-between gap-4">
                <dt className="min-w-0 truncate font-medium max-md:text-field">{label}</dt>
                <dd className="shrink-0 text-right text-sm text-muted-foreground tabular-nums">
                    {!known ? (
                        "Couldn't read the disk just now"
                    ) : low ? (
                        <StatusDot state="error" label={`Only ${formatBytes(free)} free of ${formatBytes(total)}`} />
                    ) : (
                        `${formatBytes(free)} free of ${formatBytes(total)}`
                    )}
                </dd>
            </div>
            {known && (
                <div aria-hidden="true" className="h-1.5 overflow-hidden rounded-full bg-muted">
                    <div
                        className={cn('h-full rounded-full', low ? 'bg-down' : 'bg-muted-foreground')}
                        style={{ width: `${Math.min(100, Math.max(0, (1 - free / total) * 100))}%` }}
                    />
                </div>
            )}
        </div>
    );
}

/** A titled group of rows, separated from the next by space instead of a box. */
export function StatusGroup({ title, children }: { title: string; children: ReactNode }) {
    return (
        <section className="grid gap-1">
            <h2>{title}</h2>
            <dl className="grid">{children}</dl>
        </section>
    );
}

/** Says in one line that nothing needs attention, and when that was looked at. */
export function AllWell({ children, checked }: { children: ReactNode; checked?: string }) {
    return (
        <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-0.5 rounded-lg bg-muted px-4 py-3 text-sm">
            <p role="status" className="flex items-center gap-2">
                <CircleCheckIcon aria-hidden="true" className="size-4.5 shrink-0 text-up-text" />
                <span className="font-medium">{children}</span>
            </p>
            {checked && <p className="text-muted-foreground tabular-nums max-md:pl-6.5">{checked}</p>}
        </div>
    );
}

export interface ProblemLine {
    title: string;
    detail?: string;
    /** When it started, already written out. */
    since?: string;
}

/** What needs attention, first on the page. */
export function ProblemList({ problems, checked }: { problems: ProblemLine[]; checked?: string }) {
    return (
        <section aria-labelledby="problems-title" className="grid gap-2">
            <h2 id="problems-title" className="flex items-center gap-2 text-down-text">
                <CircleAlertIcon aria-hidden="true" className="size-4.5 shrink-0" />
                {problems.length === 1 ? 'One thing needs attention' : `${problems.length} things need attention`}
            </h2>
            <ul className="grid">
                {problems.map((problem, index) => (
                    <li key={index} className="grid gap-0.5 py-2">
                        <p className="text-sm font-semibold">{problem.title}</p>
                        {problem.detail && <p className="text-sm text-muted-foreground">{problem.detail}</p>}
                        {problem.since && <p className="text-sm text-muted-foreground">{problem.since}</p>}
                    </li>
                ))}
            </ul>
            {checked && <p className="text-sm text-muted-foreground tabular-nums">{checked}</p>}
        </section>
    );
}
