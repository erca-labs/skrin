import { RadioGroup } from 'radix-ui';
import type { ComponentProps } from 'react';

import { cn } from '@/lib/utils';

/** One choice among a few short options, all visible at once. */
export function Segmented({ className, ...props }: ComponentProps<typeof RadioGroup.Root>) {
    return (
        <RadioGroup.Root
            className={cn('inline-flex shrink-0 rounded-md bg-muted p-0.5 data-disabled:opacity-40', className)}
            {...props}
        />
    );
}

export function SegmentedItem({ className, ...props }: ComponentProps<typeof RadioGroup.Item>) {
    return (
        <RadioGroup.Item
            className={cn(
                'inline-flex min-h-[calc(var(--control-height)-0.25rem)] cursor-pointer items-center justify-center gap-1.5 rounded-[calc(var(--radius-md)-0.125rem)] px-3 text-sm font-medium whitespace-nowrap text-muted-foreground transition-colors hover:text-foreground disabled:cursor-default data-[state=checked]:bg-picked data-[state=checked]:text-foreground data-[state=checked]:shadow-control',
                className,
            )}
            {...props}
        />
    );
}
