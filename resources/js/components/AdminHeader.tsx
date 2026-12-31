import { Link } from '@inertiajs/react';
import type { ReactNode } from 'react';

import { cn } from '@/lib/utils';

const tabs = [
    { key: 'server', href: '/admin', label: 'Server' },
    { key: 'people', href: '/admin/people', label: 'People' },
] as const;

/** The title of the owner's Admin pages, with a tab for each. */
export function AdminHeader({ active, action }: { active: (typeof tabs)[number]['key']; action?: ReactNode }) {
    return (
        <div className="grid justify-items-start gap-3">
            <div className="flex w-full items-center justify-between gap-3">
                <h1>Admin</h1>
                {/* Takes no height, so the tabs stay put when only one of them has an action. */}
                {action && <div className="-my-1">{action}</div>}
            </div>
            <nav aria-label="Admin" className="flex rounded-md bg-muted p-0.5">
                {tabs.map((tab) => (
                    <Link
                        key={tab.key}
                        href={tab.href}
                        aria-current={tab.key === active ? 'page' : undefined}
                        className={cn(
                            'flex min-h-[calc(var(--control-height)-0.25rem)] items-center rounded-[calc(var(--radius-md)-0.125rem)] px-4 text-sm font-medium transition-colors',
                            tab.key === active
                                ? 'bg-picked shadow-control'
                                : 'text-muted-foreground hover:text-foreground',
                        )}
                    >
                        {tab.label}
                    </Link>
                ))}
            </nav>
        </div>
    );
}
