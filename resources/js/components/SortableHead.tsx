import { ArrowDownIcon, ArrowUpIcon } from 'lucide-react';
import type { ComponentProps } from 'react';

import { TableHead } from '@/components/ui/table';
import { type SortColumn, type Sorting, toggleSorting } from '@/lib/sorting';
import { cn } from '@/lib/utils';

/** A column heading that sorts the table, and turns the order around when clicked again. */
export function SortableHead({
    column,
    sorting,
    onSortingChange,
    className,
    children,
    ...props
}: ComponentProps<typeof TableHead> & {
    column: SortColumn;
    sorting: Sorting;
    onSortingChange: (sorting: Sorting) => void;
}) {
    const active = sorting.column === column;
    const Arrow = sorting.direction === 'asc' ? ArrowUpIcon : ArrowDownIcon;

    return (
        <TableHead
            aria-sort={active ? (sorting.direction === 'asc' ? 'ascending' : 'descending') : undefined}
            className={cn('group/sort p-0', className)}
            {...props}
        >
            <button
                type="button"
                onClick={() => onSortingChange(toggleSorting(sorting, column))}
                className="inline-flex w-full cursor-pointer items-center gap-1.5 rounded-md px-3 py-2.5 group-data-numeric/sort:flex-row-reverse hover:text-foreground"
            >
                {children}
                {/* Keeps its place while hidden, so the columns stay still. */}
                <Arrow aria-hidden="true" className={cn('size-3.5 shrink-0', !active && 'invisible')} />
            </button>
        </TableHead>
    );
}
