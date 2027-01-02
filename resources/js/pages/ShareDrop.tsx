import { router } from '@inertiajs/react';
import { UploadIcon } from 'lucide-react';
import { type DragEvent, useCallback, useEffect, useRef, useState } from 'react';

import { UploadQueue } from '@/components/UploadQueue';
import { Alert } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { PublicLayout } from '@/layouts/PublicLayout';
import { formatBytes, formatDate } from '@/lib/format';
import { droppedFilesOnly, hasDirectory, type PickedFile, pickedFromInput, takeDropped } from '@/lib/pickedFiles';
import { type RealtimeCursor, useShareRealtime } from '@/lib/realtime';
import { dropUploadQueue, useRefreshAfterUploads, useUploadItems } from '@/lib/uploadQueue';

interface Props {
    slug: string;
    name: string;
    expiresAt: string;
    maxBytes?: number;
    uploadedBytes?: number;
    remainingBytes?: number;
    realtime?: RealtimeCursor;
}

function revokedMessage(reason: string): string {
    switch (reason) {
        case 'share_expired':
            return 'This drop link has expired.';
        case 'share_password_changed':
            return 'This drop link now requires a different password. Reload the page to enter it.';
        default:
            return 'This drop link is no longer accepting files.';
    }
}

export default function ShareDrop({ slug, name, expiresAt, maxBytes, uploadedBytes, remainingBytes, realtime }: Props) {
    const uploads = useUploadItems(dropUploadQueue);
    const [liveMaxBytes, setLiveMaxBytes] = useState(maxBytes);
    const [liveUploadedBytes, setLiveUploadedBytes] = useState(uploadedBytes);
    const [liveRemainingBytes, setLiveRemainingBytes] = useState(remainingBytes);
    const [revokedReason, setRevokedReason] = useState<string | null>(null);
    const [dragging, setDragging] = useState(false);
    const [folderNotice, setFolderNotice] = useState(false);
    const inputRef = useRef<HTMLInputElement>(null);
    const endpoint = `/s/${slug}/uploads`;
    const reloadingRef = useRef(false);
    const pendingQuotaRef = useRef<{ max_bytes: number; uploaded_bytes: number; remaining_bytes: number } | null>(null);
    const appliedPropsRef = useRef<{
        maxBytes?: number;
        uploadedBytes?: number;
        remainingBytes?: number;
    } | null>(null);

    const reconcileQuota = useCallback((baseMax?: number, baseUploaded?: number, baseRemaining?: number) => {
        const pending = pendingQuotaRef.current;
        reloadingRef.current = false;
        pendingQuotaRef.current = null;
        appliedPropsRef.current = {
            maxBytes: baseMax,
            uploadedBytes: baseUploaded,
            remainingBytes: baseRemaining,
        };
        if (pending) {
            setLiveMaxBytes(pending.max_bytes);
            setLiveUploadedBytes(pending.uploaded_bytes);
            setLiveRemainingBytes(pending.remaining_bytes);
            return;
        }
        setLiveMaxBytes(baseMax);
        setLiveUploadedBytes(baseUploaded);
        setLiveRemainingBytes(baseRemaining);
    }, []);

    useEffect(() => {
        const applied = appliedPropsRef.current;
        if (
            applied &&
            applied.maxBytes === maxBytes &&
            applied.uploadedBytes === uploadedBytes &&
            applied.remainingBytes === remainingBytes
        ) {
            return;
        }
        if (reloadingRef.current) {
            reconcileQuota(maxBytes, uploadedBytes, remainingBytes);
            return;
        }
        pendingQuotaRef.current = null;
        appliedPropsRef.current = { maxBytes, uploadedBytes, remainingBytes };
        setLiveMaxBytes(maxBytes);
        setLiveUploadedBytes(uploadedBytes);
        setLiveRemainingBytes(remainingBytes);
    }, [maxBytes, uploadedBytes, remainingBytes, reconcileQuota]);

    const reloadQuota = useCallback(() => {
        reloadingRef.current = true;
        pendingQuotaRef.current = null;
        appliedPropsRef.current = null;
        router.reload({
            only: ['uploadedBytes', 'remainingBytes', 'maxBytes'],
            onSuccess: (page) => {
                if (reloadingRef.current) {
                    const nextProps = page.props as Partial<Props>;
                    reconcileQuota(
                        nextProps.maxBytes ?? maxBytes,
                        nextProps.uploadedBytes ?? uploadedBytes,
                        nextProps.remainingBytes ?? remainingBytes,
                    );
                }
            },
            onFinish: () => {
                reloadingRef.current = false;
                pendingQuotaRef.current = null;
            },
        });
    }, [maxBytes, uploadedBytes, remainingBytes, reconcileQuota]);

    useShareRealtime(slug, {
        cursor: realtime,
        onMessage: (msg) => {
            if (msg.type !== 'share.drop') {
                return;
            }
            if (reloadingRef.current) {
                pendingQuotaRef.current = msg.payload;
            }
            setLiveMaxBytes(msg.payload.max_bytes);
            setLiveUploadedBytes(msg.payload.uploaded_bytes);
            setLiveRemainingBytes(msg.payload.remaining_bytes);
        },
        onResync: reloadQuota,
        onRevoked: (payload) => {
            setRevokedReason(payload.reason);
        },
    });

    useRefreshAfterUploads(dropUploadQueue, (target) => target.endpoint === endpoint, reloadQuota);

    function enqueueFiles(picked: PickedFile[]) {
        if (revokedReason) {
            return;
        }
        // A drop link takes files only. The server puts them in the link's folder whatever is sent.
        dropUploadQueue.add(picked.map(({ file }) => ({ file, folderId: 0, dir: '', endpoint })));
    }

    function handleDrop(event: DragEvent<HTMLDivElement>) {
        event.preventDefault();
        setDragging(false);
        if (revokedReason) {
            return;
        }
        const dropped = takeDropped(event.dataTransfer);
        setFolderNotice(hasDirectory(dropped));
        void droppedFilesOnly(dropped).then(({ files }) => enqueueFiles(files));
    }

    const hasLimit = typeof liveMaxBytes === 'number' && liveMaxBytes > 0;
    const remaining = hasLimit ? Math.max(0, liveRemainingBytes ?? liveMaxBytes - (liveUploadedBytes ?? 0)) : 0;

    return (
        <PublicLayout>
            <div className="grid gap-1">
                <h1 className="wrap-anywhere">Send files to {name}</h1>
                <p className="text-sm text-muted-foreground">
                    Files you add here go straight into this folder. Existing files stay private.
                    {expiresAt ? ` Link expires ${formatDate(expiresAt)}.` : ''}
                </p>
            </div>

            {revokedReason ? (
                <Alert>
                    <p className="text-sm">{revokedMessage(revokedReason)}</p>
                </Alert>
            ) : (
                <div
                    onDragOver={(event) => {
                        event.preventDefault();
                        setDragging(true);
                    }}
                    onDragLeave={() => setDragging(false)}
                    onDrop={handleDrop}
                    className={`grid justify-items-center gap-3 rounded-xl border-2 border-dashed px-6 py-12 text-center ${
                        dragging ? 'border-primary bg-selected' : 'border-border bg-panel'
                    }`}
                >
                    <UploadIcon aria-hidden="true" className="size-7 text-muted-foreground" />
                    <p className="font-semibold">
                        <span className="pointer-coarse:hidden">Drop files here</span>
                        <span className="pointer-fine:hidden">Choose files to send</span>
                    </p>
                    {hasLimit && (
                        <p className="text-code text-muted-foreground tabular-nums">
                            {remaining > 0
                                ? `${formatBytes(remaining)} of ${formatBytes(liveMaxBytes)} left`
                                : `This drop link has reached its ${formatBytes(liveMaxBytes)} limit.`}
                        </p>
                    )}
                    <input
                        ref={inputRef}
                        type="file"
                        multiple
                        className="sr-only"
                        aria-label="Choose files to send"
                        onChange={(event) => {
                            setFolderNotice(false);
                            enqueueFiles(pickedFromInput(event.target.files).filter((picked) => picked.dir === ''));
                            event.target.value = '';
                        }}
                    />
                    <Button onClick={() => inputRef.current?.click()}>Choose files</Button>
                </div>
            )}

            {folderNotice && !revokedReason && (
                <p role="status" className="text-sm text-muted-foreground">
                    Folders can't be sent here. Open the folder and send the files inside it, or send it as a ZIP file.
                </p>
            )}

            <UploadQueue
                items={uploads}
                onCancel={dropUploadQueue.cancel}
                onRetry={dropUploadQueue.retry}
                onClearDone={dropUploadQueue.clearDone}
                onCancelAll={dropUploadQueue.cancelAll}
                onRetryFailed={dropUploadQueue.retryFailed}
                onDismissFailed={dropUploadQueue.clearFailed}
            />
        </PublicLayout>
    );
}
