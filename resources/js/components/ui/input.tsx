import type { ComponentProps } from 'react';

import { cn } from '@/lib/utils';

export function Input({ className, ...props }: ComponentProps<'input'>) {
    return (
        <input
            className={cn(
                'min-h-(--control-height) w-full rounded-md border border-input bg-card px-3 text-field placeholder:text-muted-foreground disabled:opacity-40 aria-invalid:border-2 aria-invalid:border-down md:pointer-fine:text-sm',
                className,
            )}
            {...props}
        />
    );
}
