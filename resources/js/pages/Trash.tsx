import { Form, Link, router } from '@inertiajs/react';
import { HistoryIcon, Trash2Icon } from 'lucide-react';
import { useState } from 'react';

import { EmptyState } from '@/components/EmptyState';
import { EntryIcon } from '@/components/EntryIcon';
import { RestoreActions } from '@/components/RestoreActions';
import { RowLabel } from '@/components/RowLabel';
import { appLayout } from '@/layouts/AppLayout';
import { Alert } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import {
    Dialog,
    DialogClose,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogTitle,
} from '@/components/ui/dialog';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { formatBytes, formatDate, formatLocation } from '@/lib/format';

interface TrashEntry {
    id: number;
    folder_id: number;
    folder_name: string;
    name: string;
    original_path: string;
    kind: 'file' | 'dir';
    size: number;
    deleted_at: string;
}

interface TrashFolderEntry {
    id: number;
    name: string;
    kind: 'personal' | 'shared';
    deleted_at: string;
}

interface Props {
    user: {
        name: string;
        role: string;
    };
    items: TrashEntry[];
    deletedFolders?: TrashFolderEntry[];
    /** Missing until the server has counted the deleted folders once. */
    sizes?: { total: number; folders: Record<string, number> };
    notice?: string;
}

export default function Trash({ items, deletedFolders = [], sizes, notice }: Props) {
    const totalBytes = sizes?.total ?? 0;
    const [confirmDelete, setConfirmDelete] = useState<TrashEntry | null>(null);
    const [confirmDeleteFolder, setConfirmDeleteFolder] = useState<TrashFolderEntry | null>(null);

    return (
        <>
            <div className="grid gap-1">
                <div className="flex items-center justify-between gap-3">
                    <h1>Trash</h1>
                    <Button asChild variant="outline" className="-my-1">
                        <Link href="/history">
                            <HistoryIcon aria-hidden="true" />
                            Version history
                        </Link>
                    </Button>
                </div>
                <p className="text-sm text-muted-foreground">
                    Deleted for good after 30 days.
                    {totalBytes > 0 && <span className="tabular-nums"> {formatBytes(totalBytes)} in Trash now.</span>}
                </p>
            </div>

            {notice && (
                <Alert>
                    <p className="text-sm">{notice}</p>
                </Alert>
            )}

            {deletedFolders.length > 0 && (
                <section className="grid gap-3">
                    <h2>Top-level folders</h2>
                    <Table className="lg:table-fixed">
                        <TableHeader className="max-md:hidden">
                            <TableRow>
                                <TableHead>Name</TableHead>
                                <TableHead className="max-lg:hidden">Access</TableHead>
                                <TableHead className="lg:w-32">Deleted</TableHead>
                                <TableHead data-numeric className="lg:w-24">
                                    Size
                                </TableHead>
                                <TableHead className="lg:w-36">
                                    <span className="sr-only">Actions</span>
                                </TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {deletedFolders.map((folder) => {
                                const size = sizes?.folders[folder.id];

                                return (
                                    <TableRow key={folder.id}>
                                        <TableCell className="w-full max-w-0 max-md:first:after:left-15">
                                            <RowLabel
                                                icon={<EntryIcon name={folder.name} kind="dir" />}
                                                name={folder.name}
                                                factsClassName="lg:hidden"
                                            >
                                                <span className="md:hidden">{formatDate(folder.deleted_at)}</span>
                                                <span>{folder.kind === 'shared' ? 'Shared' : 'Private'}</span>
                                            </RowLabel>
                                        </TableCell>
                                        <TableCell className="text-sm text-muted-foreground max-lg:hidden">
                                            {folder.kind === 'shared' ? 'Shared' : 'Private'}
                                        </TableCell>
                                        <TableCell className="text-sm whitespace-nowrap text-muted-foreground tabular-nums max-md:hidden">
                                            {formatDate(folder.deleted_at)}
                                        </TableCell>
                                        <TableCell data-numeric>
                                            {size === undefined ? '—' : formatBytes(size)}
                                        </TableCell>
                                        <TableCell className="w-0 max-md:pl-0">
                                            <RestoreActions
                                                name={folder.name}
                                                onRestore={() => router.post(`/trash/folders/${folder.id}/restore`)}
                                                onDelete={() => setConfirmDeleteFolder(folder)}
                                            />
                                        </TableCell>
                                    </TableRow>
                                );
                            })}
                        </TableBody>
                    </Table>
                </section>
            )}

            {items.length === 0 && deletedFolders.length === 0 ? (
                <EmptyState icon={Trash2Icon} title="Trash is empty">
                    Anything you move to Trash shows up here.
                </EmptyState>
            ) : items.length === 0 ? null : (
                <section className="grid gap-3">
                    {deletedFolders.length > 0 && <h2>Inside your folders</h2>}
                    <Table className="lg:table-fixed">
                        <TableHeader className="max-md:hidden">
                            <TableRow>
                                <TableHead>Name</TableHead>
                                <TableHead className="max-lg:hidden">From</TableHead>
                                <TableHead className="lg:w-32">Deleted</TableHead>
                                <TableHead data-numeric className="lg:w-24">
                                    Size
                                </TableHead>
                                <TableHead className="lg:w-36">
                                    <span className="sr-only">Actions</span>
                                </TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {items.map((item) => (
                                <TableRow key={item.id}>
                                    <TableCell className="w-full max-w-0 max-md:first:after:left-15">
                                        <RowLabel
                                            icon={<EntryIcon name={item.name} kind={item.kind} />}
                                            name={item.name}
                                            factsClassName="flex-nowrap lg:hidden"
                                        >
                                            <span className="shrink-0 md:hidden">{formatDate(item.deleted_at)}</span>
                                            <span>{formatLocation(item.folder_name, item.original_path)}</span>
                                        </RowLabel>
                                    </TableCell>
                                    <TableCell
                                        title={formatLocation(item.folder_name, item.original_path)}
                                        className="truncate text-sm text-muted-foreground max-lg:hidden"
                                    >
                                        {formatLocation(item.folder_name, item.original_path)}
                                    </TableCell>
                                    <TableCell className="text-sm whitespace-nowrap text-muted-foreground max-md:hidden">
                                        {formatDate(item.deleted_at)}
                                    </TableCell>
                                    <TableCell data-numeric>{formatBytes(item.size)}</TableCell>
                                    <TableCell className="w-0 max-md:pl-0">
                                        <RestoreActions
                                            name={item.name}
                                            onRestore={() => router.post(`/trash/${item.id}/restore`)}
                                            onDelete={() => setConfirmDelete(item)}
                                        />
                                    </TableCell>
                                </TableRow>
                            ))}
                        </TableBody>
                    </Table>
                </section>
            )}

            <Dialog open={confirmDelete !== null} onOpenChange={(open) => !open && setConfirmDelete(null)}>
                <DialogContent>
                    {confirmDelete && (
                        <>
                            <DialogTitle>Delete {confirmDelete.name} permanently?</DialogTitle>
                            <DialogDescription>
                                It is removed from the server and can't be brought back.
                            </DialogDescription>
                            <DialogFooter>
                                <DialogClose asChild>
                                    <Button variant="outline">Cancel</Button>
                                </DialogClose>
                                <Form
                                    action={`/trash/${confirmDelete.id}`}
                                    method="delete"
                                    onSuccess={() => setConfirmDelete(null)}
                                    className="grid"
                                >
                                    <Button type="submit">Delete permanently</Button>
                                </Form>
                            </DialogFooter>
                        </>
                    )}
                </DialogContent>
            </Dialog>
            <Dialog open={confirmDeleteFolder !== null} onOpenChange={(open) => !open && setConfirmDeleteFolder(null)}>
                <DialogContent>
                    {confirmDeleteFolder && (
                        <>
                            <DialogTitle>Delete folder {confirmDeleteFolder.name} permanently?</DialogTitle>
                            <DialogDescription>
                                The folder and everything in it is removed from the server and can't be brought back.
                            </DialogDescription>
                            <DialogFooter>
                                <DialogClose asChild>
                                    <Button variant="outline">Cancel</Button>
                                </DialogClose>
                                <Form
                                    action={`/trash/folders/${confirmDeleteFolder.id}`}
                                    method="delete"
                                    onSuccess={() => setConfirmDeleteFolder(null)}
                                    className="grid"
                                >
                                    <Button type="submit">Delete permanently</Button>
                                </Form>
                            </DialogFooter>
                        </>
                    )}
                </DialogContent>
            </Dialog>
        </>
    );
}

Trash.layout = appLayout('trash');
