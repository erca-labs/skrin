import { router } from '@inertiajs/react';
import { DownloadIcon, FolderIcon } from 'lucide-react';
import { useEffect, useState } from 'react';

import { EmptyState } from '@/components/EmptyState';
import { EntryIcon } from '@/components/EntryIcon';
import { FilePreview, type PreviewKind } from '@/components/FilePreview';
import { FilePreviewDialog } from '@/components/FilePreviewDialog';
import { RowLabel } from '@/components/RowLabel';
import { Alert } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { PublicLayout } from '@/layouts/PublicLayout';
import { formatBytes, formatDate } from '@/lib/format';
import { type RealtimeCursor, useShareRealtime } from '@/lib/realtime';
import { clickRowMain } from '@/lib/rowClick';
import { formatChangeSummaryToast, pushToast } from '@/lib/toast';
import type { Entry } from '@/pages/Folder';

interface Props {
    slug: string;
    name: string;
    kind: 'file' | 'dir';
    size: number;
    previewKind: PreviewKind;
    entries: Entry[];
    expiresAt: string;
    realtime?: RealtimeCursor;
}

function sortShareEntries(items: Entry[]): Entry[] {
    return [...items].sort((a, b) => {
        if (a.kind !== b.kind) {
            return a.kind === 'dir' ? -1 : 1;
        }
        return a.name.localeCompare(b.name, 'sv', { numeric: true, sensitivity: 'base' });
    });
}

function revokedMessage(reason: string): string {
    switch (reason) {
        case 'share_expired':
            return 'This link has expired.';
        case 'share_password_changed':
            return 'This link now requires a different password. Reload the page to enter it.';
        default:
            return 'This share link is no longer available.';
    }
}

export default function ShareView({ slug, name, kind, size, previewKind, entries, expiresAt, realtime }: Props) {
    const [liveSize, setLiveSize] = useState(size);
    const [liveEntries, setLiveEntries] = useState(entries);
    const [previewItem, setPreviewItem] = useState<Entry | null>(null);
    const [previewRevision, setPreviewRevision] = useState(0);
    const [notice, setNotice] = useState<string | null>(null);
    const [revokedReason, setRevokedReason] = useState<string | null>(null);

    useEffect(() => setLiveSize(size), [size]);
    useEffect(() => setLiveEntries(entries), [entries]);

    useShareRealtime(slug, {
        cursor: realtime,
        onMessage: (msg) => {
            if (msg.type !== 'share.entries') {
                return;
            }
            const { size: nextSize, upserts = [], removed = [], renames = [], summary } = msg.payload;
            if (typeof nextSize === 'number') {
                setLiveSize(nextSize);
                if (kind === 'file') {
                    setPreviewRevision((rev) => rev + 1);
                }
            }
            if (upserts.length > 0 || removed.length > 0) {
                const removedSet = new Set(removed);
                setLiveEntries((prev) => {
                    const kept = prev.filter((item) => !removedSet.has(item.path));
                    const byPath = new Map(kept.map((item) => [item.path, item]));
                    for (const entry of upserts) {
                        byPath.set(entry.path, entry);
                    }
                    return sortShareEntries(Array.from(byPath.values()));
                });

                const renameFromMap = new Map(renames.map((rn) => [rn.from, rn.to]));
                const upsertByPath = new Map(upserts.map((entry) => [entry.path, entry]));
                if (previewItem) {
                    const renamedTo = renameFromMap.get(previewItem.path);
                    if (renamedTo) {
                        const target = upsertByPath.get(renamedTo);
                        if (target) {
                            setPreviewItem(target);
                        } else {
                            const nextName = renamedTo.split('/').pop() ?? previewItem.name;
                            setPreviewItem({ ...previewItem, path: renamedTo, name: nextName });
                        }
                    } else if (removedSet.has(previewItem.path)) {
                        setPreviewItem(null);
                        setNotice(`${previewItem.name} was removed.`);
                        pushToast({ message: `${previewItem.name} was removed.` });
                    } else {
                        const updated = upsertByPath.get(previewItem.path);
                        if (updated) {
                            setPreviewItem(updated);
                            setPreviewRevision((rev) => rev + 1);
                        }
                    }
                }
            }

            const toastMsg = formatChangeSummaryToast(summary, name, false);
            if (toastMsg) {
                pushToast({
                    message: toastMsg,
                    scopeKey: `share:${slug}`,
                    count: summary?.count ?? 1,
                    action: summary?.action ?? 'changed',
                    folderName: name,
                });
            }
        },
        onResync: () => {
            router.reload({
                only: ['entries', 'size'],
                onSuccess: (page) => {
                    const nextProps = page.props as Partial<Props>;
                    if (typeof nextProps.size === 'number') {
                        setLiveSize(nextProps.size);
                        if (kind === 'file') {
                            setPreviewRevision((rev) => rev + 1);
                        }
                    }
                    if (Array.isArray(nextProps.entries)) {
                        setLiveEntries(nextProps.entries);
                        if (previewItem) {
                            const match = nextProps.entries.find((item) => item.path === previewItem.path);
                            if (!match) {
                                setPreviewItem(null);
                                setNotice(`${previewItem.name} was removed.`);
                                pushToast({ message: `${previewItem.name} was removed.` });
                            } else {
                                setPreviewItem(match);
                                setPreviewRevision((rev) => rev + 1);
                            }
                        }
                    }
                },
            });
        },
        onRevoked: (payload) => {
            setPreviewItem(null);
            setRevokedReason(payload.reason);
        },
    });

    const fileUrl = (action: 'download' | 'preview', relPath?: string) => {
        const base = `/s/${slug}/${action}`;
        const parts: string[] = [];
        if (relPath) {
            parts.push(`path=${encodeURIComponent(relPath)}`);
        }
        if (action === 'preview' && previewRevision > 0) {
            parts.push(`v=${previewRevision}`);
        }
        return parts.length > 0 ? `${base}?${parts.join('&')}` : base;
    };

    return (
        <PublicLayout>
            <div className="flex items-start justify-between gap-4 max-md:flex-col max-md:items-stretch">
                <div className="grid min-w-0 gap-1">
                    <h1 className="wrap-anywhere">{name}</h1>
                    <p className="flex flex-wrap gap-x-3.5 text-sm text-muted-foreground tabular-nums">
                        {kind === 'file' ? (
                            <span>{formatBytes(liveSize)}</span>
                        ) : (
                            liveEntries.length > 0 && (
                                <span>
                                    {liveEntries.length} {liveEntries.length === 1 ? 'item' : 'items'}
                                </span>
                            )
                        )}
                        {expiresAt && <span>Expires {formatDate(expiresAt)}</span>}
                    </p>
                </div>
                {!revokedReason && kind === 'file' && (
                    <Button asChild>
                        <a href={fileUrl('download')}>
                            <DownloadIcon aria-hidden="true" />
                            Download
                        </a>
                    </Button>
                )}
                {!revokedReason && kind === 'dir' && liveEntries.length > 0 && (
                    <Button asChild>
                        <a href={fileUrl('download')} title={`Download ${name} as one ZIP`}>
                            <DownloadIcon aria-hidden="true" />
                            Download all
                        </a>
                    </Button>
                )}
            </div>

            {revokedReason && (
                <Alert>
                    <p className="text-sm">{revokedMessage(revokedReason)}</p>
                </Alert>
            )}

            {notice && !revokedReason && (
                <Alert>
                    <p className="text-sm">{notice}</p>
                </Alert>
            )}

            {!revokedReason && kind === 'file' && previewKind && (
                <div className="flex items-center justify-center overflow-auto rounded-lg bg-muted p-2">
                    <FilePreview kind={previewKind} src={fileUrl('preview')} name={name} />
                </div>
            )}

            {!revokedReason && kind === 'dir' && liveEntries.length === 0 && (
                <EmptyState icon={FolderIcon} title="This folder is empty">
                    Nothing has been added yet. Try the link again later.
                </EmptyState>
            )}

            {!revokedReason && kind === 'dir' && liveEntries.length > 0 && (
                <Table>
                    <TableHeader className="max-md:hidden">
                        <TableRow>
                            <TableHead>Name</TableHead>
                            <TableHead data-numeric>Size</TableHead>
                            <TableHead>
                                <span className="sr-only">Actions</span>
                            </TableHead>
                        </TableRow>
                    </TableHeader>
                    <TableBody>
                        {liveEntries.map((item) => (
                            <TableRow
                                key={item.path}
                                onClick={item.kind === 'file' ? clickRowMain : undefined}
                                interactive={item.kind === 'file'}
                            >
                                <TableCell className="w-full max-w-0 max-md:first:after:left-15">
                                    {item.kind === 'file' ? (
                                        <button
                                            data-row-main
                                            type="button"
                                            className="flex min-h-12 w-full min-w-0 cursor-pointer items-center rounded-sm text-left md:min-h-8"
                                            onClick={() => setPreviewItem(item)}
                                        >
                                            <RowLabel
                                                icon={<EntryIcon name={item.name} kind="file" />}
                                                name={item.name}
                                            />
                                        </button>
                                    ) : (
                                        <RowLabel icon={<EntryIcon name={item.name} kind="dir" />} name={item.name} />
                                    )}
                                </TableCell>
                                <TableCell data-numeric>{item.kind === 'dir' ? '' : formatBytes(item.size)}</TableCell>
                                <TableCell className="w-0 text-right max-md:pl-0">
                                    <Button
                                        asChild
                                        variant="icon"
                                        className="text-muted-foreground hover:text-foreground max-md:-mr-3"
                                        aria-label={
                                            item.kind === 'dir'
                                                ? `Download ${item.name} as ZIP`
                                                : `Download ${item.name}`
                                        }
                                    >
                                        <a
                                            href={fileUrl('download', item.path)}
                                            title={item.kind === 'dir' ? `Download ${item.name} as ZIP` : undefined}
                                        >
                                            <DownloadIcon aria-hidden="true" />
                                        </a>
                                    </Button>
                                </TableCell>
                            </TableRow>
                        ))}
                    </TableBody>
                </Table>
            )}

            <FilePreviewDialog file={previewItem} href={fileUrl} onClose={() => setPreviewItem(null)} />
        </PublicLayout>
    );
}
