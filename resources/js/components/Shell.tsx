import { Form, Link, router } from '@inertiajs/react';
import {
    CircleUserRoundIcon,
    FolderIcon,
    LaptopIcon,
    LinkIcon,
    LogOutIcon,
    SettingsIcon,
    Trash2Icon,
    UserRoundIcon,
    UsersIcon,
} from 'lucide-react';
import { type ReactNode, type Ref, useState } from 'react';

import { FolderGlyph } from '@/components/FolderGlyph';
import { PagePlaceholder } from '@/components/PagePlaceholder';
import { PhoneActionSlot } from '@/components/PhoneAction';
import { PhoneBarSlot } from '@/components/PhoneBar';
import { Wordmark } from '@/components/Wordmark';
import { Button } from '@/components/ui/button';
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuLabel,
    DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import type { Section } from '@/lib/navigation';
import { cn } from '@/lib/utils';

interface UserSummary {
    name: string;
    role: string;
}

export interface SidebarFolder {
    id: number;
    name: string;
    kind: 'personal' | 'shared';
}

export interface ShellProps {
    children: ReactNode;
    active?: Section;
    user?: UserSummary;
    /** Every folder the user can open, for the sidebar. */
    folders?: SidebarFolder[];
    /** The folder that's open, if any. */
    activeFolder?: number;
    /** There is a newer Skrin. Shown by Admin, which says more about it. */
    updateAvailable?: boolean;
    action?: ReactNode;
    /** Path of the page that's opening, while a placeholder covers the current one. */
    opening?: string;
    /** For the page's own element, which is laid out as if it weren't there. */
    contentRef?: Ref<HTMLDivElement>;
}

const navItems = [
    { key: 'files', href: '/', label: 'Folders', icon: FolderIcon },
    { key: 'shares', href: '/shares', label: 'Shares', icon: LinkIcon },
    { key: 'trash', href: '/trash', label: 'Trash', icon: Trash2Icon },
    { key: 'devices', href: '/devices', label: 'Devices', icon: LaptopIcon },
] as const;

const adminItem = { key: 'admin', href: '/admin', label: 'Admin', icon: SettingsIcon } as const;
const accountItem = { key: 'account', href: '/account', label: 'Account', icon: UserRoundIcon } as const;

function SidebarLink({
    href,
    active,
    icon,
    children,
    extra,
}: {
    href: string;
    active: boolean;
    icon?: ReactNode;
    children: string;
    extra?: ReactNode;
}) {
    return (
        <Link
            href={href}
            aria-current={active ? 'page' : undefined}
            className={cn(
                'flex min-h-8 items-center gap-2.5 rounded-md px-2.5 text-sm transition-colors [&>svg]:shrink-0',
                active ? 'bg-control font-medium shadow-control' : 'hover:bg-muted',
            )}
        >
            {icon}
            <span className="min-w-0 flex-1 truncate">{children}</span>
            {extra}
        </Link>
    );
}

/** Beside Admin when there is a newer Skrin. */
function UpdateHint() {
    return (
        <>
            <span aria-hidden="true" className="ml-auto text-code font-medium text-primary">
                Update
            </span>
            <span className="sr-only">, update available</span>
        </>
    );
}

const sidebarIcon = 'size-4.5 text-muted-foreground';

export function Shell({
    children,
    active = 'files',
    user,
    folders = [],
    activeFolder,
    updateAvailable = false,
    action,
    opening,
    contentRef,
}: ShellProps) {
    const accountItems = user?.role === 'owner' ? [adminItem, accountItem] : [accountItem];
    const showUpdate = updateAvailable && user?.role === 'owner';
    const [actionSlot, setActionSlot] = useState<HTMLElement | null>(null);
    const [barSlot, setBarSlot] = useState<HTMLElement | null>(null);

    return (
        <div className="group/shell min-h-dvh bg-card text-foreground md:bg-background">
            {/* Mobile top bar. A page inside a section puts its own here instead, with the way back. */}
            <header className="pointer-events-none sticky top-0 z-30 md:hidden">
                <div ref={setBarSlot} className="contents" />
                <div className="pointer-events-auto flex items-center justify-between gap-3 bg-card px-5 pt-2 pb-1 group-has-data-phone-bar/shell:hidden">
                    <Link href="/" className="flex shrink-0 rounded-sm">
                        <Wordmark />
                    </Link>
                    {user && (
                        <DropdownMenu>
                            <DropdownMenuTrigger asChild>
                                <Button
                                    variant="icon"
                                    aria-label={showUpdate ? 'Account, update available' : 'Account'}
                                    className="relative -mr-2 size-11 [&_svg]:size-6"
                                >
                                    <CircleUserRoundIcon aria-hidden="true" />
                                    {showUpdate && (
                                        <span className="absolute top-2 right-2 size-2.5 rounded-full border-2 border-card bg-primary" />
                                    )}
                                </Button>
                            </DropdownMenuTrigger>
                            <DropdownMenuContent>
                                <DropdownMenuLabel>{user.name}</DropdownMenuLabel>
                                {accountItems.map((item) => {
                                    const Icon = item.icon;
                                    return (
                                        <DropdownMenuItem key={item.key} asChild>
                                            <Link
                                                href={item.href}
                                                aria-current={active === item.key ? 'page' : undefined}
                                            >
                                                <Icon aria-hidden="true" />
                                                {item.label}
                                                {showUpdate && item.key === 'admin' && <UpdateHint />}
                                            </Link>
                                        </DropdownMenuItem>
                                    );
                                })}
                                <DropdownMenuItem onSelect={() => router.delete('/session')}>
                                    <LogOutIcon aria-hidden="true" />
                                    Sign out
                                </DropdownMenuItem>
                            </DropdownMenuContent>
                        </DropdownMenu>
                    )}
                </div>
            </header>

            <div className={cn('min-h-dvh md:flex md:gap-2.5 md:p-2.5', !user && 'md:justify-center')}>
                {/* Desktop sidebar */}
                {user && (
                    <aside className="hidden md:sticky md:top-2.5 md:flex md:h-[calc(100dvh-1.25rem)] md:w-52 md:shrink-0 md:flex-col md:gap-4 md:pt-3 lg:w-56">
                        <Link href="/" className="mx-2.5 flex w-fit rounded-sm">
                            <Wordmark />
                        </Link>

                        {/* A long list of folders scrolls here, so that the links around it stay in view. */}
                        <nav aria-label="Main" className="flex min-h-0 flex-1 flex-col gap-4">
                            <div className="-mx-1 grid min-h-0 grid-cols-1 content-start gap-0.5 overflow-y-auto p-1 [scrollbar-width:thin]">
                                <Link
                                    href="/"
                                    aria-current={active === 'files' && activeFolder === undefined ? 'page' : undefined}
                                    className="flex min-h-8 items-center rounded-md px-2.5 text-code font-medium text-muted-foreground transition-colors hover:text-foreground aria-[current=page]:bg-control aria-[current=page]:text-foreground aria-[current=page]:shadow-control"
                                >
                                    Folders
                                </Link>
                                {folders.map((folder) => (
                                    <SidebarLink
                                        key={folder.id}
                                        href={`/folders/${folder.id}`}
                                        active={activeFolder === folder.id}
                                        icon={<FolderGlyph className="w-4.5" />}
                                        extra={
                                            folder.kind === 'shared' && (
                                                <>
                                                    <UsersIcon
                                                        aria-hidden="true"
                                                        className="size-3.5 text-muted-foreground"
                                                    />
                                                    <span className="sr-only">, shared</span>
                                                </>
                                            )
                                        }
                                    >
                                        {folder.name}
                                    </SidebarLink>
                                ))}
                            </div>
                            <div className="grid gap-0.5">
                                {navItems.slice(1).map((item) => (
                                    <SidebarLink
                                        key={item.key}
                                        href={item.href}
                                        active={active === item.key}
                                        icon={<item.icon aria-hidden="true" className={sidebarIcon} />}
                                    >
                                        {item.label}
                                    </SidebarLink>
                                ))}
                            </div>
                        </nav>

                        <div className="grid gap-0.5">
                            {accountItems.map((item) => (
                                <SidebarLink
                                    key={item.key}
                                    href={item.href}
                                    active={active === item.key}
                                    icon={<item.icon aria-hidden="true" className={sidebarIcon} />}
                                    extra={showUpdate && item.key === 'admin' && <UpdateHint />}
                                >
                                    {item.label}
                                </SidebarLink>
                            ))}
                            <div className="flex min-h-8 items-center justify-between gap-2 pl-2.5">
                                <span className="truncate text-sm text-muted-foreground">{user.name}</span>
                                <Form action="/session" method="delete">
                                    <Button
                                        type="submit"
                                        variant="icon"
                                        aria-label="Sign out"
                                        title="Sign out"
                                        className="text-muted-foreground hover:text-foreground"
                                    >
                                        <LogOutIcon aria-hidden="true" />
                                    </Button>
                                </Form>
                            </div>
                        </div>
                    </aside>
                )}

                {/* Main workspace panel */}
                <main
                    className={cn(
                        'relative flex min-w-0 flex-1 flex-col gap-5 bg-card px-5 pt-3 md:rounded-xl md:px-7 md:pt-6 md:shadow-sheet lg:px-8',
                        user
                            ? 'pb-[calc(7rem+env(safe-area-inset-bottom))] max-md:has-data-selecting:pb-0 md:pb-8'
                            : 'max-w-3xl pb-10',
                    )}
                >
                    {!user && (
                        <div className="hidden md:block">
                            <Link href="/" className="flex w-fit rounded-sm">
                                <Wordmark />
                            </Link>
                        </div>
                    )}
                    <PhoneActionSlot value={opening === undefined ? actionSlot : null}>
                        <PhoneBarSlot value={barSlot}>
                            <div ref={contentRef} className="contents" inert={opening !== undefined}>
                                {action && (
                                    <div className="flex flex-wrap items-center gap-2 md:justify-end">{action}</div>
                                )}
                                {children}
                            </div>
                        </PhoneBarSlot>
                    </PhoneActionSlot>
                    {opening !== undefined && (
                        // Covers the page instead of replacing it, so its scroll position survives for going back.
                        <div className="absolute inset-0 z-20 bg-card px-5 pt-3 md:rounded-xl md:px-7 md:pt-6 lg:px-8">
                            <div className="sticky top-16 md:top-8.5">
                                <PagePlaceholder title={navItems.find((item) => item.href === opening)?.label} />
                            </div>
                        </div>
                    )}
                </main>
            </div>

            {user && (
                // Hidden while files are selected, when the bar for them takes this place.
                <div className="pointer-events-none fixed inset-x-0 bottom-0 z-30 bg-linear-to-t from-card from-40% px-4 pt-10 pb-[max(1rem,calc(env(safe-area-inset-bottom)-0.5rem))] group-has-data-selecting/shell:hidden md:hidden">
                    <div className="pointer-events-auto flex gap-2.5">
                        <nav
                            aria-label="Mobile navigation"
                            className="grid flex-1 grid-cols-4 rounded-full bg-glass p-1 shadow-float"
                        >
                            {navItems.map((item) => {
                                const Icon = item.icon;
                                const isActive = active === item.key;
                                return (
                                    <Link
                                        key={item.key}
                                        href={item.href}
                                        aria-current={isActive ? 'page' : undefined}
                                        className={cn(
                                            'flex min-h-13.5 flex-col items-center justify-center gap-1 rounded-full text-nav font-medium transition-colors select-none [-webkit-touch-callout:none] active:bg-muted',
                                            isActive ? 'bg-muted text-primary' : 'text-foreground',
                                        )}
                                    >
                                        <Icon aria-hidden="true" className="size-5.5" />
                                        <span className="truncate">{item.label}</span>
                                    </Link>
                                );
                            })}
                        </nav>
                        <div ref={setActionSlot} className="contents" />
                    </div>
                </div>
            )}
        </div>
    );
}
