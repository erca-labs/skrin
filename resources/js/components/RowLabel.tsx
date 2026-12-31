import type { ReactNode } from 'react';

import { cn } from '@/lib/utils';

interface Props {
    /** An EntryIcon or a DeviceIcon. People have none. */
    icon?: ReactNode;
    name: string;
    /** Right after the name, such as a lock or "You". */
    tag?: ReactNode;
    /** What to know about it, below the name. Several facts have space between them, not dots. */
    children?: ReactNode;
    /** For the line of facts, when the same facts have columns of their own on a wide screen. */
    factsClassName?: string;
}

/** The start of a list row: its icon and name, with a line of facts below. */
export function RowLabel({ icon, name, tag, children, factsClassName }: Props) {
    return (
        <span className="flex min-w-0 items-center gap-3">
            {icon}
            <span className="grid min-w-0">
                <span className="flex min-w-0 items-center gap-2 font-medium max-md:text-field">
                    <span className="truncate">{name}</span>
                    {tag}
                </span>
                {children && (
                    <span
                        className={cn(
                            'flex min-w-0 flex-wrap gap-x-3.5 text-code font-normal text-muted-foreground tabular-nums *:min-w-0 *:truncate',
                            factsClassName,
                        )}
                    >
                        {children}
                    </span>
                )}
            </span>
        </span>
    );
}
