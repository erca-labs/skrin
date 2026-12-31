import { CheckIcon } from 'lucide-react';
import { DropdownMenu as MenuPrimitive } from 'radix-ui';
import type { ComponentProps } from 'react';

import { cn } from '@/lib/utils';

export const DropdownMenu = MenuPrimitive.Root;
export const DropdownMenuTrigger = MenuPrimitive.Trigger;

export function DropdownMenuContent({ className, ...props }: ComponentProps<typeof MenuPrimitive.Content>) {
    return (
        <MenuPrimitive.Portal>
            <MenuPrimitive.Content
                align="end"
                sideOffset={4}
                collisionPadding={12}
                className={cn(
                    'z-50 max-h-(--radix-dropdown-menu-content-available-height) min-w-48 overflow-y-auto rounded-lg bg-popover p-1 shadow-float',
                    className,
                )}
                {...props}
            />
        </MenuPrimitive.Portal>
    );
}

const itemClasses =
    'flex min-h-(--control-height) cursor-pointer items-center gap-2.5 rounded-[calc(var(--radius-lg)-0.25rem)] px-2.5 text-sm outline-none select-none data-highlighted:bg-muted [&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:text-muted-foreground';

export function DropdownMenuItem({ className, ...props }: ComponentProps<typeof MenuPrimitive.Item>) {
    return <MenuPrimitive.Item className={cn(itemClasses, className)} {...props} />;
}

export const DropdownMenuRadioGroup = MenuPrimitive.RadioGroup;

/** One of a few choices, with a check mark on the current one. */
export function DropdownMenuRadioItem({
    className,
    children,
    ...props
}: ComponentProps<typeof MenuPrimitive.RadioItem>) {
    return (
        <MenuPrimitive.RadioItem className={cn(itemClasses, className)} {...props}>
            {children}
            <MenuPrimitive.ItemIndicator className="ml-auto pl-4">
                <CheckIcon aria-hidden="true" />
            </MenuPrimitive.ItemIndicator>
        </MenuPrimitive.RadioItem>
    );
}

export function DropdownMenuLabel({ className, ...props }: ComponentProps<typeof MenuPrimitive.Label>) {
    return (
        <MenuPrimitive.Label
            className={cn('truncate px-2.5 py-2 text-sm text-muted-foreground', className)}
            {...props}
        />
    );
}

export function DropdownMenuSeparator({ className, ...props }: ComponentProps<typeof MenuPrimitive.Separator>) {
    return <MenuPrimitive.Separator className={cn('my-1 h-px bg-border', className)} {...props} />;
}
