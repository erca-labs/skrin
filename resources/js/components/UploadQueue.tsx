import { CheckCircle2Icon, CircleAlertIcon, RotateCcwIcon, XIcon } from 'lucide-react';
import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { formatBytes } from '@/lib/format';
import type { UploadItem } from '@/lib/uploadQueue';

export type { UploadItem } from '@/lib/uploadQueue';

/** Up to this many uploads, each has its own row. */
const MAX_ROWS = 6;
/** Rows a larger queue shows: the running uploads and the next to wait. The rest are counted. */
const MANY_ROWS = 4;
/** Failed rows shown before "Show all". */
const MAX_FAILED_ROWS = 3;

interface Props {
    items: readonly UploadItem[];
    onCancel: (id: string) => void;
    onRetry: (id: string) => void;
    onClearDone: () => void;
    onCancelAll?: () => void;
    onRetryFailed?: () => void;
    onDismissFailed?: () => void;
}

function plural(count: number, one: string, many: string): string {
    return `${count.toLocaleString('en')} ${count === 1 ? one : many}`;
}

function percent(uploaded: number, size: number): number {
    return size > 0 ? Math.min(100, Math.round((uploaded / size) * 100)) : 100;
}

function ProgressBar({ value, label }: { value: number; label: string }) {
    return (
        <div
            role="progressbar"
            aria-valuenow={value}
            aria-valuemin={0}
            aria-valuemax={100}
            aria-label={label}
            className="h-1.5 overflow-hidden rounded-full bg-muted"
        >
            <div className="h-full rounded-full bg-primary" style={{ width: `${value}%` }} />
        </div>
    );
}

function UploadRow({
    item,
    onCancel,
    onRetry,
    showError = true,
    bar = true,
}: {
    item: UploadItem;
    onCancel: (id: string) => void;
    onRetry: (id: string) => void;
    /** False when the queue already says, once, why every failed file failed. */
    showError?: boolean;
    /** False in a large queue, whose overall bar already shows progress. */
    bar?: boolean;
}) {
    const pct = percent(item.uploaded, item.size);
    let detail = `${pct}% · ${formatBytes(item.size)}`;
    if (item.status === 'done') {
        detail = formatBytes(item.size);
    } else if (item.status === 'waiting') {
        detail = `Waiting · ${formatBytes(item.size)}`;
    } else if (item.status === 'error') {
        detail = item.retryable === false ? '' : formatBytes(item.size);
    }

    return (
        <div className="grid gap-1.5 border-t border-border pt-2.5 first:border-t-0 first:pt-0">
            <div className="flex flex-wrap items-center justify-between gap-2 sm:flex-nowrap sm:gap-3">
                <div className="flex min-w-0 items-center gap-2">
                    {item.status === 'done' && (
                        <CheckCircle2Icon aria-hidden="true" className="size-4 shrink-0 text-up-text" />
                    )}
                    {item.status === 'error' && (
                        <CircleAlertIcon aria-hidden="true" className="size-4 shrink-0 text-down-text" />
                    )}
                    <span className="truncate text-sm font-medium" title={item.name}>
                        {item.name}
                    </span>
                </div>
                <div className="flex shrink-0 items-center gap-2">
                    {detail && <span className="text-code text-muted-foreground tabular-nums">{detail}</span>}
                    {item.status === 'error' && item.retryable !== false && (
                        <Button variant="icon" aria-label={`Retry ${item.name}`} onClick={() => onRetry(item.id)}>
                            <RotateCcwIcon aria-hidden="true" />
                        </Button>
                    )}
                    {(item.status === 'uploading' || item.status === 'waiting') && (
                        <Button variant="icon" aria-label={`Cancel ${item.name}`} onClick={() => onCancel(item.id)}>
                            <XIcon aria-hidden="true" />
                        </Button>
                    )}
                </div>
            </div>
            {item.status === 'uploading' && bar && <ProgressBar value={pct} label={`Progress for ${item.name}`} />}
            {item.status === 'error' && item.error && showError && (
                <p className="text-sm font-semibold text-down-text">{item.error}</p>
            )}
        </div>
    );
}

/**
 * The uploads a page has started. A few files show a row each. Many show one overall
 * line and a handful of rows, with every failed file still reachable.
 */
export function UploadQueue({
    items,
    onCancel,
    onRetry,
    onClearDone,
    onCancelAll,
    onRetryFailed,
    onDismissFailed,
}: Props) {
    const [showAllFailed, setShowAllFailed] = useState(false);

    if (items.length === 0) {
        return null;
    }

    const uploading: UploadItem[] = [];
    const waiting: UploadItem[] = [];
    const done: UploadItem[] = [];
    const failed: UploadItem[] = [];
    let totalBytes = 0;
    let uploadedBytes = 0;
    for (const item of items) {
        if (item.status === 'uploading') uploading.push(item);
        else if (item.status === 'waiting') waiting.push(item);
        else if (item.status === 'done') done.push(item);
        else failed.push(item);
        if (item.status !== 'error') {
            totalBytes += item.size;
            uploadedBytes += item.status === 'done' ? item.size : item.uploaded;
        }
    }

    const active = uploading.length + waiting.length;
    const many = items.length > MAX_ROWS;
    const retryable = failed.filter((item) => item.retryable !== false).length;

    // Running uploads first, then the next to wait, then the latest to finish. Once a large
    // queue has nothing left to do, its summary line says enough.
    const rowLimit = many ? MANY_ROWS : MAX_ROWS;
    const recentDone = many && active === 0 ? [] : done.slice(-rowLimit).reverse();
    const rows = [...uploading, ...waiting.slice(0, rowLimit), ...recentDone].slice(0, rowLimit);
    const hiddenWaiting = waiting.length - rows.filter((item) => item.status === 'waiting').length;
    const hiddenDone = active > 0 ? done.length - rows.filter((item) => item.status === 'done').length : 0;
    const failedRows = showAllFailed ? failed : failed.slice(0, MAX_FAILED_ROWS);
    // When every file failed for the same reason, say it once rather than on every row.
    const sharedError =
        failed.length > 1 && failed.every((item) => item.error === failed[0].error) ? failed[0].error : undefined;
    const overall = totalBytes > 0 ? percent(uploadedBytes, totalBytes) : active > 0 ? 0 : 100;

    return (
        <section aria-label="Uploads" className="grid gap-3 border-y border-border py-4">
            <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
                <p className="text-sm font-semibold">
                    {active > 0 ? `Uploading ${plural(active, 'file', 'files')}` : 'Uploads'}
                </p>
                <div className="flex items-center gap-4">
                    {onCancelAll && active > 1 && (
                        <Button variant="link" onClick={onCancelAll}>
                            Cancel all
                        </Button>
                    )}
                    {done.length > 0 && (
                        <Button variant="link" onClick={onClearDone}>
                            Clear finished
                        </Button>
                    )}
                </div>
            </div>

            {many && (
                <div className="grid gap-1.5">
                    <div className="flex items-center justify-between gap-3 text-sm text-muted-foreground tabular-nums">
                        <span>
                            {done.length.toLocaleString('en')} of {items.length.toLocaleString('en')} done
                            {waiting.length > 0 && ` · ${waiting.length.toLocaleString('en')} waiting`}
                        </span>
                        <span>{overall}%</span>
                    </div>
                    <ProgressBar value={overall} label="Overall upload progress" />
                </div>
            )}

            {failed.length > 0 && (
                <div className="grid gap-2.5">
                    <div role="alert" className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
                        <div className="grid gap-0.5">
                            <p className="text-sm font-semibold text-down-text">
                                {failed.length === 1
                                    ? 'One file could not be uploaded.'
                                    : `${plural(failed.length, 'file', 'files')} could not be uploaded.`}
                            </p>
                            {sharedError && <p className="text-sm text-down-text">{sharedError}</p>}
                        </div>
                        <div className="flex items-center gap-4">
                            {onRetryFailed && retryable > 1 && (
                                <Button variant="link" onClick={onRetryFailed}>
                                    Retry all
                                </Button>
                            )}
                            {onDismissFailed && (
                                <Button variant="link" onClick={onDismissFailed}>
                                    Dismiss
                                </Button>
                            )}
                        </div>
                    </div>
                    {failedRows.map((item) => (
                        <UploadRow
                            key={item.id}
                            item={item}
                            onCancel={onCancel}
                            onRetry={onRetry}
                            showError={!sharedError}
                        />
                    ))}
                    {failed.length > MAX_FAILED_ROWS && (
                        <Button
                            variant="link"
                            className="justify-self-start"
                            onClick={() => setShowAllFailed((value) => !value)}
                        >
                            {showAllFailed ? 'Show fewer' : `Show all ${failed.length.toLocaleString('en')} failed`}
                        </Button>
                    )}
                </div>
            )}

            {rows.length > 0 && (
                <div className={`grid gap-2.5 ${failed.length > 0 ? 'border-t border-border pt-2.5' : ''}`}>
                    {rows.map((item) => (
                        <UploadRow key={item.id} item={item} onCancel={onCancel} onRetry={onRetry} bar={!many} />
                    ))}
                </div>
            )}

            {(hiddenWaiting > 0 || hiddenDone > 0) && (
                <p className="text-sm text-muted-foreground tabular-nums">
                    {[
                        hiddenWaiting > 0 && `${plural(hiddenWaiting, 'more file', 'more files')} waiting`,
                        hiddenDone > 0 && `${hiddenDone.toLocaleString('en')} more done`,
                    ]
                        .filter(Boolean)
                        .join(' · ')}
                </p>
            )}
        </section>
    );
}
