import { router } from '@inertiajs/react';
import { CopyIcon, Link2OffIcon, LinkIcon, LockIcon } from 'lucide-react';
import { useEffect, useState } from 'react';

import { EmptyState } from '@/components/EmptyState';
import { EntryIcon } from '@/components/EntryIcon';
import { OneTimeLink } from '@/components/OneTimeLink';
import { RowLabel } from '@/components/RowLabel';
import { RowMenu } from '@/components/RowMenu';
import { appLayout } from '@/layouts/AppLayout';
import { Button } from '@/components/ui/button';
import { DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator } from '@/components/ui/dropdown-menu';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { copyText } from '@/lib/clipboard';
import { formatBytes, formatDate, formatLocation } from '@/lib/format';
import { type RealtimeCursor, useRealtimeMessage } from '@/lib/realtime';

interface ShareViewItem {
    id: number;
    folder_id: number;
    folder_name: string;
    path: string;
    name: string;
    kind: 'file' | 'dir';
    mode: 'view' | 'drop';
    url: string;
    has_password: boolean;
    expires_at: string;
    download_count: number;
    upload_count: number;
    max_bytes?: number;
    uploaded_bytes?: number;
}

const typeLabel = { view: 'View link', drop: 'Drop link' } as const;

/** How often a link has been used. */
function formatUses(share: ShareViewItem): string {
    const [count, noun] = share.mode === 'drop' ? [share.upload_count, 'upload'] : [share.download_count, 'download'];

    return `${count.toLocaleString('en')} ${count === 1 ? noun : `${noun}s`}`;
}

/** How much of its size limit a drop link has used. */
function formatLimit(share: ShareViewItem): string | undefined {
    return share.mode === 'drop' && share.max_bytes
        ? `${formatBytes(share.uploaded_bytes ?? 0)} of ${formatBytes(share.max_bytes)}`
        : undefined;
}

interface Props {
    user: {
        name: string;
        role: string;
    };
    shares: ShareViewItem[];
    newShareUrl?: string;
    publicShares: boolean;
    realtime?: RealtimeCursor;
}

export default function Shares({ shares, newShareUrl, publicShares, realtime }: Props) {
    const [liveShares, setLiveShares] = useState(shares);
    const [copiedId, setCopiedId] = useState<number | null>(null);

    useEffect(() => setLiveShares(shares), [shares]);

    useRealtimeMessage(
        (msg) => {
            if (msg.type !== 'shares.changed') {
                return;
            }
            const { upserts = [], removed_ids: removedIds = [] } = msg.payload;
            if (upserts.length === 0 && removedIds.length === 0) {
                return;
            }
            const removedSet = new Set(removedIds);
            setLiveShares((prev) => {
                const kept = prev.filter((item) => !removedSet.has(item.id));
                const byId = new Map(kept.map((item) => [item.id, item]));
                for (const item of upserts) {
                    byId.set(item.id, item);
                }
                return Array.from(byId.values()).sort((a, b) => b.id - a.id);
            });
        },
        {
            cursor: realtime,
            types: ['shares.changed'],
            reloadOnly: ['shares'],
        },
    );

    async function copy(share: ShareViewItem) {
        setCopiedId((await copyText(`${window.location.origin}${share.url}`)) ? share.id : null);
    }

    return (
        <>
            <div className="grid gap-1">
                <h1>Shares</h1>
                {!publicShares && (
                    <p className="text-sm text-muted-foreground">
                        Links work only on your home network or Tailscale until the server can be reached from outside.
                    </p>
                )}
            </div>

            {newShareUrl && <OneTimeLink title="Share link created" href={newShareUrl} />}

            {liveShares.length === 0 ? (
                <EmptyState icon={LinkIcon} title="No active share links">
                    Open a folder and press Share, or use the ··· menu on a file.
                </EmptyState>
            ) : (
                <Table>
                    <TableHeader className="max-md:hidden">
                        <TableRow>
                            <TableHead>Name</TableHead>
                            <TableHead className="max-lg:hidden">From</TableHead>
                            <TableHead className="max-lg:hidden">Type</TableHead>
                            <TableHead>Expires</TableHead>
                            <TableHead data-numeric>Used</TableHead>
                            <TableHead>
                                <span className="sr-only">Actions</span>
                            </TableHead>
                        </TableRow>
                    </TableHeader>
                    <TableBody>
                        {liveShares.map((share) => {
                            const copied = copiedId === share.id;
                            const limit = formatLimit(share);
                            const location = share.path ? formatLocation(share.folder_name, share.path) : 'Folders';

                            return (
                                <TableRow key={share.id}>
                                    <TableCell className="w-full max-w-0 max-md:first:after:left-15">
                                        <RowLabel
                                            icon={<EntryIcon name={share.name} kind={share.kind} />}
                                            name={share.name}
                                            tag={
                                                share.has_password && (
                                                    <LockIcon
                                                        aria-label="Password protected"
                                                        className="size-3.5 shrink-0 text-muted-foreground"
                                                    />
                                                )
                                            }
                                            factsClassName="md:hidden"
                                        >
                                            <span role="status">
                                                {copied
                                                    ? 'Link copied'
                                                    : share.expires_at
                                                      ? `Expires ${formatDate(share.expires_at)}`
                                                      : 'Never expires'}
                                            </span>
                                            {limit && <span>{limit}</span>}
                                        </RowLabel>
                                    </TableCell>
                                    <TableCell
                                        title={location}
                                        className="max-w-48 truncate text-sm text-muted-foreground max-lg:hidden"
                                    >
                                        {location}
                                    </TableCell>
                                    <TableCell className="text-sm whitespace-nowrap text-muted-foreground max-lg:hidden">
                                        {typeLabel[share.mode]}
                                    </TableCell>
                                    <TableCell className="text-sm whitespace-nowrap text-muted-foreground max-md:hidden">
                                        {share.expires_at ? formatDate(share.expires_at) : 'Never'}
                                    </TableCell>
                                    <TableCell data-numeric>
                                        <span className="flex justify-end gap-3.5">
                                            {limit && <span className="max-xl:hidden">{limit}</span>}
                                            <span>{formatUses(share)}</span>
                                        </span>
                                    </TableCell>
                                    <TableCell className="w-0 max-md:pl-0">
                                        <span className="flex items-center justify-end gap-3">
                                            <Button
                                                variant="link"
                                                className="min-w-16 justify-end max-md:hidden"
                                                aria-label={copied ? undefined : `Copy link to ${share.name}`}
                                                onClick={() => void copy(share)}
                                            >
                                                {copied ? 'Copied' : 'Copy link'}
                                            </Button>
                                            <RowMenu name={share.name} className="max-md:-mr-3">
                                                {/* What has a column of its own on a wide screen. */}
                                                <DropdownMenuLabel className="lg:hidden">
                                                    {typeLabel[share.mode]} from {location}
                                                    {limit && <span className="block max-md:hidden">{limit}</span>}
                                                </DropdownMenuLabel>
                                                <DropdownMenuItem
                                                    className="md:hidden"
                                                    onSelect={() => void copy(share)}
                                                >
                                                    <CopyIcon aria-hidden="true" />
                                                    Copy link
                                                </DropdownMenuItem>
                                                <DropdownMenuSeparator className="md:hidden" />
                                                <DropdownMenuItem onSelect={() => router.delete(`/shares/${share.id}`)}>
                                                    <Link2OffIcon aria-hidden="true" />
                                                    Stop sharing
                                                </DropdownMenuItem>
                                            </RowMenu>
                                        </span>
                                    </TableCell>
                                </TableRow>
                            );
                        })}
                    </TableBody>
                </Table>
            )}
        </>
    );
}

Shares.layout = appLayout('shares');
