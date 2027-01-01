import { usePage } from '@inertiajs/react';
import { type ReactNode, useRef } from 'react';

import { Shell, type ShellProps, type SidebarFolder } from '@/components/Shell';
import { folderOf, sectionOf, useFadeInPages, usePendingVisit, usePreloadedTabs } from '@/lib/navigation';

interface UserSummary {
    name: string;
    role: string;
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
    usePreloadedTabs(Boolean(props.user));
    useFadeInPages(contentRef, url);

    return (
        <Shell
            active={pending?.slow ? sectionOf(pending.path) : active}
            user={props.user}
            folders={props.sidebarFolders}
            updateAvailable={props.updateAvailable}
            activeFolder={folderOf(pending?.slow ? pending.path : url)}
            contentRef={contentRef}
            opening={pending?.slow ? pending.path : undefined}
        >
            {children}
        </Shell>
    );
}

export function appLayout(active?: ShellProps['active']) {
    return (page: ReactNode) => <AppLayout active={active}>{page}</AppLayout>;
}
