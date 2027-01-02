import { router, usePage } from '@inertiajs/react';
import { type ReactNode, useCallback, useEffect, useRef, useState } from 'react';

import { RealtimeToastViewport } from '@/components/RealtimeToast';
import { Shell, type ShellProps, type SidebarFolder } from '@/components/Shell';
import { folderOf, sectionOf, useFadeInPages, usePendingVisit, usePreloadedTabs } from '@/lib/navigation';
import {
    appRealtime,
    type FoldersChangedPayload,
    isOwnOrigin,
    type RealtimeCursor,
    useRealtimeMessage,
    useRealtimeResync,
    useRealtimeRevoked,
} from '@/lib/realtime';
import { notifyRemoteFolderEntries, pushToast } from '@/lib/toast';

interface UserSummary {
    name: string;
    role: string;
}

function sortSidebarFolders(items: SidebarFolder[]): SidebarFolder[] {
    return [...items].sort((a, b) => {
        if (a.kind !== b.kind) {
            return a.kind === 'personal' ? -1 : 1;
        }
        return a.name.localeCompare(b.name, 'sv', { numeric: true, sensitivity: 'base' });
    });
}

function applySidebarDelta(
    list: SidebarFolder[] | undefined,
    delta: FoldersChangedPayload,
): { next: SidebarFolder[] | undefined; added: boolean } {
    if (delta.action === 'upsert' && delta.folder) {
        const current = list ?? [];
        const existed = current.some((item) => item.id === delta.folder!.id);
        const nextItem: SidebarFolder = {
            id: delta.folder.id,
            name: delta.folder.name,
            kind: delta.folder.kind,
        };
        const updated = existed
            ? current.map((item) => (item.id === delta.folder!.id ? nextItem : item))
            : [...current, nextItem];
        return { next: sortSidebarFolders(updated), added: !existed };
    }
    if (delta.action === 'remove') {
        return { next: list?.filter((item) => item.id !== delta.folder_id), added: false };
    }
    return { next: list, added: false };
}

/** Persistent workspace shell reading the signed-in user from Inertia page props. */
export function AppLayout({ children, active }: { children: ReactNode; active?: ShellProps['active'] }) {
    const { props, url } = usePage<{
        user?: UserSummary;
        sidebarFolders?: SidebarFolder[];
        updateAvailable?: boolean;
        realtime?: RealtimeCursor;
    }>();
    const contentRef = useRef<HTMLDivElement>(null);
    const pending = usePendingVisit();
    const signedIn = Boolean(props.user);
    const activeFolder = folderOf(pending?.slow ? pending.path : url);
    const [liveFolders, setLiveFolders] = useState<SidebarFolder[] | undefined>(props.sidebarFolders);
    const resyncingRef = useRef(false);
    const pendingDeltasRef = useRef<FoldersChangedPayload[]>([]);
    const appliedSidebarPropsRef = useRef<SidebarFolder[] | undefined>(undefined);

    const reconcileSidebar = useCallback((base: SidebarFolder[] | undefined) => {
        let next = base;
        if (pendingDeltasRef.current.length > 0) {
            for (const delta of pendingDeltasRef.current) {
                next = applySidebarDelta(next, delta).next;
            }
            pendingDeltasRef.current = [];
        }
        resyncingRef.current = false;
        appliedSidebarPropsRef.current = base;
        setLiveFolders(next);
    }, []);

    const runCatchUpReload = useCallback(() => {
        router.flushAll();
        resyncingRef.current = true;
        pendingDeltasRef.current = [];
        appliedSidebarPropsRef.current = undefined;
        router.reload({
            onSuccess: (page) => {
                if (resyncingRef.current) {
                    const nextProps = page.props as { sidebarFolders?: SidebarFolder[] };
                    reconcileSidebar(nextProps.sidebarFolders);
                }
            },
            onFinish: () => {
                resyncingRef.current = false;
                pendingDeltasRef.current = [];
            },
        });
    }, [reconcileSidebar]);

    useEffect(() => {
        if (props.sidebarFolders === appliedSidebarPropsRef.current) {
            return;
        }
        if (resyncingRef.current) {
            reconcileSidebar(props.sidebarFolders);
            return;
        }
        pendingDeltasRef.current = [];
        appliedSidebarPropsRef.current = props.sidebarFolders;
        setLiveFolders(props.sidebarFolders);
    }, [props.sidebarFolders, reconcileSidebar]);

    useEffect(() => {
        if (!signedIn) {
            appRealtime.stop();
            appRealtime.resetCursor();
            return;
        }
        appRealtime.seedCursor(props.realtime);
        appRealtime.start();
        return () => appRealtime.stop();
    }, [signedIn, props.realtime]);

    useRealtimeMessage((msg) => {
        router.flushAll();

        if (msg.type === 'folders.changed') {
            if (resyncingRef.current) {
                pendingDeltasRef.current.push(msg.payload);
            }
            setLiveFolders((prev) => {
                const { next, added } = applySidebarDelta(prev, msg.payload);
                if (added && msg.payload.folder && !isOwnOrigin(msg.origin)) {
                    pushToast({ message: `Added folder ${msg.payload.folder.name}` });
                }
                return next;
            });
            if (msg.payload.action === 'remove') {
                if (activeFolder === msg.payload.folder_id) {
                    pushToast({ message: 'You no longer have access to this folder.' });
                    router.visit('/', { replace: true });
                } else {
                    runCatchUpReload();
                }
            }
            return;
        }

        if (msg.type === 'folder.entries' && !isOwnOrigin(msg.origin)) {
            notifyRemoteFolderEntries(msg.payload, activeFolder);
            return;
        }

        if (msg.type === 'conflicts.changed' && !isOwnOrigin(msg.origin) && msg.payload.conflicts.length > 0) {
            const first = msg.payload.conflicts[0];
            pushToast({
                message:
                    msg.payload.conflicts.length === 1
                        ? `Two versions of ${first.name}`
                        : `${msg.payload.conflicts.length} files have two versions`,
                scopeKey: `conflicts:${msg.payload.folder_id}`,
                coalesceMode: 'replace',
            });
        }
    });

    useRealtimeResync(runCatchUpReload);

    useRealtimeRevoked((payload) => {
        router.flushAll();

        if (payload.scope === 'account' || payload.scope === 'session') {
            window.location.assign('/login');
            return;
        }

        if (payload.scope === 'folder' && payload.folder_id !== undefined) {
            const removedId = payload.folder_id;
            const removalDelta: FoldersChangedPayload = { action: 'remove', folder_id: removedId };
            if (resyncingRef.current) {
                pendingDeltasRef.current.push(removalDelta);
            }
            setLiveFolders((prev) => prev?.filter((item) => item.id !== removedId));
            if (activeFolder === removedId) {
                pushToast({
                    message:
                        payload.reason === 'folder_deleted'
                            ? 'This folder was moved to Trash.'
                            : 'You no longer have access to this folder.',
                });
                router.visit('/', { replace: true });
            } else {
                runCatchUpReload();
            }
        }
    });

    usePreloadedTabs(signedIn);
    useFadeInPages(contentRef, url);

    return (
        <>
            <Shell
                active={pending?.slow ? sectionOf(pending.path) : active}
                user={props.user}
                folders={liveFolders}
                updateAvailable={props.updateAvailable}
                activeFolder={activeFolder}
                contentRef={contentRef}
                opening={pending?.slow ? pending.path : undefined}
            >
                {children}
            </Shell>
            <RealtimeToastViewport />
        </>
    );
}

export function appLayout(active?: ShellProps['active']) {
    return (page: ReactNode) => <AppLayout active={active}>{page}</AppLayout>;
}
