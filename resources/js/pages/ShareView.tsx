import { DownloadIcon, FolderIcon } from 'lucide-react';
import { useState } from 'react';

import { EmptyState } from '@/components/EmptyState';
import { EntryIcon } from '@/components/EntryIcon';
import { FilePreview, type PreviewKind } from '@/components/FilePreview';
import { FilePreviewDialog } from '@/components/FilePreviewDialog';
import { RowLabel } from '@/components/RowLabel';
import { Button } from '@/components/ui/button';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { PublicLayout } from '@/layouts/PublicLayout';
import { formatBytes, formatDate } from '@/lib/format';
import { clickRowMain } from '@/lib/rowClick';
import type { Entry } from '@/pages/Folder';

interface Props {
    slug: string;
    name: string;
    kind: 'file' | 'dir';
    size: number;
    previewKind: PreviewKind;
    entries: Entry[];
    expiresAt: string;
}

export default function ShareView({ slug, name, kind, size, previewKind, entries, expiresAt }: Props) {
    const [previewItem, setPreviewItem] = useState<Entry | null>(null);
    const fileUrl = (action: 'download' | 'preview', relPath?: string) => {
        const base = `/s/${slug}/${action}`;
        return relPath ? `${base}?path=${encodeURIComponent(relPath)}` : base;
    };

    return (
        <PublicLayout>
            <div className="flex items-start justify-between gap-4 max-md:flex-col max-md:items-stretch">
                <div className="grid min-w-0 gap-1">
                    <h1 className="wrap-anywhere">{name}</h1>
                    <p className="flex flex-wrap gap-x-3.5 text-sm text-muted-foreground tabular-nums">
                        {kind === 'file' ? (
                            <span>{formatBytes(size)}</span>
                        ) : (
                            entries.length > 0 && (
                                <span>
                                    {entries.length} {entries.length === 1 ? 'item' : 'items'}
                                </span>
                            )
                        )}
                        {expiresAt && <span>Expires {formatDate(expiresAt)}</span>}
                    </p>
                </div>
                {kind === 'file' && (
                    <Button asChild>
                        <a href={fileUrl('download')}>
                            <DownloadIcon aria-hidden="true" />
                            Download
                        </a>
                    </Button>
                )}
                {kind === 'dir' && entries.length > 0 && (
                    <Button asChild>
                        <a href={fileUrl('download')} title={`Download ${name} as one ZIP`}>
                            <DownloadIcon aria-hidden="true" />
                            Download all
                        </a>
                    </Button>
                )}
            </div>

            {kind === 'file' && previewKind && (
                <div className="flex items-center justify-center overflow-auto rounded-lg bg-muted p-2">
                    <FilePreview kind={previewKind} src={fileUrl('preview')} name={name} />
                </div>
            )}

            {kind === 'dir' && entries.length === 0 && (
                <EmptyState icon={FolderIcon} title="This folder is empty">
                    Nothing has been added yet. Try the link again later.
                </EmptyState>
            )}

            {kind === 'dir' && entries.length > 0 && (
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
                        {entries.map((item) => (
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
