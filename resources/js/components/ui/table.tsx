import type { ComponentProps } from 'react';

import { cn } from '@/lib/utils';

/** Reaches a little outside the page's margins, so that text lines up with the title while the fill behind a row has room around it. */
export function Table({ className, ...props }: ComponentProps<'table'>) {
    return (
        <div className="-mx-3 overflow-x-auto">
            <table className={cn('w-full border-separate border-spacing-0 text-left', className)} {...props} />
        </div>
    );
}

export function TableHeader({ className, ...props }: ComponentProps<'thead'>) {
    return <thead className={className} {...props} />;
}

export function TableBody(props: ComponentProps<'tbody'>) {
    return <tbody {...props} />;
}

/** Set `interactive` on a row that opens something. The cells draw the fill, since a row can't have round corners. */
export function TableRow({
    className,
    interactive = false,
    ...props
}: ComponentProps<'tr'> & { interactive?: boolean }) {
    return (
        <tr
            className={cn(
                'group/tr',
                interactive &&
                    'cursor-pointer not-data-selected:hover:[--row:var(--muted)] not-data-selected:has-[[data-row-main]:active]:[--row:var(--muted)]',
                'data-selected:[--row:var(--selected)]',
                className,
            )}
            {...props}
        />
    );
}

export function TableHead({ className, ...props }: ComponentProps<'th'>) {
    return (
        <th
            scope="col"
            className={cn(
                'h-8 px-3 text-code font-medium whitespace-nowrap text-muted-foreground data-numeric:text-right',
                className,
            )}
            {...props}
        />
    );
}

export function TableCell({ className, ...props }: ComponentProps<'td'>) {
    return (
        <td
            className={cn(
                'relative h-16 bg-(--row,transparent) px-3 py-2 align-middle first:rounded-l-md last:rounded-r-md data-numeric:text-right data-numeric:text-sm data-numeric:whitespace-nowrap data-numeric:text-muted-foreground data-numeric:tabular-nums md:h-11 md:py-[5px]',
                // Rows are close to each other on a phone, so a line tells them apart.
                'max-md:first:text-field max-md:after:absolute max-md:after:inset-x-0 max-md:after:bottom-0 max-md:after:h-px max-md:after:bg-border max-md:first:after:left-3 max-md:last:after:right-3 max-md:group-last/tr:after:hidden',
                className,
            )}
            {...props}
        />
    );
}
