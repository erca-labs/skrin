import { cva, type VariantProps } from 'class-variance-authority';
import { Slot } from 'radix-ui';
import type { ComponentProps } from 'react';

import { cn } from '@/lib/utils';

const buttonVariants = cva(
    'inline-flex min-h-(--control-height) cursor-pointer items-center justify-center gap-2 rounded-md text-sm font-medium whitespace-nowrap transition-colors disabled:cursor-default disabled:opacity-40 [&_svg]:size-4 [&_svg]:shrink-0',
    {
        variants: {
            variant: {
                default:
                    'bg-action px-3.5 text-action-foreground shadow-action not-disabled:hover:opacity-90 not-disabled:active:opacity-80',
                outline:
                    'bg-control px-3.5 text-foreground shadow-control not-disabled:hover:bg-control-hover not-disabled:active:bg-control-active',
                alert: 'shrink-0 bg-alert-foreground px-3.5 text-alert not-disabled:hover:bg-alert-foreground/90 not-disabled:active:bg-alert-foreground/80 focus-visible:outline-alert-foreground',
                link: 'text-primary underline-offset-3 hover:underline active:opacity-70',
                icon: 'min-w-(--control-height) text-foreground not-disabled:hover:bg-muted not-disabled:active:bg-border',
                /** Floats over the top of the page on a phone. */
                float: 'size-11 rounded-full bg-glass text-foreground shadow-float active:bg-popover [&_svg]:size-5',
                /** One of a few actions side by side in a sheet. */
                tile: 'min-h-18 flex-col gap-1.5 rounded-xl bg-muted px-2 text-foreground not-disabled:active:bg-border [&_svg]:size-5',
                /** The page's main action beside the tab bar on a phone. */
                round: 'size-15.5 rounded-full bg-action text-action-foreground shadow-float not-disabled:active:opacity-80 [&_svg]:size-6',
            },
        },
        defaultVariants: { variant: 'default' },
    },
);

type Props = ComponentProps<'button'> & VariantProps<typeof buttonVariants> & { asChild?: boolean };

export function Button({ className, variant, asChild = false, type = 'button', ...props }: Props) {
    const classes = cn(buttonVariants({ variant }), className);

    return asChild ? (
        <Slot.Root className={classes} {...props} />
    ) : (
        <button type={type} className={classes} {...props} />
    );
}
