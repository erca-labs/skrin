import { XIcon } from 'lucide-react';

import { Button } from '@/components/ui/button';
import { dismissToast, pauseToastTimer, resumeToastTimer, useToasts } from '@/lib/toast';
import { cn } from '@/lib/utils';

export interface RealtimeToastCardProps {
    message: string;
    onDismiss?: () => void;
    onPointerEnter?: () => void;
    onPointerLeave?: () => void;
    onFocus?: () => void;
    onBlur?: () => void;
    className?: string;
}

/** Calm floating notice for remote file and folder updates, built strictly with Skrin tokens. */
export function RealtimeToastCard({
    message,
    onDismiss,
    onPointerEnter,
    onPointerLeave,
    onFocus,
    onBlur,
    className,
}: RealtimeToastCardProps) {
    return (
        <div
            role="status"
            aria-live="polite"
            onPointerEnter={onPointerEnter}
            onPointerLeave={onPointerLeave}
            onFocus={onFocus}
            onBlur={onBlur}
            className={cn(
                'pointer-events-auto flex max-w-full items-center justify-between gap-2.5 rounded-lg bg-glass px-3.5 py-2.5 text-sm text-foreground shadow-float',
                className,
            )}
        >
            <span className="min-w-0 wrap-anywhere">{message}</span>
            {onDismiss && (
                <Button
                    type="button"
                    variant="icon"
                    aria-label="Dismiss notification"
                    onClick={onDismiss}
                    className="-mr-1.5 size-7 shrink-0 text-muted-foreground hover:text-foreground"
                >
                    <XIcon aria-hidden="true" className="size-4" />
                </Button>
            )}
        </div>
    );
}

/** Fixed viewport stacking active calm realtime notifications without blocking the workspace. */
export function RealtimeToastViewport() {
    const items = useToasts();
    if (items.length === 0) {
        return null;
    }

    return (
        <div
            aria-label="Updates"
            className="pointer-events-none fixed inset-x-4 bottom-24 z-40 flex flex-col items-end gap-2 md:inset-x-auto md:right-5 md:bottom-5 md:w-80"
        >
            {items.map((item) => (
                <RealtimeToastCard
                    key={item.id}
                    message={item.message}
                    onDismiss={() => dismissToast(item.id)}
                    onPointerEnter={() => pauseToastTimer(item.id, 'hover')}
                    onPointerLeave={() => resumeToastTimer(item.id, 'hover')}
                    onFocus={() => pauseToastTimer(item.id, 'focus')}
                    onBlur={() => resumeToastTimer(item.id, 'focus')}
                />
            ))}
        </div>
    );
}
