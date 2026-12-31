import { Mark } from '@/components/Wordmark';
import { cn } from '@/lib/utils';

/** The app's icon, as it looks on the home screen. Set its size with a class such as size-21. */
export function AppTile({ className }: { className?: string }) {
    return (
        <span
            aria-hidden="true"
            className={cn('grid shrink-0 place-items-center rounded-[28%] bg-paper shadow-float', className)}
        >
            <Mark className="w-[57%]" />
        </span>
    );
}
