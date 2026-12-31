import { XIcon } from 'lucide-react';
import { Dialog as DialogPrimitive } from 'radix-ui';
import { type ComponentProps, type PointerEvent, useRef, useState } from 'react';

import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';

export const Dialog = DialogPrimitive.Root;
export const DialogTrigger = DialogPrimitive.Trigger;
export const DialogClose = DialogPrimitive.Close;

const DISMISS_DISTANCE_PX = 80;

function isTouchOrCompactViewport(): boolean {
    return (
        typeof window !== 'undefined' &&
        typeof window.matchMedia === 'function' &&
        window.matchMedia('(pointer: coarse), (max-width: 639px)').matches
    );
}

export function DialogContent({
    className,
    children,
    style,
    onOpenAutoFocus,
    ref,
    ...props
}: ComponentProps<typeof DialogPrimitive.Content>) {
    const contentRef = useRef<HTMLDivElement | null>(null);
    const closeRef = useRef<HTMLButtonElement>(null);
    const dragStartY = useRef<number | null>(null);
    const [dragOffsetY, setDragOffsetY] = useState(0);

    function setContentRef(node: HTMLDivElement | null) {
        contentRef.current = node;
        if (typeof ref === 'function') {
            ref(node);
        } else if (ref) {
            ref.current = node;
        }
    }

    function handleOpenAutoFocus(event: Event) {
        onOpenAutoFocus?.(event);
        if (event.defaultPrevented) return;
        // Avoid popping open the software keyboard automatically when a bottom sheet opens on touch devices.
        if (isTouchOrCompactViewport()) {
            event.preventDefault();
            contentRef.current?.focus({ preventScroll: true });
        }
    }

    function handleHandlePointerDown(event: PointerEvent<HTMLDivElement>) {
        if (event.button !== 0) return;
        dragStartY.current = event.clientY;
        event.currentTarget.setPointerCapture(event.pointerId);
    }

    function handleHandlePointerMove(event: PointerEvent<HTMLDivElement>) {
        if (dragStartY.current === null) return;
        const delta = Math.max(0, event.clientY - dragStartY.current);
        setDragOffsetY(delta);
    }

    function handleHandlePointerEnd(event: PointerEvent<HTMLDivElement>) {
        if (dragStartY.current === null) return;
        const delta = Math.max(0, event.clientY - dragStartY.current);
        dragStartY.current = null;
        if (event.currentTarget.hasPointerCapture(event.pointerId)) {
            event.currentTarget.releasePointerCapture(event.pointerId);
        }
        setDragOffsetY(0);
        if (delta >= DISMISS_DISTANCE_PX) {
            closeRef.current?.click();
        }
    }

    return (
        <DialogPrimitive.Portal>
            <DialogPrimitive.Overlay className="skrin-dialog-overlay fixed inset-0 z-50 bg-overlay" />
            <DialogPrimitive.Content
                ref={setContentRef}
                onOpenAutoFocus={handleOpenAutoFocus}
                style={
                    dragOffsetY > 0
                        ? { ...style, transform: `translateY(${dragOffsetY}px)`, transition: 'none' }
                        : style
                }
                className={cn(
                    'skrin-dialog-content fixed inset-x-2 bottom-2 z-50 grid max-h-[calc(88dvh-1rem)] w-auto max-w-none gap-4 overflow-y-auto overscroll-contain rounded-sheet bg-card px-5 pt-2.5 pb-[max(1.25rem,calc(env(safe-area-inset-bottom)-0.5rem))] shadow-float outline-none transition-transform duration-150 ease-out sm:inset-auto sm:top-1/2 sm:left-1/2 sm:max-h-[calc(100dvh-2rem)] sm:w-[calc(100%-2rem)] sm:max-w-md sm:-translate-x-1/2 sm:-translate-y-1/2 sm:rounded-xl sm:p-6 sm:transition-none',
                    className,
                )}
                {...props}
            >
                <div
                    aria-hidden="true"
                    data-slot="sheet-handle"
                    onPointerDown={handleHandlePointerDown}
                    onPointerMove={handleHandlePointerMove}
                    onPointerUp={handleHandlePointerEnd}
                    onPointerCancel={handleHandlePointerEnd}
                    className="-mt-1 flex touch-none justify-center pt-1 pb-2 sm:hidden"
                >
                    <span className="h-1 w-10 rounded-full bg-border" />
                </div>
                {children}
                <DialogPrimitive.Close asChild>
                    <Button
                        ref={closeRef}
                        variant="icon"
                        aria-label="Close"
                        className="absolute top-4 right-4 rounded-full sm:top-3 sm:right-3 sm:rounded-md"
                    >
                        <XIcon aria-hidden="true" />
                    </Button>
                </DialogPrimitive.Close>
            </DialogPrimitive.Content>
        </DialogPrimitive.Portal>
    );
}

export function DialogTitle({ className, ...props }: ComponentProps<typeof DialogPrimitive.Title>) {
    return (
        <DialogPrimitive.Title
            className={cn('pr-10 text-title font-semibold tracking-[-0.025em]', className)}
            {...props}
        />
    );
}

export function DialogDescription({ className, ...props }: ComponentProps<typeof DialogPrimitive.Description>) {
    // Pulled up from the dialog's gap: the line belongs to the title above it.
    return <DialogPrimitive.Description className={cn('-mt-3 text-sm text-muted-foreground', className)} {...props} />;
}

export function DialogFooter({ className, ...props }: ComponentProps<'div'>) {
    return <div className={cn('flex flex-col-reverse gap-2.5 sm:flex-row sm:justify-end', className)} {...props} />;
}
