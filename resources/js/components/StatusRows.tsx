import { CircleAlertIcon, CircleCheckIcon } from 'lucide-react';
import type { ReactNode } from 'react';

import { cn } from '@/lib/utils';

/** One fact about the server: a label, how it is, and more about it in a third column, or below when there is no room. */
export function StatusRow({ label, children, detail }: { label: string; children: ReactNode; detail?: ReactNode }) {
    return (
        <div className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-4 py-3 text-sm max-md:border-b max-md:border-border max-md:last:border-b-0 md:grid-cols-[12rem_minmax(0,1fr)] lg:grid-cols-[12rem_15rem_minmax(0,1fr)] md:py-2">
            <dt className="wrap-anywhere text-muted-foreground">{label}</dt>
            <dd className="max-w-52 min-w-0 text-right break-words md:max-w-none md:text-left">{children}</dd>
            {detail && (
                <dd className="flex flex-wrap gap-x-3.5 text-code text-muted-foreground max-md:col-span-full md:col-start-2 md:text-sm lg:col-start-3">
                    {detail}
                </dd>
            )}
        </div>
    );
}

/** A titled group of StatusRows, separated from the next by space instead of a box. */
export function StatusGroup({ title, children }: { title: string; children: ReactNode }) {
    return (
        <section className="grid gap-1">
            <h2>{title}</h2>
            <dl className="grid">{children}</dl>
        </section>
    );
}

/** Says in one line that nothing needs attention. */
export function AllWell({ children }: { children: ReactNode }) {
    return (
        <p role="status" className="flex items-center gap-2 rounded-lg bg-muted px-4 py-3 text-sm">
            <CircleCheckIcon aria-hidden="true" className="size-4.5 shrink-0 text-up-text" />
            <span className="font-medium">{children}</span>
        </p>
    );
}

export interface ProblemLine {
    title: string;
    detail?: string;
    /** When it started, already written out. */
    since?: string;
}

/** What needs attention, first on the page. */
export function ProblemList({ problems, className }: { problems: ProblemLine[]; className?: string }) {
    return (
        <section aria-labelledby="problems-title" className={cn('grid gap-2', className)}>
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
        </section>
    );
}
