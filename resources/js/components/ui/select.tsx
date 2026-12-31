import { ChevronDownIcon } from 'lucide-react';
import type { ComponentProps } from 'react';

import { cn } from '@/lib/utils';

export function Select({ className, ...props }: ComponentProps<'select'>) {
    return (
        <div className="relative">
            <select
                className={cn(
                    'min-h-(--control-height) w-full appearance-none rounded-md border border-input bg-card pr-9 pl-3 text-field text-foreground disabled:opacity-40 aria-invalid:border-2 aria-invalid:border-down md:pointer-fine:text-sm',
                    className,
                )}
                {...props}
            />
            <ChevronDownIcon
                aria-hidden="true"
                className="pointer-events-none absolute top-1/2 right-3 size-4 -translate-y-1/2 text-muted-foreground"
            />
        </div>
    );
}
