import { cva, type VariantProps } from 'class-variance-authority';

import { cn } from '@/lib/utils';

const dotVariants = cva('size-2 shrink-0 rounded-full', {
    variants: {
        state: {
            synced: 'bg-up',
            offline: 'border border-muted-foreground bg-transparent',
            error: 'bg-down',
        },
    },
    defaultVariants: { state: 'synced' },
});

type Props = VariantProps<typeof dotVariants> & {
    label: string;
    className?: string;
};

/** Status is always paired with words, never communicated by colour alone. */
export function StatusDot({ state, label, className }: Props) {
    return (
        <span
            className={cn(
                'inline-flex items-center gap-1.5 text-sm whitespace-nowrap text-muted-foreground',
                state === 'error' && 'font-semibold text-down-text',
                className,
            )}
        >
            <span aria-hidden="true" className={dotVariants({ state })} />
            {label}
        </span>
    );
}
