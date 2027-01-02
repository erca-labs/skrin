import { Form, Link, router } from '@inertiajs/react';
import { FolderPlusIcon, LockIcon, PlusIcon, Trash2Icon, UsersIcon } from 'lucide-react';
import { useEffect, useState } from 'react';

import { EmptyState } from '@/components/EmptyState';
import { EntryIcon } from '@/components/EntryIcon';
import { PhoneAction } from '@/components/PhoneAction';
import { RowMenu } from '@/components/RowMenu';
import { StatusDot } from '@/components/StatusDot';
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
    DialogTrigger,
} from '@/components/ui/dialog';
import { DropdownMenuItem } from '@/components/ui/dropdown-menu';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { formatBytes } from '@/lib/format';
import { useRealtimeMessage, useRealtimeRevoked } from '@/lib/realtime';
import { clickRowMain } from '@/lib/rowClick';

interface FolderCard {
    id: number;
    name: string;
    kind: 'personal' | 'shared';
    role: 'viewer' | 'editor';
    /** Whether this person made the folder. Only they find it in their Trash. */
    mine: boolean;
    can_trash: boolean;
}

interface StorageSummary {
    total_bytes: number;
    disk_free_bytes?: number;
    disk_total_bytes?: number;
}

interface FolderStats {
    sizes: Record<string, number>;
    storage: StorageSummary;
    conflicts_count: number;
}

interface Props {
    user: {
        name: string;
        role: string;
    };
    folders: FolderCard[];
    engineRunning?: boolean;
    /** Missing until the server has counted the folders once. */
    stats?: FolderStats;
    notice?: string;
    /** Whether what the notice is about is in this person's Trash. */
    noticeInTrash?: boolean;
}

function accessLabel(folder: FolderCard): string {
    if (folder.kind === 'personal') {
        return 'Private';
    }

    return folder.role === 'editor' ? 'Shared' : 'Shared, view only';
}

function sortFolderCards(items: FolderCard[]): FolderCard[] {
    return [...items].sort((a, b) => {
        if (a.kind !== b.kind) {
            return a.kind === 'personal' ? -1 : 1;
        }
        return a.name.localeCompare(b.name, 'sv', { numeric: true, sensitivity: 'base' });
    });
}

export default function Home({ folders, engineRunning = false, stats, notice, noticeInTrash = false }: Props) {
    const [liveFolders, setLiveFolders] = useState(folders);
    const [liveStats, setLiveStats] = useState(stats);
    const [liveEngine, setLiveEngine] = useState(engineRunning);
    const [liveConflicts, setLiveConflicts] = useState(stats?.conflicts_count ?? 0);
    const [createOpen, setCreateOpen] = useState(false);
    const [trashFolder, setTrashFolder] = useState<FolderCard | null>(null);

    useEffect(() => setLiveFolders(folders), [folders]);
    useEffect(() => {
        setLiveStats(stats);
        setLiveConflicts(stats?.conflicts_count ?? 0);
    }, [stats]);
    useEffect(() => setLiveEngine(engineRunning), [engineRunning]);

    useRealtimeMessage((msg) => {
        if (msg.type === 'engine.status') {
            if (typeof msg.payload.engine_running === 'boolean') {
                setLiveEngine(msg.payload.engine_running);
            }
            if (typeof msg.payload.conflicts_count === 'number') {
                setLiveConflicts(msg.payload.conflicts_count);
            }
            return;
        }

        if (msg.type === 'conflicts.changed') {
            if (typeof msg.payload.total_conflicts === 'number') {
                setLiveConflicts(msg.payload.total_conflicts);
            }
            return;
        }

        if (msg.type === 'folders.changed') {
            const { action, folder, folder_id } = msg.payload;
            if (action === 'upsert' && folder) {
                const existed = liveFolders.some((item) => item.id === folder.id);
                setLiveFolders((prev) => {
                    const exists = prev.some((item) => item.id === folder.id);
                    const next = exists
                        ? prev.map((item) => (item.id === folder.id ? folder : item))
                        : [...prev, folder];
                    return sortFolderCards(next);
                });
                if (!existed) {
                    router.reload({ only: ['stats'] });
                }
            } else if (action === 'remove') {
                setLiveFolders((prev) => prev.filter((item) => item.id !== folder_id));
                setLiveStats((prev) => {
                    if (!prev) {
                        return prev;
                    }
                    const nextSizes = { ...prev.sizes };
                    delete nextSizes[String(folder_id)];
                    const total = Object.values(nextSizes).reduce((sum, n) => sum + n, 0);
                    return {
                        ...prev,
                        sizes: nextSizes,
                        storage: { ...prev.storage, total_bytes: total },
                    };
                });
                router.reload({ only: ['stats'] });
            }
            return;
        }

        if (msg.type === 'folder.entries' && typeof msg.payload.folder_bytes === 'number') {
            const folderId = String(msg.payload.folder_id);
            const nextBytes = msg.payload.folder_bytes;
            setLiveStats((prev) => {
                if (!prev) {
                    return prev;
                }
                const nextSizes = { ...prev.sizes, [folderId]: nextBytes };
                const total = Object.values(nextSizes).reduce((sum, n) => sum + n, 0);
                return {
                    ...prev,
                    sizes: nextSizes,
                    storage: { ...prev.storage, total_bytes: total },
                };
            });
        }
    });

    useRealtimeRevoked((payload) => {
        if (payload.scope === 'folder' && payload.folder_id !== undefined) {
            const removedId = payload.folder_id;
            setLiveFolders((prev) => prev.filter((item) => item.id !== removedId));
            setLiveStats((prev) => {
                if (!prev) {
                    return prev;
                }
                const nextSizes = { ...prev.sizes };
                delete nextSizes[String(removedId)];
                const total = Object.values(nextSizes).reduce((sum, n) => sum + n, 0);
                return {
                    ...prev,
                    sizes: nextSizes,
                    storage: { ...prev.storage, total_bytes: total },
                };
            });
            router.reload({ only: ['stats'] });
        }
    });

    const storage = liveStats?.storage;

    return (
        <>
            <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="grid gap-1 max-sm:w-full">
                    <h1>Folders</h1>
                    <div className="flex flex-wrap items-center gap-x-3.5 gap-y-0.5 text-sm text-muted-foreground">
                        <StatusDot
                            state={liveEngine ? 'synced' : 'offline'}
                            label={liveEngine ? 'Sync is on' : 'Sync is off'}
                        />
                        {storage ? (
                            <>
                                <span className="tabular-nums">{formatBytes(storage.total_bytes)} used</span>
                                {storage.disk_free_bytes ? (
                                    <span className="tabular-nums">
                                        {formatBytes(storage.disk_free_bytes)} free on server
                                    </span>
                                ) : null}
                            </>
                        ) : (
                            <span role="status">Adding up sizes…</span>
                        )}
                    </div>
                </div>
                <Dialog open={createOpen} onOpenChange={setCreateOpen}>
                    <DialogTrigger asChild>
                        <Button className="max-md:hidden">
                            <FolderPlusIcon aria-hidden="true" />
                            New folder
                        </Button>
                    </DialogTrigger>
                    <PhoneAction>
                        <Button variant="round" aria-label="New folder" onClick={() => setCreateOpen(true)}>
                            <PlusIcon aria-hidden="true" />
                        </Button>
                    </PhoneAction>
                    <DialogContent>
                        <DialogTitle>New folder</DialogTitle>
                        <DialogDescription>It can also sync with a folder on your Mac.</DialogDescription>
                        <Form
                            action="/folders"
                            method="post"
                            onSuccess={() => setCreateOpen(false)}
                            className="grid gap-4"
                        >
                            {({ errors, processing }) => (
                                <>
                                    <Field label="Folder name" error={errors.name}>
                                        {(control) => <Input name="name" placeholder="Desktop" required {...control} />}
                                    </Field>
                                    <Field label="Access" error={errors.kind}>
                                        {(control) => (
                                            <Select name="kind" defaultValue="personal" {...control}>
                                                <option value="personal">Private (only you)</option>
                                                <option value="shared">Shared (invite people inside)</option>
                                            </Select>
                                        )}
                                    </Field>
                                    <DialogFooter>
                                        <DialogClose asChild>
                                            <Button variant="outline">Cancel</Button>
                                        </DialogClose>
                                        <Button type="submit" disabled={processing}>
                                            Create folder
                                        </Button>
                                    </DialogFooter>
                                </>
                            )}
                        </Form>
                    </DialogContent>
                </Dialog>
            </div>

            {notice && (
                <Alert>
                    <p className="text-sm">{notice}</p>
                    {noticeInTrash && (
                        <Button asChild variant="link">
                            <Link href="/trash">Open Trash</Link>
                        </Button>
                    )}
                </Alert>
            )}

            {liveConflicts > 0 && (
                <Alert>
                    <p className="text-sm font-medium">
                        {liveConflicts === 1 ? '1 file has two versions.' : `${liveConflicts} files have two versions.`}
                    </p>
                    <Button asChild variant="link">
                        <Link href="/conflicts">Choose which to keep</Link>
                    </Button>
                </Alert>
            )}

            {liveFolders.length === 0 ? (
                <EmptyState icon={FolderPlusIcon} title="No folders yet">
                    Create one to start adding files.
                </EmptyState>
            ) : (
                <Table>
                    <TableHeader className="max-sm:hidden">
                        <TableRow>
                            <TableHead>Name</TableHead>
                            <TableHead>Access</TableHead>
                            <TableHead data-numeric>Size</TableHead>
                            <TableHead>
                                <span className="sr-only">Actions</span>
                            </TableHead>
                        </TableRow>
                    </TableHeader>
                    <TableBody>
                        {liveFolders.map((folder) => {
                            const size = liveStats?.sizes[folder.id];

                            return (
                                <TableRow key={folder.id} onClick={clickRowMain} interactive>
                                    <TableCell className="w-full max-w-0 font-medium max-md:first:after:left-15">
                                        <Link
                                            href={`/folders/${folder.id}`}
                                            data-row-main
                                            className="flex min-h-12 min-w-0 items-center gap-3 rounded-sm md:min-h-8"
                                        >
                                            <EntryIcon name={folder.name} kind="dir" />
                                            <span className="grid min-w-0 gap-0.5">
                                                <span className="truncate">{folder.name}</span>
                                                <span className="text-code font-normal text-muted-foreground tabular-nums sm:hidden">
                                                    {accessLabel(folder)}
                                                </span>
                                            </span>
                                        </Link>
                                    </TableCell>
                                    <TableCell className="text-sm whitespace-nowrap text-muted-foreground max-sm:hidden">
                                        <span className="inline-flex items-center gap-1.5">
                                            {folder.kind === 'personal' ? (
                                                <LockIcon aria-hidden="true" className="size-3.5" />
                                            ) : (
                                                <UsersIcon aria-hidden="true" className="size-3.5" />
                                            )}
                                            {accessLabel(folder)}
                                        </span>
                                    </TableCell>
                                    <TableCell data-numeric>{size === undefined ? '—' : formatBytes(size)}</TableCell>
                                    <TableCell className="w-0 text-right max-md:pl-0">
                                        {folder.can_trash && (
                                            <RowMenu name={folder.name} className="max-md:-mr-3">
                                                <DropdownMenuItem onSelect={() => setTrashFolder(folder)}>
                                                    <Trash2Icon aria-hidden="true" />
                                                    Move to Trash…
                                                </DropdownMenuItem>
                                            </RowMenu>
                                        )}
                                    </TableCell>
                                </TableRow>
                            );
                        })}
                    </TableBody>
                </Table>
            )}

            <Dialog open={trashFolder !== null} onOpenChange={(open) => !open && setTrashFolder(null)}>
                <DialogContent>
                    {trashFolder && (
                        <>
                            <DialogTitle>Move {trashFolder.name} to Trash?</DialogTitle>
                            <DialogDescription>
                                {trashFolder.mine
                                    ? 'You can restore it for 30 days, and then it is deleted for good.'
                                    : 'Only the person who made it can restore it. After 30 days it is deleted for good.'}
                            </DialogDescription>
                            <ul className="grid list-disc gap-1.5 pl-5 text-sm">
                                {trashFolder.kind === 'shared' && <li>Nobody in it can open it any more.</li>}
                                <li>Links to anything in it stop working.</li>
                                <li>Macs stop syncing it, and keep their own copy.</li>
                            </ul>
                            <DialogFooter>
                                <DialogClose asChild>
                                    <Button variant="outline">Cancel</Button>
                                </DialogClose>
                                <Form
                                    action={`/folders/${trashFolder.id}`}
                                    method="delete"
                                    onSuccess={() => setTrashFolder(null)}
                                    className="grid"
                                >
                                    {({ processing }) => (
                                        <Button type="submit" disabled={processing}>
                                            Move to Trash
                                        </Button>
                                    )}
                                </Form>
                            </DialogFooter>
                        </>
                    )}
                </DialogContent>
            </Dialog>
        </>
    );
}

Home.layout = appLayout('files');
