import { DownloadIcon, FolderInputIcon, Trash2Icon, XIcon } from 'lucide-react';

import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';

interface Props {
    count: number;
    total: number;
    /** Set while an action runs, so it isn't sent twice. */
    busy?: boolean;
    /** Set for a moment after Download, while the browser starts saving. */
    downloading?: boolean;
    /** Why the actions are off, such as too many chosen at once. */
    limitNote?: string;
    onSelectAll: () => void;
    onDownload: () => void;
    /** Left out for people who may only view, who then see Download alone. */
    onMove?: () => void;
    onTrash?: () => void;
    onDone: () => void;
    className?: string;
}

/**
 * Stays at the bottom of the screen while items are selected. It sits in the page's flow,
 * so at the end of the list it settles below the last item instead of covering it.
 */
export function SelectionBar({
    count,
    total,
    busy = false,
    downloading = false,
    limitNote,
    onSelectAll,
    onDownload,
    onMove,
    onTrash,
    onDone,
    className,
}: Props) {
    const off = count === 0 || busy || limitNote !== undefined;
    const editing = onMove !== undefined || onTrash !== undefined;

    return (
        // Fades into the page colour behind the bar, so rows don't show through below it. The tab bar hides meanwhile.
        <div
            data-selecting
            className={cn(
                'sticky bottom-0 z-20 -mx-5 bg-linear-to-t from-card from-70% px-4 pt-4 pb-[max(1rem,calc(env(safe-area-inset-bottom)-0.5rem))] md:-mx-7 md:px-7 md:pb-6 lg:-mx-8 lg:px-8',
                className,
            )}
        >
            <div
                role="toolbar"
                aria-label="Selected items"
                className="grid gap-2 rounded-xl bg-popover p-2 shadow-float sm:flex sm:items-center sm:justify-between"
            >
                <div className="flex min-w-0 items-center gap-1">
                    <Button variant="icon" aria-label="Stop selecting" onClick={onDone}>
                        <XIcon aria-hidden="true" />
                    </Button>
                    <p aria-live="polite" className="min-w-0 flex-1 text-sm font-semibold tabular-nums">
                        {count === 0 ? 'Nothing selected' : `${count.toLocaleString('en')} selected`}
                        {limitNote && <span className="block font-normal text-muted-foreground">{limitNote}</span>}
                    </p>
                    {count < total && (
                        <Button variant="link" className="px-2" onClick={onSelectAll}>
                            Select all
                        </Button>
                    )}
                </div>
                <div className={cn('grid gap-2 sm:flex', editing ? 'grid-cols-3' : 'grid-cols-1')}>
                    <Button
                        variant="outline"
                        className="max-sm:px-2"
                        disabled={off || downloading}
                        onClick={onDownload}
                    >
                        <DownloadIcon aria-hidden="true" />
                        {downloading ? 'Starting…' : 'Download'}
                    </Button>
                    {onMove && (
                        <Button variant="outline" className="max-sm:px-2" disabled={off} onClick={onMove}>
                            <FolderInputIcon aria-hidden="true" />
                            Move
                        </Button>
                    )}
                    {onTrash && (
                        <Button
                            variant="outline"
                            className="max-sm:px-2"
                            aria-label="Move to Trash"
                            disabled={off}
                            onClick={onTrash}
                        >
                            <Trash2Icon aria-hidden="true" />
                            {/* "Move to Trash" doesn't fit beside two others on a phone. */}
                            <span className="sm:hidden">Trash</span>
                            <span className="max-sm:hidden">Move to Trash</span>
                        </Button>
                    )}
                </div>
            </div>
        </div>
    );
}
