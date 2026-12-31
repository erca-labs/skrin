import { cva, type VariantProps } from 'class-variance-authority';
import type { ComponentProps } from 'react';

import { cn } from '@/lib/utils';

const alertVariants = cva('flex gap-3 rounded-lg px-4 [&>:first-child]:min-w-0', {
    variants: {
        variant: {
            default: 'flex-wrap items-center justify-between gap-y-0 bg-muted py-1.5 sm:flex-nowrap [&>p]:py-1.5',
            down: 'flex-col bg-alert py-3.5 text-alert-foreground md:flex-row md:items-center md:justify-between',
        },
    },
    defaultVariants: { variant: 'default' },
});

export function Alert({ className, variant, ...props }: ComponentProps<'div'> & VariantProps<typeof alertVariants>) {
    return <div className={cn(alertVariants({ variant }), className)} {...props} />;
}
