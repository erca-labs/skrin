import { router, usePage } from '@inertiajs/react';
import { type ReactNode, useEffect, useRef, useState } from 'react';

import { RealtimeToastViewport } from '@/components/RealtimeToast';
import { Shell, type ShellProps, type SidebarFolder } from '@/components/Shell';
import { folderOf, sectionOf, useFadeInPages, usePendingVisit, usePreloadedTabs } from '@/lib/navigation';
import { appRealtime, isOwnOrigin, useRealtimeMessage, useRealtimeResync, useRealtimeRevoked } from '@/lib/realtime';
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

/** Persistent workspace shell reading the signed-in user from Inertia page props. */
export function AppLayout({ children, active }: { children: ReactNode; active?: ShellProps['active'] }) {
    const { props, url } = usePage<{
        user?: UserSummary;
        sidebarFolders?: SidebarFolder[];
        updateAvailable?: boolean;
    }>();
    const contentRef = useRef<HTMLDivElement>(null);
    const pending = usePendingVisit();
    const signedIn = Boolean(props.user);
    const activeFolder = folderOf(pending?.slow ? pending.path : url);
    const [liveFolders, setLiveFolders] = useState<SidebarFolder[] | undefined>(props.sidebarFolders);

    useEffect(() => {
        setLiveFolders(props.sidebarFolders);
    }, [props.sidebarFolders]);

    useEffect(() => {
        if (!signedIn) {
            appRealtime.stop();
            return;
        }
        appRealtime.start();
        return () => appRealtime.stop();
    }, [signedIn]);

    useRealtimeMessage((msg) => {
        router.flushAll();

        if (msg.type === 'folders.changed') {
            const { action, folder, folder_id } = msg.payload;
            if (action === 'upsert' && folder) {
                setLiveFolders((prev) => {
                    const list = prev ?? [];
                    const existed = list.some((item) => item.id === folder.id);
                    const nextItem: SidebarFolder = { id: folder.id, name: folder.name, kind: folder.kind };
                    const next = existed
                        ? list.map((item) => (item.id === folder.id ? nextItem : item))
                        : [...list, nextItem];
                    if (!existed && !isOwnOrigin(msg.origin)) {
                        pushToast({ message: `Added folder ${folder.name}` });
                    }
                    return sortSidebarFolders(next);
                });
            } else if (action === 'remove') {
                setLiveFolders((prev) => prev?.filter((item) => item.id !== folder_id));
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
            });
        }
    });

    useRealtimeResync(() => {
        router.flushAll();
        router.reload();
    });

    useRealtimeRevoked((payload) => {
        router.flushAll();

        if (payload.scope === 'account' || payload.scope === 'session') {
            window.location.assign('/login');
            return;
        }

        if (payload.scope === 'folder' && payload.folder_id !== undefined) {
            const removedId = payload.folder_id;
            setLiveFolders((prev) => prev?.filter((item) => item.id !== removedId));
            if (activeFolder === removedId) {
                pushToast({
                    message:
                        payload.reason === 'folder_deleted'
                            ? 'This folder was moved to Trash.'
                            : 'You no longer have access to this folder.',
                });
                router.visit('/', { replace: true });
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
