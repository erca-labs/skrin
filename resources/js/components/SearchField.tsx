import { SearchIcon } from 'lucide-react';
import type { ComponentProps } from 'react';

import { Input } from '@/components/ui/input';
import { cn } from '@/lib/utils';

/** Finds something in what the page lists. It's filled and without an edge, unlike the fields of a form. */
export function SearchField({ className, ...props }: Omit<ComponentProps<'input'>, 'type'>) {
    return (
        <div className={cn('relative', className)}>
            <SearchIcon
                aria-hidden="true"
                className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
            />
            <Input
                type="search"
                className="border-0 bg-muted pl-9 max-md:min-h-11 max-md:rounded-lg max-md:pl-10"
                {...props}
            />
        </div>
    );
}
