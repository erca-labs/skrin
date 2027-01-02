import { Form, Link, router, useRemember } from '@inertiajs/react';
import {
    CircleCheckIcon,
    DownloadIcon,
    EllipsisIcon,
    EyeIcon,
    FolderIcon,
    FolderInputIcon,
    LinkIcon,
    LockIcon,
    PencilIcon,
    Trash2Icon,
    UploadIcon,
    UsersIcon,
    XIcon,
} from 'lucide-react';
import {
    type DragEvent,
    type KeyboardEvent,
    type MouseEvent,
    type PointerEvent,
    type ReactNode,
    useEffect,
    useRef,
    useState,
} from 'react';

import { ActionResult, type FailedItem } from '@/components/ActionResult';
import { Breadcrumbs } from '@/components/Breadcrumbs';
import { EmptyState } from '@/components/EmptyState';
import { EntryIcon } from '@/components/EntryIcon';
import { FilePanel, FileSheet } from '@/components/FilePanel';
import type { PreviewKind } from '@/components/FilePreview';
import { FilePreviewDialog } from '@/components/FilePreviewDialog';
import { FolderMenu, type ViewMode, ZipHint } from '@/components/FolderMenu';
import { FolderPicker } from '@/components/FolderPicker';
import { OneTimeLink } from '@/components/OneTimeLink';
import { PasswordInput } from '@/components/PasswordInput';
import { PhoneBar } from '@/components/PhoneBar';
import { RowMenu } from '@/components/RowMenu';
import { SearchField } from '@/components/SearchField';
import { SelectionBar } from '@/components/SelectionBar';
import { SortableHead } from '@/components/SortableHead';
import { UploadButton } from '@/components/UploadButton';
import { UploadQueue } from '@/components/UploadQueue';
import { appLayout } from '@/layouts/AppLayout';
import { Alert } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import {
    Dialog,
    DialogClose,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogTitle,
} from '@/components/ui/dialog';
import { DropdownMenuItem, DropdownMenuSeparator } from '@/components/ui/dropdown-menu';
import { Field, FieldError } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { downloadSelection } from '@/lib/downloadSelection';
import { formatBytes, formatUpdated } from '@/lib/format';
import { useMediaQuery } from '@/lib/mediaQuery';
import { useCloseOnBack } from '@/lib/navigation';
import {
    appRealtime,
    type FolderEntriesPayload,
    type RealtimeCursor,
    type RenameDelta,
    useRealtimeMessage,
    useRealtimeRevoked,
} from '@/lib/realtime';
import { clickRowMain } from '@/lib/rowClick';
import { useSelection } from '@/lib/selection';
import { savedSorting, saveSorting, sortItems, type Sorting } from '@/lib/sorting';
import { pushToast } from '@/lib/toast';
import { type PickedFile, readDropped, takeDropped } from '@/lib/pickedFiles';
import { folderRequests, folderUploadQueue, useRefreshAfterUploads, useUploadItems } from '@/lib/uploadQueue';
import { cn } from '@/lib/utils';

export interface Entry {
    name: string;
    path: string;
    kind: 'file' | 'dir';
    size: number;
    modified_at: string;
    preview_kind: PreviewKind;
}

interface Crumb {
    name: string;
    path: string;
}

interface FolderMemberItem {
    user_id: number;
    name: string;
    email: string;
    role: string;
}

interface UserOption {
    id: number;
    name: string;
}

interface PendingInviteItem {
    id: number;
    email: string;
    folder_role?: string;
}

interface Props {
    user: {
        id?: number;
        name: string;
        role: string;
    };
    folder: {
        id: number;
        name: string;
        kind: 'personal' | 'shared';
    };
    role: 'viewer' | 'editor';
    currentPath: string;
    breadcrumbs: Crumb[];
    entries: Entry[];
    /** Missing until the server has counted the folder once. Directories are keyed by path. */
    sizes?: { total: number; dirs: Record<string, number> };
    notice?: string;
    publicShares?: boolean;
    canManageMembers?: boolean;
    members?: FolderMemberItem[] | null;
    allUsers?: UserOption[] | null;
    pendingInvites?: PendingInviteItem[] | null;
    inviteUrl?: string;
    realtime?: RealtimeCursor;
}

/** What the server flashes after moving or trashing several items, or says when it sent no download. */
interface BulkResult {
    action: 'move' | 'trash' | 'download';
    message: string;
    done: number;
    failed: FailedItem[];
}

/** The server takes this many items in one go. */
const maxSelected = 500;

function isBulkResult(value: unknown): value is BulkResult {
    return typeof value === 'object' && value !== null && 'message' in value && 'failed' in value;
}

/** Matches how the server reads a destination path. */
function parentDir(path: string): string {
    return path.split('/').slice(0, -1).join('/');
}

function remapPathByRenames(targetPath: string, renames: RenameDelta[]): string | null {
    let current = targetPath;
    let changed = false;
    for (const rn of renames) {
        if (current === rn.from) {
            current = rn.to;
            changed = true;
        } else if (current.startsWith(`${rn.from}/`)) {
            current = `${rn.to}${current.slice(rn.from.length)}`;
            changed = true;
        }
    }
    return changed ? current : null;
}

function isPathOrAncestorRemoved(targetPath: string, removed: string[]): boolean {
    return removed.some((p) => targetPath === p || targetPath.startsWith(`${p}/`));
}

function sortEntriesByName(items: Entry[]): Entry[] {
    return items.sort((a, b) => {
        if (a.kind !== b.kind) {
            return a.kind === 'dir' ? -1 : 1;
        }
        return a.name.localeCompare(b.name, 'sv', { numeric: true, sensitivity: 'base' });
    });
}

function applyEntriesDelta(current: Entry[], currentPath: string, payload: FolderEntriesPayload): Entry[] {
    const upserts = (payload.upserts ?? []).filter((entry) => parentDir(entry.path) === currentPath);
    const removed = (payload.removed ?? []).filter((p) => parentDir(p) === currentPath);
    if (upserts.length === 0 && removed.length === 0) {
        return current;
    }
    const removedSet = new Set(removed);
    const kept = current.filter((item) => !removedSet.has(item.path));
    const byPath = new Map(kept.map((item) => [item.path, item]));
    for (const entry of upserts) {
        byPath.set(entry.path, entry);
    }
    return sortEntriesByName(Array.from(byPath.values()));
}

function applySizesDelta(
    current: { total: number; dirs: Record<string, number> } | undefined,
    currentPath: string,
    payload: FolderEntriesPayload,
): { total: number; dirs: Record<string, number> } | undefined {
    const dirSizes = payload.dir_sizes;
    if (!dirSizes) {
        return current;
    }
    const nextTotal = currentPath in dirSizes ? dirSizes[currentPath] : current?.total;
    if (nextTotal === undefined) {
        return current;
    }
    const nextDirs = { ...current?.dirs };
    for (const p of payload.removed ?? []) {
        if (parentDir(p) === currentPath) {
            delete nextDirs[p];
        }
    }
    for (const [dirPath, bytes] of Object.entries(dirSizes)) {
        if (dirPath !== '' && parentDir(dirPath) === currentPath) {
            nextDirs[dirPath] = bytes;
        }
    }
    return { total: nextTotal, dirs: nextDirs };
}

/** True when a keyboard shortcut should leave the key to a text field or an open dialog. */
function typingOrInDialog(target: EventTarget | null): boolean {
    if (!(target instanceof HTMLElement)) {
        return false;
    }
    if (target.closest('[role="dialog"], [role="alertdialog"]')) {
        return true;
    }

    return (
        target.isContentEditable ||
        target instanceof HTMLTextAreaElement ||
        (target instanceof HTMLInputElement && target.type !== 'checkbox')
    );
}

const rowMainClasses =
    'flex min-h-12 min-w-0 items-center gap-3 rounded-sm md:min-h-8 pointer-coarse:select-none pointer-coarse:[-webkit-touch-callout:none]';

function savedView(): ViewMode {
    return window.localStorage.getItem('skrin.view') === 'grid' ? 'grid' : 'list';
}

function folderHref(folderId: number, relPath: string): string {
    return relPath ? `/folders/${folderId}?path=${encodeURIComponent(relPath)}` : `/folders/${folderId}`;
}

function fileHref(folderId: number, action: 'download' | 'preview' | 'thumb', relPath: string): string {
    return `/folders/${folderId}/${action}?path=${encodeURIComponent(relPath)}`;
}

interface EntryMenuProps {
    item: Entry;
    downloadHref: string;
    onPreview: () => void;
    onSelect: () => void;
    onShare: () => void;
    /** What only editors may do, as EditItems. */
    edit?: ReactNode;
    className?: string;
}

function EntryMenu({ item, downloadHref, onPreview, onSelect, onShare, edit, className }: EntryMenuProps) {
    return (
        <RowMenu name={item.name} className={className}>
            {item.preview_kind && (
                <DropdownMenuItem onSelect={onPreview}>
                    <EyeIcon aria-hidden="true" />
                    Preview
                </DropdownMenuItem>
            )}
            <DropdownMenuItem asChild>
                <a href={downloadHref}>
                    <DownloadIcon aria-hidden="true" />
                    Download
                    {item.kind === 'dir' && <ZipHint />}
                </a>
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={onShare}>
                <LinkIcon aria-hidden="true" />
                Share link
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={onSelect}>
                <CircleCheckIcon aria-hidden="true" />
                Select
            </DropdownMenuItem>
            {edit}
        </RowMenu>
    );
}

interface EditItemsProps {
    onRename: () => void;
    onMove: () => void;
    onTrash: () => void;
}

function EditItems({ onRename, onMove, onTrash }: EditItemsProps) {
    return (
        <>
            <DropdownMenuItem onSelect={onRename}>
                <PencilIcon aria-hidden="true" />
                Rename
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={onMove}>
                <FolderInputIcon aria-hidden="true" />
                Move
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem onSelect={onTrash}>
                <Trash2Icon aria-hidden="true" />
                Move to Trash
            </DropdownMenuItem>
        </>
    );
}

export default function Folder({
    user,
    folder,
    role,
    currentPath,
    breadcrumbs,
    entries,
    sizes,
    notice,
    publicShares = false,
    canManageMembers = false,
    members = null,
    allUsers = null,
    pendingInvites = null,
    inviteUrl,
    realtime,
}: Props) {
    const [liveRole, setLiveRole] = useState(role);
    const [liveEntries, setLiveEntries] = useState(entries);
    const [liveSizes, setLiveSizes] = useState(sizes);
    const [previewNotice, setPreviewNotice] = useState<string | null>(null);
    const [previewRevision, setPreviewRevision] = useState(0);
    const reloadingRef = useRef(false);
    const pendingReloadCountRef = useRef(0);
    const pendingDeltasRef = useRef<{ seq?: number; payload: FolderEntriesPayload }[]>([]);
    const canEdit = liveRole === 'editor';
    const [view, setView] = useState<ViewMode>(savedView);
    const [sorting, setSorting] = useState<Sorting>(savedSorting);
    // Kept with this page in the browser's history, so the search is still there after opening a match and going back.
    const [filter, setFilter] = useRemember('', `search:${folder.id}:${currentPath}`);
    const [searchResults, setSearchResults] = useState<Entry[] | null>(null);
    const [searching, setSearching] = useState(false);
    const [searchFailed, setSearchFailed] = useState(false);
    const [newFolderOpen, setNewFolderOpen] = useState(false);
    const [peopleOpen, setPeopleOpen] = useState(false);
    const [openFile, setOpenFile] = useState<{ path: string; byKeyboard: boolean } | null>(null);
    const [previewItem, setPreviewItem] = useState<Entry | null>(null);
    const [renameItem, setRenameItem] = useState<{ name: string; path: string } | null>(null);
    const newNameRef = useRef<HTMLInputElement>(null);
    const [moveTargets, setMoveTargets] = useState<{
        items: Entry[];
        several: boolean;
    } | null>(null);
    const [moveDir, setMoveDir] = useState('');
    const selection = useSelection();
    const { selected } = selection;
    const [selecting, setSelecting] = useState(false);
    const [busy, setBusy] = useState(false);
    const [downloading, setDownloading] = useState(false);
    const [result, setResult] = useState<BulkResult | null>(null);
    const [searchVersion, setSearchVersion] = useState(0);
    const shiftRef = useRef(false);
    const pressRef = useRef<{
        timer: number;
        x: number;
        y: number;
        fired: boolean;
    } | null>(null);
    const [shareTarget, setShareTarget] = useState<{
        path: string;
        name: string;
        kind: 'file' | 'dir';
    } | null>(null);
    const [shareMode, setShareMode] = useState<'view' | 'drop'>('view');
    const uploads = useUploadItems(folderUploadQueue);
    // The open file is shown beside the list, or over it where there is no room.
    const hasRoom = useMediaQuery('(min-width: 64rem)');
    const restoredRef = useRef(false);
    const [dragging, setDragging] = useState(false);
    const dragDepthRef = useRef(0);

    useEffect(() => setLiveRole(role), [role]);
    useEffect(() => {
        let nextEntries = entries;
        let nextSizes = sizes;
        let nextRole: 'viewer' | 'editor' | null = null;
        const appliedSeqs = new Set<number>();

        const missed = appRealtime.getMissedMessages(realtime);
        if (missed.needsResync) {
            router.reload({ only: ['entries', 'sizes', 'realtime'] });
        } else {
            for (const msg of missed.messages) {
                if (msg.type === 'folder.entries' && msg.payload.folder_id === folder.id) {
                    nextEntries = applyEntriesDelta(nextEntries, currentPath, msg.payload);
                    nextSizes = applySizesDelta(nextSizes, currentPath, msg.payload);
                    if (typeof msg.seq === 'number') {
                        appliedSeqs.add(msg.seq);
                    }
                } else if (
                    msg.type === 'folders.changed' &&
                    msg.payload.folder_id === folder.id &&
                    msg.payload.action === 'upsert' &&
                    msg.payload.folder
                ) {
                    nextRole = msg.payload.folder.role;
                }
            }
        }

        if (pendingDeltasRef.current.length > 0) {
            for (const item of pendingDeltasRef.current) {
                if (item.seq !== undefined && appliedSeqs.has(item.seq)) {
                    continue;
                }
                if (item.payload.folder_id === folder.id) {
                    nextEntries = applyEntriesDelta(nextEntries, currentPath, item.payload);
                    nextSizes = applySizesDelta(nextSizes, currentPath, item.payload);
                }
            }
            pendingDeltasRef.current = [];
        }

        setLiveEntries(nextEntries);
        setLiveSizes(nextSizes);
        if (nextRole !== null) {
            setLiveRole(nextRole);
        }
    }, [entries, sizes, folder.id, currentPath, realtime]);

    useEffect(() => {
        if (typeof router.on !== 'function') {
            return;
        }
        const isThisFolderGet = (visit: { method: string; url: URL; prefetch?: boolean }) =>
            visit.method === 'get' && visit.url.pathname === `/folders/${folder.id}` && !visit.prefetch;
        const stopBefore = router.on('before', ({ detail: { visit } }) => {
            if (isThisFolderGet(visit)) {
                pendingReloadCountRef.current += 1;
                if (!reloadingRef.current) {
                    reloadingRef.current = true;
                    pendingDeltasRef.current = [];
                }
            }
        });
        const stopFinish = router.on('finish', ({ detail: { visit } }) => {
            if (isThisFolderGet(visit) && pendingReloadCountRef.current > 0) {
                pendingReloadCountRef.current -= 1;
                if (pendingReloadCountRef.current === 0) {
                    reloadingRef.current = false;
                    pendingDeltasRef.current = [];
                }
            }
        });
        return () => {
            stopBefore();
            stopFinish();
        };
    }, [folder.id]);

    useRealtimeMessage((msg) => {
        if (msg.type === 'folders.changed') {
            if (msg.payload.folder_id === folder.id && msg.payload.action === 'upsert' && msg.payload.folder) {
                setLiveRole(msg.payload.folder.role);
            }
            return;
        }

        if (msg.type !== 'folder.entries' || msg.payload.folder_id !== folder.id) {
            return;
        }

        if (reloadingRef.current) {
            pendingDeltasRef.current.push({ seq: msg.seq, payload: msg.payload });
        }

        const { upserts = [], removed = [], renames = [] } = msg.payload;
        const upsertByPath = new Map(upserts.map((entry) => [entry.path, entry]));

        // Follow renames or handle deletion of the currently open directory.
        if (currentPath) {
            const nextDir = remapPathByRenames(currentPath, renames);
            if (nextDir) {
                router.visit(folderHref(folder.id, nextDir), { replace: true });
                return;
            }
            for (const p of removed) {
                if (currentPath === p || currentPath.startsWith(`${p}/`)) {
                    pushToast({ message: 'This folder was removed.' });
                    router.visit(folderHref(folder.id, parentDir(p)), { replace: true });
                    return;
                }
            }
        }

        // Patch current directory entries and sizes in place without reloading.
        setLiveEntries((prev) => applyEntriesDelta(prev, currentPath, msg.payload));
        setLiveSizes((prev) => applySizesDelta(prev, currentPath, msg.payload));

        // Keep open preview and file panel accurate when the file or an ancestor directory
        // is renamed, modified, or deleted (including recursive search results).
        if (previewItem) {
            const renamedTo = remapPathByRenames(previewItem.path, renames);
            if (renamedTo) {
                const target = upsertByPath.get(renamedTo);
                if (target) {
                    setPreviewItem(target);
                } else {
                    const nextName = renamedTo.split('/').pop() ?? previewItem.name;
                    setPreviewItem({ ...previewItem, path: renamedTo, name: nextName });
                }
            } else if (isPathOrAncestorRemoved(previewItem.path, removed)) {
                setPreviewItem(null);
                setPreviewNotice(`${previewItem.name} was removed.`);
                pushToast({ message: `${previewItem.name} was removed.` });
            } else {
                const updated = upsertByPath.get(previewItem.path);
                if (updated) {
                    setPreviewItem(updated);
                    setPreviewRevision((rev) => rev + 1);
                }
            }
        }

        setOpenFile((current) => {
            if (!current) {
                return null;
            }
            const renamedTo = remapPathByRenames(current.path, renames);
            if (renamedTo) {
                return { ...current, path: renamedTo };
            }
            if (isPathOrAncestorRemoved(current.path, removed)) {
                return null;
            }
            return current;
        });

        // Keep active search results fresh when a remote change lands.
        if (filter.trim()) {
            setSearchVersion((v) => v + 1);
        }
    });

    useRealtimeRevoked((payload) => {
        if (payload.scope === 'folder' && payload.folder_id === folder.id) {
            setPreviewItem(null);
            setOpenFile(null);
        }
    });

    // Hundreds of files can finish within seconds: reload the listing at most every
    // second and a half while they do, and once after the last.
    useRefreshAfterUploads(
        folderUploadQueue,
        (target) => target.folderId === folder.id,
        () => {
            router.flushAll();
            // Before the first count, asking for sizes would hold up the new file.
            router.reload({ only: liveSizes ? ['entries', 'sizes'] : ['entries'] });
        },
    );

    useEffect(() => {
        const q = filter.trim();
        setSearchFailed(false);
        if (!q) {
            setSearchResults(null);
            setSearching(false);
            return;
        }
        // Set before the wait below, so an empty list never shows while the answer is on its way.
        setSearching(true);
        const controller = new AbortController();
        const timer = window.setTimeout(() => {
            void fetch(`/folders/${folder.id}/search?q=${encodeURIComponent(q)}`, {
                headers: { Accept: 'application/json' },
                signal: controller.signal,
            })
                .then((res) => (res.ok ? res.json() : null))
                .then((data: { entries?: Entry[] } | null) => {
                    if (!Array.isArray(data?.entries)) {
                        throw new Error('The search gave no list');
                    }
                    setSearchResults(data.entries);
                })
                .catch(() => {
                    if (!controller.signal.aborted) {
                        setSearchResults(null);
                        setSearchFailed(true);
                    }
                })
                .finally(() => {
                    if (!controller.signal.aborted) {
                        setSearching(false);
                    }
                });
        }, 250);

        return () => {
            controller.abort();
            window.clearTimeout(timer);
        };
    }, [filter, folder.id, searchVersion]);

    // A selection belongs to one folder listing. Changing folder or search starts over.
    const query = filter.trim().toLowerCase();
    const { clear: clearSelection } = selection;
    useEffect(() => {
        clearSelection();
        setSelecting(false);
    }, [folder.id, currentPath, query, clearSelection]);
    useEffect(() => {
        setResult(null);
        setOpenFile(null);
        setPreviewNotice(null);
    }, [folder.id, currentPath]);

    // Viewers select too, to download; only editors get Move and Move to Trash.
    const selectActive = selecting || selected.size > 0;

    function stopSelecting() {
        selection.clear();
        setSelecting(false);
    }

    // Shift is tracked here because a checkbox ticked from the keyboard doesn't say whether Shift was held.
    useEffect(() => {
        const track = (event: globalThis.KeyboardEvent) => {
            shiftRef.current = event.shiftKey;
        };
        const reset = () => {
            shiftRef.current = false;
        };
        window.addEventListener('keydown', track);
        window.addEventListener('keyup', track);
        window.addEventListener('blur', reset);

        return () => {
            window.removeEventListener('keydown', track);
            window.removeEventListener('keyup', track);
            window.removeEventListener('blur', reset);
        };
    }, []);

    useEffect(() => {
        if (!selectActive) {
            return;
        }
        const onKey = (event: globalThis.KeyboardEvent) => {
            if (event.key === 'Escape' && !event.defaultPrevented && !typingOrInDialog(event.target)) {
                // An open dialog or menu takes Escape for itself.
                if (document.querySelector('[role="dialog"], [role="menu"]')) {
                    return;
                }
                selection.clear();
                setSelecting(false);
            }
        };
        document.addEventListener('keydown', onKey);

        return () => document.removeEventListener('keydown', onKey);
    }, [selectActive, selection]);

    function changeView(next: ViewMode) {
        setView(next);
        window.localStorage.setItem('skrin.view', next);
    }

    function changeSorting(next: Sorting) {
        setSorting(next);
        saveSorting(next);
    }

    // Each upload keeps the directory that was open when it was added, wherever the person goes next.
    function enqueueFiles(picked: PickedFile[], unreadable: string[] = []) {
        if (!canEdit) {
            return;
        }
        folderUploadQueue.add(folderRequests(folder.id, currentPath, picked));
        for (const name of unreadable) {
            folderUploadQueue.addFailed(name, 'Your browser could not read this. Try uploading it on its own.');
        }
    }

    function handleDragEnter(event: DragEvent<HTMLDivElement>) {
        if (!canEdit || !event.dataTransfer.types.includes('Files')) {
            return;
        }
        event.preventDefault();
        dragDepthRef.current += 1;
        setDragging(true);
    }

    function handleDragLeave(event: DragEvent<HTMLDivElement>) {
        if (!canEdit) {
            return;
        }
        event.preventDefault();
        dragDepthRef.current = Math.max(0, dragDepthRef.current - 1);
        if (dragDepthRef.current === 0) {
            setDragging(false);
        }
    }

    function handleDrop(event: DragEvent<HTMLDivElement>) {
        if (!canEdit) {
            return;
        }
        event.preventDefault();
        dragDepthRef.current = 0;
        setDragging(false);
        // Take the entries now: the browser empties the drop once this handler returns.
        const dropped = takeDropped(event.dataTransfer);
        void readDropped(dropped).then(({ files, unreadable }) => enqueueFiles(files, unreadable));
    }

    const memberIds = new Set((members ?? []).map((m) => m.user_id));
    const addable = (allUsers ?? []).filter((option) => !memberIds.has(option.id));

    function setMember(userId: number, memberRole: string) {
        router
            .optimistic<Props>((props) => ({
                members: props.members?.map((m) => (m.user_id === userId ? { ...m, role: memberRole } : m)),
            }))
            .post(
                `/folders/${folder.id}/members`,
                { user_id: userId, role: memberRole },
                { preserveScroll: true, preserveState: true },
            );
    }

    function openShare(target: { path: string; name: string; kind: 'file' | 'dir' }) {
        setShareMode('view');
        setShareTarget(target);
    }

    function thumbnailOf(item: Entry): string | undefined {
        return item.preview_kind === 'image' ? fileHref(folder.id, 'thumb', item.path) : undefined;
    }

    function trash(path: string) {
        router.post(`/folders/${folder.id}/trash`, { path }, { preserveScroll: true });
    }

    /** Rename, Move and Move to Trash. The sheet with a file makes way for what they open. */
    function editItems(item: Entry) {
        return (
            canEdit && (
                <EditItems
                    onRename={() => {
                        leaveSheet();
                        setRenameItem(item);
                    }}
                    onMove={() => {
                        leaveSheet();
                        openMove([item], false);
                    }}
                    onTrash={() => {
                        leaveSheet();
                        trash(item.path);
                    }}
                />
            )
        );
    }

    function entryMenu(item: Entry, className?: string) {
        return (
            <EntryMenu
                item={item}
                downloadHref={fileHref(folder.id, 'download', item.path)}
                onPreview={() => setPreviewItem(item)}
                onSelect={() => {
                    setSelecting(true);
                    toggle(item, false);
                }}
                onShare={() => openShare({ path: item.path, name: item.name, kind: item.kind })}
                edit={editItems(item)}
                className={className}
            />
        );
    }

    // Search finds directories at any depth, but only the ones listed here have a known size.
    function bytesOf(item: Entry): number | undefined {
        return item.kind === 'dir' ? liveSizes?.dirs[item.path] : item.size;
    }

    function sizeOf(item: Entry): string | undefined {
        const bytes = bytesOf(item);

        return bytes === undefined ? undefined : formatBytes(bytes);
    }

    const title = breadcrumbs.length > 0 ? breadcrumbs[breadcrumbs.length - 1].name : folder.name;
    const listed = query
        ? (searchResults ?? liveEntries.filter((item) => item.name.toLowerCase().includes(query)))
        : liveEntries;
    const visible = sortItems(listed, sorting, bytesOf);
    const order = visible.map((item) => item.path);
    // Only what is on screen counts, so an item that went away elsewhere never gets sent.
    const selectedEntries = visible.filter((item) => selected.has(item.path));
    const allSelected = visible.length > 0 && selectedEntries.length === visible.length;
    // Looked up in the list each time, so it's gone when the file is, and always says how the file is now.
    const openItem = selectActive ? undefined : visible.find((item) => item.path === openFile?.path);
    const panelShown = openItem !== undefined && hasRoom;
    const sheetShown = openItem !== undefined && !hasRoom;

    function closeFile() {
        // Someone inside the panel goes back to the file's row.
        if (document.activeElement?.closest('[data-file-panel]')) {
            document.querySelector<HTMLElement>('[data-open-file]')?.focus();
        }
        setOpenFile(null);
        if (restoredRef.current) {
            reloadListing();
        }
    }

    function leaveSheet() {
        if (!hasRoom) {
            closeFile();
        }
    }

    function closePreview() {
        setPreviewItem(null);
        leaveSheet();
    }

    // The sheet and the preview that it opens are one step in the history, so that going back returns to the list.
    useCloseOnBack(sheetShown || previewItem !== null, closePreview);

    function reloadListing() {
        restoredRef.current = false;
        router.reload({ only: ['entries', 'sizes'] });
    }

    function afterRestore() {
        restoredRef.current = true;
        // Under the sheet the list waits until it closes, since the sheet has a step of its own in the history.
        if (hasRoom) {
            reloadListing();
        }
    }

    useEffect(() => {
        if (!panelShown) {
            return;
        }
        const onKey = (event: globalThis.KeyboardEvent) => {
            if (
                event.key === 'Escape' &&
                !event.defaultPrevented &&
                !typingOrInDialog(event.target) &&
                !document.querySelector('[role="dialog"], [role="menu"]')
            ) {
                closeFile();
            }
        };
        document.addEventListener('keydown', onKey);

        return () => document.removeEventListener('keydown', onKey);
    });

    function openOnClick(event: MouseEvent, item: Entry) {
        if (event.metaKey || event.ctrlKey || event.shiftKey) {
            toggle(item, event.shiftKey);

            return;
        }
        setOpenFile({ path: item.path, byKeyboard: event.detail === 0 });
    }

    function toggle(item: Entry, range: boolean) {
        selection.toggle(item.path, order, range);
    }

    function selectAll() {
        selection.replace(order);
    }

    /** Handles a click on an item's name. Returns true when the click selected instead of opening. */
    function selectOnClick(event: MouseEvent, item: Entry): boolean {
        if (pressRef.current?.fired) {
            event.preventDefault();
            pressRef.current = null;

            return true;
        }
        if (!selectActive) {
            return false;
        }
        event.preventDefault();
        toggle(item, event.shiftKey);

        return true;
    }

    // A long press on a phone starts selecting with that item, as in Photos and Files.
    function pressStart(event: PointerEvent, item: Entry) {
        if (event.pointerType === 'mouse') {
            return;
        }
        if (pressRef.current) {
            window.clearTimeout(pressRef.current.timer);
        }
        const press = {
            timer: 0,
            x: event.clientX,
            y: event.clientY,
            fired: false,
        };
        press.timer = window.setTimeout(() => {
            press.fired = true;
            setSelecting(true);
            if (!selected.has(item.path)) {
                toggle(item, false);
            }
        }, 500);
        pressRef.current = press;
    }

    function pressMove(event: PointerEvent) {
        const press = pressRef.current;
        if (
            press &&
            !press.fired &&
            (Math.abs(event.clientX - press.x) > 10 || Math.abs(event.clientY - press.y) > 10)
        ) {
            window.clearTimeout(press.timer);
            pressRef.current = null;
        }
    }

    function pressEnd(event: PointerEvent) {
        const press = pressRef.current;
        if (press && (!press.fired || event.type === 'pointercancel')) {
            window.clearTimeout(press.timer);
            pressRef.current = null;
        }
    }

    function pressHandlers(item: Entry) {
        return {
            onPointerDown: (event: PointerEvent) => pressStart(event, item),
            onPointerMove: pressMove,
            onPointerUp: pressEnd,
            onPointerCancel: pressEnd,
            onContextMenu: (event: MouseEvent) => {
                // A held finger opens the browser's own menu on links and pictures; selecting wins.
                if (pressRef.current) {
                    event.preventDefault();
                }
            },
        };
    }

    function selectBox(item: Entry) {
        return (
            <Checkbox
                aria-label={`Select ${item.name}`}
                checked={selected.has(item.path)}
                onChange={(event) =>
                    toggle(item, (event.nativeEvent as globalThis.MouseEvent).shiftKey || shiftRef.current)
                }
            />
        );
    }

    function handleListKeys(event: KeyboardEvent) {
        if (typingOrInDialog(event.target)) {
            return;
        }
        if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'a') {
            event.preventDefault();
            selectAll();
        }
    }

    function openMove(items: Entry[], several: boolean) {
        // The open directory itself is moved from where it is, not from inside it.
        setMoveDir(items[0].path === currentPath ? parentDir(currentPath) : currentPath);
        setMoveTargets({ items, several });
    }

    // Keeps whatever failed selected, so it can be tried again or left, and says what happened.
    function afterBulk(flash: Record<string, unknown>) {
        const res = flash.bulk;
        if (!isBulkResult(res)) {
            stopSelecting();

            return;
        }
        setResult(res);
        const failed = res.failed.map((item) => item.path);
        selection.replace(failed);
        if (failed.length === 0) {
            setSelecting(false);
        }
        if (query) {
            setSearchVersion((version) => version + 1);
        }
    }

    // The selection stays, so the same items can be moved or trashed next.
    function downloadSelected() {
        setResult(null);
        setDownloading(true);
        window.setTimeout(() => setDownloading(false), 2000);
        downloadSelection(
            folder.id,
            currentPath,
            selectedEntries.map((item) => item.path),
            (refusal) => {
                setDownloading(false);
                setResult({ action: 'download', done: 0, ...refusal });
            },
        );
    }

    function trashSelected() {
        setBusy(true);
        router.post(
            `/folders/${folder.id}/trash`,
            { paths: selectedEntries.map((item) => item.path) },
            {
                preserveScroll: true,
                preserveState: true,
                onSuccess: (page) => afterBulk(page.flash),
                onFinish: () => setBusy(false),
            },
        );
    }

    const parent =
        breadcrumbs.length > 1
            ? { href: folderHref(folder.id, parentDir(currentPath)), label: breadcrumbs[breadcrumbs.length - 2].name }
            : breadcrumbs.length === 1
              ? { href: folderHref(folder.id, ''), label: folder.name }
              : { href: '/', label: 'Folders' };
    const openDir: Entry = {
        name: title,
        path: currentPath,
        kind: 'dir',
        size: 0,
        modified_at: '',
        preview_kind: '',
    };

    function folderMenu(onPhone: boolean) {
        return (
            <FolderMenu
                view={view}
                onViewChange={changeView}
                sorting={onPhone || view === 'grid' ? sorting : undefined}
                onSortingChange={changeSorting}
                onSelect={visible.length > 0 ? () => setSelecting(true) : undefined}
                onNewFolder={onPhone && canEdit ? () => setNewFolderOpen(true) : undefined}
                onShare={() => openShare(openDir)}
                downloadHref={currentPath ? fileHref(folder.id, 'download', currentPath) : undefined}
                edit={
                    currentPath && canEdit
                        ? {
                              onRename: () => setRenameItem(openDir),
                              onMove: () => openMove([openDir], false),
                              onTrash: () => trash(currentPath),
                          }
                        : undefined
                }
            >
                <Button variant={onPhone ? 'float' : 'outline'} aria-label={`More for ${title}`}>
                    <EllipsisIcon aria-hidden="true" />
                </Button>
            </FolderMenu>
        );
    }

    const fileActions = {
        folderId: folder.id,
        href: (action: 'download' | 'thumb', path: string) => fileHref(folder.id, action, path),
        menu: openItem && editItems(openItem),
        showVersions: canEdit,
        onPreview: () => openItem && setPreviewItem(openItem),
        onShare: () => {
            if (openItem) {
                leaveSheet();
                openShare(openItem);
            }
        },
        onRestored: afterRestore,
        onClose: closeFile,
    };

    return (
        <div
            onDragEnter={handleDragEnter}
            onDragOver={(event) => canEdit && event.preventDefault()}
            onDragLeave={handleDragLeave}
            onDrop={handleDrop}
            className={cn(
                'relative min-w-0',
                // The panel reaches the edges of the sheet that the page lies on.
                panelShown && '-mt-6 -mr-8 -mb-8 flex flex-1',
            )}
        >
            {dragging && (
                <div className="pointer-events-none fixed inset-4 z-40 flex items-center justify-center rounded-xl border-2 border-dashed border-primary bg-background/90">
                    <div className="grid justify-items-center gap-2 text-center">
                        <UploadIcon aria-hidden="true" className="size-8 text-primary" />
                        <p className="text-title font-semibold tracking-[-0.025em]">Drop files or folders to upload</p>
                        <p className="text-sm text-muted-foreground">Added straight to {currentPath || folder.name}.</p>
                    </div>
                </div>
            )}

            <PhoneBar back={parent}>{folderMenu(true)}</PhoneBar>

            <div className={cn('grid min-w-0 grid-cols-1 gap-5', panelShown && 'flex-1 content-start pt-6 pr-8 pb-8')}>
                <div className="grid grid-cols-1 gap-2">
                    {breadcrumbs.length > 0 && (
                        <div className="max-md:hidden">
                            <Breadcrumbs
                                items={[{ name: folder.name, path: '' }, ...breadcrumbs.slice(0, -1)].map((crumb) => ({
                                    label: crumb.name,
                                    href: folderHref(folder.id, crumb.path),
                                }))}
                            />
                        </div>
                    )}
                    <div className="flex flex-wrap items-start justify-between gap-x-6 gap-y-4">
                        <div className="grid min-w-0 gap-1 md:flex-auto">
                            <h1 className="min-w-0 wrap-anywhere">{title}</h1>
                            <div className="flex flex-wrap items-center gap-x-3.5 text-sm text-muted-foreground">
                                <span className="inline-flex items-center gap-1.5">
                                    {folder.kind === 'personal' ? (
                                        <LockIcon aria-hidden="true" className="size-3.5" />
                                    ) : (
                                        <UsersIcon aria-hidden="true" className="size-3.5" />
                                    )}
                                    {folder.kind === 'personal' ? 'Private' : canEdit ? 'Shared' : 'Shared, view only'}
                                </span>
                                {liveSizes && <span className="tabular-nums">{formatBytes(liveSizes.total)}</span>}
                                {canManageMembers && (
                                    <Button variant="link" className="-my-2.5" onClick={() => setPeopleOpen(true)}>
                                        Manage people
                                    </Button>
                                )}
                            </div>
                        </div>
                        <div className="flex items-center gap-2 max-md:w-full">
                            <SearchField
                                value={filter}
                                onChange={(event) => setFilter(event.target.value)}
                                placeholder="Search"
                                aria-label={`Search ${folder.name}`}
                                className={cn('w-full', panelShown ? 'md:w-32' : 'md:w-44')}
                            />
                            <div className="max-md:hidden">{folderMenu(false)}</div>
                            {canEdit && (
                                <>
                                    <Button
                                        variant="outline"
                                        className="max-md:hidden"
                                        onClick={() => setNewFolderOpen(true)}
                                    >
                                        New folder
                                    </Button>
                                    <UploadButton onPick={(picked) => enqueueFiles(picked)} />
                                </>
                            )}
                        </div>
                    </div>
                </div>

                <Dialog open={newFolderOpen} onOpenChange={setNewFolderOpen}>
                    <DialogContent aria-describedby={undefined}>
                        <DialogTitle>New folder in {title}</DialogTitle>
                        <Form
                            action={`/folders/${folder.id}/directories`}
                            method="post"
                            onSuccess={() => setNewFolderOpen(false)}
                            className="grid gap-4"
                        >
                            {({ errors, processing }) => (
                                <>
                                    <input type="hidden" name="dir" value={currentPath} />
                                    <Field label="Folder name" error={errors.name}>
                                        {(control) => <Input name="name" placeholder="Photos" required {...control} />}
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

                {inviteUrl && (
                    <OneTimeLink title={`Invite link for ${folder.name}`} href={inviteUrl}>
                        Shown once. Send it to them yourself. It lets them create an account and open this folder.
                    </OneTimeLink>
                )}

                {canManageMembers && (
                    <Dialog open={peopleOpen} onOpenChange={setPeopleOpen}>
                        <DialogContent
                            aria-describedby={undefined}
                            className="sm:max-w-lg"
                            onOpenAutoFocus={(event) => {
                                // The first control is someone's access, which the arrow keys would change.
                                event.preventDefault();
                                (event.currentTarget as HTMLElement).focus();
                            }}
                        >
                            <DialogTitle>People in {folder.name}</DialogTitle>

                            {(members ?? []).length > 0 && (
                                <ul className="grid">
                                    {(members ?? []).map((m) => (
                                        <li
                                            key={m.user_id}
                                            className="flex min-h-14 items-center gap-2 border-b border-border py-2 text-sm last:border-b-0"
                                        >
                                            <span className="grid min-w-0 flex-1 gap-0.5">
                                                <span className="truncate font-medium">
                                                    {m.name}
                                                    {m.user_id === user.id && (
                                                        <span className="font-normal text-muted-foreground"> You</span>
                                                    )}
                                                </span>
                                                <span className="truncate text-code text-muted-foreground">
                                                    {m.email}
                                                </span>
                                            </span>
                                            {m.user_id === user.id ? (
                                                <span className="shrink-0 text-muted-foreground capitalize">
                                                    {m.role}
                                                </span>
                                            ) : (
                                                <>
                                                    <div className="w-26 shrink-0">
                                                        <Select
                                                            aria-label={`Access for ${m.name}`}
                                                            value={m.role}
                                                            onChange={(event) =>
                                                                setMember(m.user_id, event.target.value)
                                                            }
                                                        >
                                                            <option value="viewer">Viewer</option>
                                                            <option value="editor">Editor</option>
                                                        </Select>
                                                    </div>
                                                    <Button
                                                        variant="icon"
                                                        className="text-muted-foreground"
                                                        aria-label={`Remove ${m.name}`}
                                                        title={`Remove ${m.name}`}
                                                        onClick={() =>
                                                            router.delete(
                                                                `/folders/${folder.id}/members/${m.user_id}`,
                                                                {
                                                                    preserveScroll: true,
                                                                    preserveState: true,
                                                                },
                                                            )
                                                        }
                                                    >
                                                        <XIcon aria-hidden="true" />
                                                    </Button>
                                                </>
                                            )}
                                        </li>
                                    ))}
                                </ul>
                            )}

                            {addable.length > 0 && (
                                <Form
                                    action={`/folders/${folder.id}/members`}
                                    method="post"
                                    options={{ preserveScroll: true, preserveState: true }}
                                    className="grid grid-cols-[1fr_7rem] gap-3 border-t border-border pt-4 sm:grid-cols-[1fr_7rem_auto] sm:items-end"
                                >
                                    <Field label="Someone with an account">
                                        {(control) => (
                                            <Select name="user_id" required {...control}>
                                                {addable.map((u) => (
                                                    <option key={u.id} value={u.id}>
                                                        {u.name}
                                                    </option>
                                                ))}
                                            </Select>
                                        )}
                                    </Field>
                                    <Field label="Access">
                                        {(control) => (
                                            <Select name="role" defaultValue="viewer" {...control}>
                                                <option value="viewer">Viewer</option>
                                                <option value="editor">Editor</option>
                                            </Select>
                                        )}
                                    </Field>
                                    <Button type="submit" variant="outline" className="max-sm:col-span-2">
                                        Add person
                                    </Button>
                                </Form>
                            )}

                            <Form
                                action={`/folders/${folder.id}/invites`}
                                method="post"
                                onSuccess={() => setPeopleOpen(false)}
                                className="grid gap-3 border-t border-border pt-4"
                            >
                                {({ errors, processing }) => (
                                    <>
                                        <div className="grid grid-cols-[1fr_7rem] gap-3">
                                            <Field label="Invite by email" error={errors.email}>
                                                {(control) => (
                                                    <Input
                                                        name="email"
                                                        type="email"
                                                        placeholder="alex@example.com"
                                                        required
                                                        {...control}
                                                    />
                                                )}
                                            </Field>
                                            <Field label="Access" error={errors.role}>
                                                {(control) => (
                                                    <Select name="role" defaultValue="viewer" {...control}>
                                                        <option value="viewer">Viewer</option>
                                                        <option value="editor">Editor</option>
                                                    </Select>
                                                )}
                                            </Field>
                                        </div>
                                        <Button
                                            type="submit"
                                            disabled={processing}
                                            className="w-full sm:w-auto sm:justify-self-end"
                                        >
                                            Create invite link
                                        </Button>
                                    </>
                                )}
                            </Form>

                            {(pendingInvites ?? []).length > 0 && (
                                <div className="grid border-t border-border pt-4">
                                    <h3 className="text-sm font-semibold">Waiting for an answer</h3>
                                    {(pendingInvites ?? []).map((inv) => (
                                        <div key={inv.id} className="flex min-h-12 items-center gap-2 text-sm">
                                            <span className="min-w-0 flex-1 truncate">{inv.email}</span>
                                            <span className="shrink-0 text-muted-foreground capitalize">
                                                {inv.folder_role ?? 'viewer'}
                                            </span>
                                            <Button
                                                variant="icon"
                                                className="text-muted-foreground"
                                                aria-label={`Cancel invite for ${inv.email}`}
                                                title={`Cancel invite for ${inv.email}`}
                                                onClick={() =>
                                                    router.delete(`/folders/${folder.id}/invites/${inv.id}`, {
                                                        preserveScroll: true,
                                                        preserveState: true,
                                                    })
                                                }
                                            >
                                                <XIcon aria-hidden="true" />
                                            </Button>
                                        </div>
                                    ))}
                                </div>
                            )}
                        </DialogContent>
                    </Dialog>
                )}

                {result && (
                    <ActionResult
                        message={result.message}
                        failed={result.failed}
                        onDismiss={() => setResult(null)}
                        action={
                            result.action === 'trash' && result.done > 0 ? (
                                <Button asChild variant="link">
                                    <Link href="/trash">Open Trash</Link>
                                </Button>
                            ) : undefined
                        }
                    />
                )}

                {previewNotice && (
                    <Alert>
                        <p className="text-sm">{previewNotice}</p>
                    </Alert>
                )}

                {notice && (
                    <Alert>
                        <p className="text-sm">{notice}</p>
                        <Button asChild variant="link">
                            <Link href="/trash">Open Trash</Link>
                        </Button>
                    </Alert>
                )}

                <UploadQueue
                    items={uploads}
                    onCancel={folderUploadQueue.cancel}
                    onRetry={folderUploadQueue.retry}
                    onClearDone={folderUploadQueue.clearDone}
                    onCancelAll={folderUploadQueue.cancelAll}
                    onRetryFailed={folderUploadQueue.retryFailed}
                    onDismissFailed={folderUploadQueue.clearFailed}
                />

                {/* Ctrl or Cmd with A picks everything listed while focus is in the list. */}
                <div onKeyDown={handleListKeys} className="contents">
                    {visible.length === 0 && searching ? (
                        <p role="status" className="text-sm text-muted-foreground">
                            Searching…
                        </p>
                    ) : visible.length === 0 ? (
                        <EmptyState
                            icon={FolderIcon}
                            title={
                                searchFailed
                                    ? 'Could not search this folder'
                                    : query
                                      ? 'No matching files'
                                      : 'This folder is empty'
                            }
                        >
                            {searchFailed
                                ? 'Check your connection, then change the search to try again.'
                                : query
                                  ? 'Try a shorter word or clear the search.'
                                  : canEdit
                                    ? 'Upload files or create a folder to get started.'
                                    : 'Files show up here when someone adds them.'}
                        </EmptyState>
                    ) : view === 'list' ? (
                        <div className="@container -mt-1 max-md:-mt-3">
                            <Table>
                                <TableHeader className="max-md:hidden">
                                    <TableRow>
                                        {selectActive && (
                                            <TableHead className="w-10 px-0 py-0">
                                                <Checkbox
                                                    aria-label="Select all"
                                                    checked={allSelected}
                                                    indeterminate={selectedEntries.length > 0 && !allSelected}
                                                    onChange={() => (allSelected ? selection.clear() : selectAll())}
                                                />
                                            </TableHead>
                                        )}
                                        <SortableHead column="name" sorting={sorting} onSortingChange={changeSorting}>
                                            Name
                                        </SortableHead>
                                        <TableHead className="px-0">
                                            <span className="sr-only">Actions</span>
                                        </TableHead>
                                        <SortableHead
                                            column="updated"
                                            sorting={sorting}
                                            onSortingChange={changeSorting}
                                            className="@max-md:hidden"
                                        >
                                            Updated
                                        </SortableHead>
                                        <SortableHead
                                            column="size"
                                            sorting={sorting}
                                            onSortingChange={changeSorting}
                                            data-numeric
                                        >
                                            Size
                                        </SortableHead>
                                    </TableRow>
                                </TableHeader>
                                <TableBody>
                                    {visible.map((item) => {
                                        const isSelected = selected.has(item.path);
                                        const isOpen = item.path === openItem?.path;
                                        const label = (
                                            <>
                                                <EntryIcon
                                                    name={item.name}
                                                    kind={item.kind}
                                                    thumbnail={thumbnailOf(item)}
                                                />
                                                <span className="grid min-w-0">
                                                    <span className="truncate">{item.name}</span>
                                                    <span className="truncate text-code font-normal text-muted-foreground tabular-nums md:hidden">
                                                        {formatUpdated(item.modified_at)}
                                                    </span>
                                                </span>
                                            </>
                                        );

                                        return (
                                            <TableRow
                                                key={item.path}
                                                data-selected={isSelected || isOpen || undefined}
                                                onClick={clickRowMain}
                                                onDoubleClick={() => {
                                                    if (panelShown && item.preview_kind) {
                                                        setPreviewItem(item);
                                                    }
                                                }}
                                                interactive
                                                className="group/row"
                                            >
                                                {selectActive && (
                                                    <TableCell className="w-10 px-0 max-md:after:hidden">
                                                        {selectBox(item)}
                                                    </TableCell>
                                                )}
                                                <TableCell
                                                    className={cn(
                                                        'w-full max-w-0 font-medium max-md:text-field max-md:first:after:left-15',
                                                        selectActive && 'pl-1 max-md:after:left-13',
                                                    )}
                                                >
                                                    {item.kind === 'dir' ? (
                                                        <Link
                                                            data-row-main
                                                            href={folderHref(folder.id, item.path)}
                                                            onClick={(event) => selectOnClick(event, item)}
                                                            {...pressHandlers(item)}
                                                            className={rowMainClasses}
                                                        >
                                                            {label}
                                                        </Link>
                                                    ) : (
                                                        <button
                                                            data-row-main
                                                            data-open-file={isOpen || undefined}
                                                            type="button"
                                                            aria-expanded={hasRoom ? isOpen : undefined}
                                                            onClick={(event) => {
                                                                if (!selectOnClick(event, item)) {
                                                                    openOnClick(event, item);
                                                                }
                                                            }}
                                                            {...pressHandlers(item)}
                                                            className={cn(
                                                                rowMainClasses,
                                                                'w-full cursor-pointer text-left',
                                                            )}
                                                        >
                                                            {label}
                                                        </button>
                                                    )}
                                                </TableCell>
                                                {/* On a phone the actions are with the open file, and in the menu of an open directory. */}
                                                <TableCell className="px-0 max-md:hidden">
                                                    {entryMenu(
                                                        item,
                                                        'pointer-fine:opacity-0 pointer-fine:group-hover/row:opacity-100 pointer-fine:group-focus-within/row:opacity-100 pointer-fine:data-[state=open]:opacity-100',
                                                    )}
                                                </TableCell>
                                                <TableCell className="text-sm whitespace-nowrap text-muted-foreground tabular-nums max-md:hidden @max-md:hidden">
                                                    {formatUpdated(item.modified_at)}
                                                </TableCell>
                                                <TableCell data-numeric>{sizeOf(item) ?? '—'}</TableCell>
                                            </TableRow>
                                        );
                                    })}
                                </TableBody>
                            </Table>
                        </div>
                    ) : (
                        <div className="grid grid-cols-[repeat(auto-fill,minmax(9.5rem,1fr))] gap-3">
                            {visible.map((item) => {
                                const isSelected = selected.has(item.path) || item.path === openItem?.path;
                                const label = (
                                    <>
                                        <EntryIcon
                                            name={item.name}
                                            kind={item.kind}
                                            thumbnail={thumbnailOf(item)}
                                            className={cn(
                                                'h-32 w-full rounded-lg bg-muted md:h-32 md:w-full [&_img]:rounded-lg [&_svg]:h-15 [&_svg]:w-auto',
                                                isSelected && 'ring-2 ring-primary ring-offset-2 ring-offset-card',
                                            )}
                                        />
                                        <span className="truncate text-sm font-medium">{item.name}</span>
                                    </>
                                );

                                return (
                                    <div key={item.path} className="group/tile relative grid min-w-0 content-start">
                                        <div
                                            className={cn(
                                                'absolute top-0 left-0 z-10',
                                                !selectActive &&
                                                    'opacity-0 group-hover/tile:opacity-100 focus-within:opacity-100 pointer-coarse:hidden',
                                            )}
                                        >
                                            {selectBox(item)}
                                        </div>
                                        {item.kind === 'dir' ? (
                                            <Link
                                                href={folderHref(folder.id, item.path)}
                                                onClick={(event) => selectOnClick(event, item)}
                                                {...pressHandlers(item)}
                                                className="grid min-w-0 gap-2 rounded-lg pointer-coarse:select-none pointer-coarse:[-webkit-touch-callout:none]"
                                            >
                                                {label}
                                            </Link>
                                        ) : (
                                            <button
                                                type="button"
                                                onClick={(event) => {
                                                    if (!selectOnClick(event, item)) {
                                                        openOnClick(event, item);
                                                    }
                                                }}
                                                {...pressHandlers(item)}
                                                className="grid min-w-0 cursor-pointer gap-2 rounded-lg text-left pointer-coarse:select-none pointer-coarse:[-webkit-touch-callout:none]"
                                            >
                                                {label}
                                            </button>
                                        )}
                                        <div className="flex items-center justify-between gap-2">
                                            <span className="text-code text-muted-foreground tabular-nums">
                                                {sizeOf(item) ?? '—'}
                                            </span>
                                            {entryMenu(item)}
                                        </div>
                                    </div>
                                );
                            })}
                        </div>
                    )}
                </div>

                {selectActive && (
                    <SelectionBar
                        count={selectedEntries.length}
                        total={visible.length}
                        busy={busy}
                        limitNote={
                            selectedEntries.length > maxSelected ? `Choose up to ${maxSelected} at a time.` : undefined
                        }
                        downloading={downloading}
                        onSelectAll={selectAll}
                        onDownload={downloadSelected}
                        onMove={canEdit ? () => openMove(selectedEntries, true) : undefined}
                        onTrash={canEdit ? trashSelected : undefined}
                        onDone={stopSelecting}
                    />
                )}

                <FileSheet file={sheetShown && !previewItem ? openItem : null} {...fileActions} />

                <FilePreviewDialog
                    file={previewItem}
                    href={(action, path) => {
                        const base = fileHref(folder.id, action, path);
                        return action === 'preview' && previewRevision > 0 ? `${base}&v=${previewRevision}` : base;
                    }}
                    onClose={closePreview}
                    closeOnBack={false}
                />

                <Dialog open={renameItem !== null} onOpenChange={(open) => !open && setRenameItem(null)}>
                    <DialogContent aria-describedby={undefined}>
                        {renameItem && (
                            <>
                                <DialogTitle>Rename {renameItem.name}</DialogTitle>
                                <Form
                                    action={`/folders/${folder.id}/rename`}
                                    method="put"
                                    onSuccess={() => {
                                        // An open file stays open under its new name.
                                        if (openFile?.path === renameItem.path && newNameRef.current) {
                                            const dir = parentDir(renameItem.path);
                                            const name = newNameRef.current.value.trim();
                                            setOpenFile({ path: dir ? `${dir}/${name}` : name, byKeyboard: false });
                                        }
                                        setRenameItem(null);
                                    }}
                                    className="grid gap-4"
                                >
                                    {({ errors, processing }) => (
                                        <>
                                            <input type="hidden" name="path" value={renameItem.path} />
                                            <Field label="New name" error={errors.name}>
                                                {(control) => (
                                                    <Input
                                                        ref={newNameRef}
                                                        name="name"
                                                        defaultValue={renameItem.name}
                                                        required
                                                        {...control}
                                                    />
                                                )}
                                            </Field>
                                            <DialogFooter>
                                                <DialogClose asChild>
                                                    <Button variant="outline">Cancel</Button>
                                                </DialogClose>
                                                <Button type="submit" disabled={processing}>
                                                    Save name
                                                </Button>
                                            </DialogFooter>
                                        </>
                                    )}
                                </Form>
                            </>
                        )}
                    </DialogContent>
                </Dialog>

                <Dialog open={moveTargets !== null} onOpenChange={(open) => !open && setMoveTargets(null)}>
                    <DialogContent aria-describedby={undefined}>
                        {moveTargets && (
                            <>
                                <DialogTitle>
                                    Move{' '}
                                    {moveTargets.items.length === 1
                                        ? moveTargets.items[0].name
                                        : `${moveTargets.items.length} items`}
                                </DialogTitle>
                                <Form
                                    action={`/folders/${folder.id}/move`}
                                    method="put"
                                    options={{ preserveScroll: true, preserveState: true }}
                                    onBefore={() => setBusy(moveTargets.several)}
                                    onSuccess={(page) => {
                                        setMoveTargets(null);
                                        if (moveTargets.several) {
                                            afterBulk(page.flash);
                                        }
                                    }}
                                    onFinish={() => setBusy(false)}
                                    className="grid gap-4"
                                >
                                    {({ errors: { target_dir, paths, path }, clearErrors, processing }) => (
                                        <>
                                            {moveTargets.several ? (
                                                moveTargets.items.map((item) => (
                                                    <input
                                                        key={item.path}
                                                        type="hidden"
                                                        name="paths[]"
                                                        value={item.path}
                                                    />
                                                ))
                                            ) : (
                                                <input type="hidden" name="path" value={moveTargets.items[0].path} />
                                            )}
                                            <input type="hidden" name="target_dir" value={moveDir} />
                                            <FolderPicker
                                                folder={folder}
                                                value={moveDir}
                                                onChange={(path) => {
                                                    setMoveDir(path);
                                                    clearErrors();
                                                }}
                                                unavailable={moveTargets.items.map((item) => item.path)}
                                            />
                                            {(target_dir ?? paths ?? path) && (
                                                <FieldError>{target_dir ?? paths ?? path}</FieldError>
                                            )}
                                            <DialogFooter>
                                                <DialogClose asChild>
                                                    <Button variant="outline">Cancel</Button>
                                                </DialogClose>
                                                <Button
                                                    type="submit"
                                                    // Everything chosen is already here.
                                                    disabled={
                                                        processing ||
                                                        moveTargets.items.every(
                                                            (item) => parentDir(item.path) === moveDir,
                                                        )
                                                    }
                                                >
                                                    Move here
                                                </Button>
                                            </DialogFooter>
                                        </>
                                    )}
                                </Form>
                            </>
                        )}
                    </DialogContent>
                </Dialog>

                <Dialog
                    open={shareTarget !== null}
                    onOpenChange={(open) => {
                        if (!open) {
                            setShareTarget(null);
                            setShareMode('view');
                        }
                    }}
                >
                    <DialogContent>
                        {shareTarget && (
                            <>
                                <DialogTitle>Share {shareTarget.name}</DialogTitle>
                                <DialogDescription>
                                    {publicShares
                                        ? 'You can turn the link off at any time under Shares.'
                                        : 'The link works only on your home network or Tailscale until the server can be reached from outside.'}
                                </DialogDescription>
                                <Form
                                    action={`/folders/${folder.id}/shares`}
                                    method="post"
                                    onSuccess={() => {
                                        setShareTarget(null);
                                        setShareMode('view');
                                    }}
                                    className="grid gap-4"
                                >
                                    {({ errors, processing }) => (
                                        <>
                                            <input type="hidden" name="path" value={shareTarget.path} />
                                            <Field label="Link type" error={errors.mode}>
                                                {(control) => (
                                                    <Select
                                                        name="mode"
                                                        value={shareMode}
                                                        onChange={(event) =>
                                                            setShareMode(
                                                                event.target.value === 'drop' ? 'drop' : 'view',
                                                            )
                                                        }
                                                        {...control}
                                                    >
                                                        <option value="view">View and download</option>
                                                        {shareTarget.kind === 'dir' && canEdit && (
                                                            <option value="drop">Upload-only drop link</option>
                                                        )}
                                                    </Select>
                                                )}
                                            </Field>
                                            {shareMode === 'drop' && (
                                                <Field
                                                    label="Total size limit"
                                                    description="Stops accepting new files once this total is reached."
                                                    error={errors.max_bytes}
                                                >
                                                    {(control) => (
                                                        <Select
                                                            name="max_bytes"
                                                            defaultValue={String(5 * 1024 * 1024 * 1024)}
                                                            {...control}
                                                        >
                                                            <option value={String(1 * 1024 * 1024 * 1024)}>1 GB</option>
                                                            <option value={String(5 * 1024 * 1024 * 1024)}>5 GB</option>
                                                            <option value={String(10 * 1024 * 1024 * 1024)}>
                                                                10 GB
                                                            </option>
                                                            <option value={String(25 * 1024 * 1024 * 1024)}>
                                                                25 GB
                                                            </option>
                                                            <option value={String(50 * 1024 * 1024 * 1024)}>
                                                                50 GB
                                                            </option>
                                                        </Select>
                                                    )}
                                                </Field>
                                            )}
                                            <Field label="Expires" error={errors.expires_days}>
                                                {(control) => (
                                                    <Select name="expires_days" defaultValue="7" {...control}>
                                                        <option value="1">1 day</option>
                                                        <option value="7">7 days</option>
                                                        <option value="30">30 days</option>
                                                        <option value="">Never</option>
                                                    </Select>
                                                )}
                                            </Field>
                                            <Field
                                                label="Password (optional)"
                                                description="At least 6 characters."
                                                error={errors.password}
                                            >
                                                {(control) => (
                                                    <PasswordInput
                                                        name="password"
                                                        autoComplete="new-password"
                                                        {...control}
                                                    />
                                                )}
                                            </Field>
                                            <DialogFooter>
                                                <DialogClose asChild>
                                                    <Button variant="outline">Cancel</Button>
                                                </DialogClose>
                                                <Button type="submit" disabled={processing}>
                                                    Create link
                                                </Button>
                                            </DialogFooter>
                                        </>
                                    )}
                                </Form>
                            </>
                        )}
                    </DialogContent>
                </Dialog>
            </div>

            {panelShown && <FilePanel file={openItem} takeFocus={openFile?.byKeyboard} {...fileActions} />}
        </div>
    );
}

Folder.layout = appLayout('files');
