import { router } from '@inertiajs/react';
import {
    BanIcon,
    KeyRoundIcon,
    Link2OffIcon,
    UserMinusIcon,
    UserPlusIcon,
    UserRoundCheckIcon,
    UsersIcon,
} from 'lucide-react';
import { type FormEvent, type ReactNode, useState } from 'react';

import { AdminHeader } from '@/components/AdminHeader';
import { EmptyState } from '@/components/EmptyState';
import { OneTimeLink } from '@/components/OneTimeLink';
import { PhoneAction } from '@/components/PhoneAction';
import { RowLabel } from '@/components/RowLabel';
import { RowMenu } from '@/components/RowMenu';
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
import { DropdownMenuItem, DropdownMenuSeparator } from '@/components/ui/dropdown-menu';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { appLayout } from '@/layouts/AppLayout';
import { formatBytes, formatDate, formatDateTime } from '@/lib/format';
import { cn } from '@/lib/utils';

export interface Person {
    id: number;
    name: string;
    email: string;
    role: string;
    blocked_at: string | null;
    private_folders: number;
    shared_folders: number;
    devices: number;
}

/** Someone removed less than 30 days ago, who can still be brought back. */
export interface RemovedPerson {
    id: number;
    name: string;
    email: string;
    deleted_for_good_at: string;
    /** How many private folders wait to be deleted. The server never says which. */
    private_folders: number;
}

export interface PendingInvite {
    id: number;
    email: string;
    folder_name: string | null;
    invited_by: string;
    expires_at: string;
}

export interface ResetLink {
    id: number;
    user_id: number;
    name: string;
    email: string;
    expires_at: string;
}

interface Props {
    user: {
        id: number;
        name: string;
        role: string;
    };
    people: Person[];
    removed?: RemovedPerson[];
    invites: PendingInvite[];
    /** Bytes in the folders each person owns, by their ID. Loads after the page. */
    storage?: Record<string, number>;
    notice?: string;
    /** A new invite link, shown once. */
    inviteUrl?: string;
    inviteFor?: string;
    /** Links nobody has used yet. */
    resetLinks?: ResetLink[];
    /** A new reset link, shown once. */
    resetUrl?: string;
    resetFor?: string;
}

function plural(count: number, one: string, many: string) {
    return `${count} ${count === 1 ? one : many}`;
}

function roleLabel(person: Person) {
    return person.role === 'owner' ? 'Owner' : 'Member';
}

export default function People({
    user,
    people,
    removed = [],
    invites,
    storage,
    notice,
    inviteUrl,
    inviteFor,
    resetLinks = [],
    resetUrl,
    resetFor,
}: Props) {
    const [inviteOpen, setInviteOpen] = useState(false);
    const [blocking, setBlocking] = useState<Person | null>(null);
    const [removing, setRemoving] = useState<Person | null>(null);
    const [resetError, setResetError] = useState<string | undefined>();
    const others = people.filter((person) => person.id !== user.id);

    function makeResetLink(person: Person) {
        // The link shows at the top, so the page goes there.
        router.post(
            '/people/reset-links',
            { user_id: person.id },
            {
                onStart: () => setResetError(undefined),
                onError: (errors) => setResetError(errors.user_id ?? 'Could not make the reset link. Try again.'),
            },
        );
    }

    return (
        <>
            <AdminHeader
                active="people"
                action={
                    <Button className="max-md:hidden" onClick={() => setInviteOpen(true)}>
                        <UserPlusIcon aria-hidden="true" />
                        Invite someone
                    </Button>
                }
            />
            <PhoneAction>
                <Button variant="round" aria-label="Invite someone" onClick={() => setInviteOpen(true)}>
                    <UserPlusIcon aria-hidden="true" />
                </Button>
            </PhoneAction>

            {notice && (
                <Alert role="status">
                    <p className="text-sm">{notice}</p>
                </Alert>
            )}

            {inviteUrl && (
                <OneTimeLink title={`Invite link for ${inviteFor ?? 'them'}`} href={inviteUrl}>
                    Shown once. Send it to them yourself. It works once, for 7 days.
                </OneTimeLink>
            )}

            {resetUrl && (
                <OneTimeLink title={`Reset link for ${resetFor ?? 'them'}`} href={resetUrl}>
                    Shown once. Send it to them yourself so they can set a new password. It works once, for 24 hours,
                    and signs them out on every other device.
                </OneTimeLink>
            )}

            {resetError && (
                <Alert variant="down" role="alert">
                    <p className="text-sm">{resetError}</p>
                </Alert>
            )}

            <section className="grid min-w-0 gap-3">
                <Table>
                    <TableHeader className="max-md:hidden">
                        <TableRow>
                            <TableHead>Name</TableHead>
                            <TableHead className="max-lg:hidden">Email</TableHead>
                            <TableHead>Role</TableHead>
                            <TableHead data-numeric>Storage used</TableHead>
                            {others.length > 0 && (
                                <TableHead>
                                    <span className="sr-only">Actions</span>
                                </TableHead>
                            )}
                        </TableRow>
                    </TableHeader>
                    <TableBody>
                        {people.map((person) => {
                            const used = storage?.[person.id];
                            const isYou = person.id === user.id;

                            return (
                                <TableRow key={person.id}>
                                    <TableCell className="w-full max-w-0 lg:w-2/5">
                                        <RowLabel
                                            name={person.name}
                                            tag={
                                                <>
                                                    {isYou && (
                                                        <span className="shrink-0 text-sm font-normal text-muted-foreground">
                                                            You
                                                        </span>
                                                    )}
                                                    {person.blocked_at && <BlockedLabel className="md:hidden" />}
                                                </>
                                            }
                                            factsClassName="lg:hidden"
                                        >
                                            <span>{person.email}</span>
                                            {person.role === 'owner' && <span className="md:hidden">Owner</span>}
                                        </RowLabel>
                                    </TableCell>
                                    <TableCell className="w-3/5 max-w-0 truncate text-sm text-muted-foreground max-lg:hidden">
                                        {person.email}
                                    </TableCell>
                                    <TableCell className="text-sm whitespace-nowrap text-muted-foreground max-md:hidden">
                                        <span className="flex items-center gap-2">
                                            {roleLabel(person)}
                                            {person.blocked_at && <BlockedLabel />}
                                        </span>
                                    </TableCell>
                                    <TableCell data-numeric>
                                        {used === undefined ? (
                                            <span aria-busy="true">Counting…</span>
                                        ) : (
                                            formatBytes(used)
                                        )}
                                    </TableCell>
                                    {others.length > 0 && (
                                        <TableCell className="w-0 text-right max-md:pl-0">
                                            {!isYou && (
                                                <RowMenu name={person.name} className="max-md:-mr-3">
                                                    {!person.blocked_at && (
                                                        <DropdownMenuItem onSelect={() => makeResetLink(person)}>
                                                            <KeyRoundIcon aria-hidden="true" />
                                                            Make reset link
                                                        </DropdownMenuItem>
                                                    )}
                                                    {person.blocked_at ? (
                                                        <DropdownMenuItem
                                                            onSelect={() =>
                                                                router.delete(`/people/block/${person.id}`, {
                                                                    preserveScroll: true,
                                                                })
                                                            }
                                                        >
                                                            <UserRoundCheckIcon aria-hidden="true" />
                                                            Unblock
                                                        </DropdownMenuItem>
                                                    ) : (
                                                        <DropdownMenuItem onSelect={() => setBlocking(person)}>
                                                            <BanIcon aria-hidden="true" />
                                                            Block…
                                                        </DropdownMenuItem>
                                                    )}
                                                    <DropdownMenuSeparator />
                                                    <DropdownMenuItem onSelect={() => setRemoving(person)}>
                                                        <UserMinusIcon aria-hidden="true" />
                                                        Remove…
                                                    </DropdownMenuItem>
                                                </RowMenu>
                                            )}
                                        </TableCell>
                                    )}
                                </TableRow>
                            );
                        })}
                    </TableBody>
                </Table>

                {others.length === 0 && (
                    <EmptyState icon={UsersIcon} title="Nobody else has an account yet">
                        Choose Invite someone to make a link for a family member. You can also invite people from a
                        shared folder&rsquo;s People.
                    </EmptyState>
                )}
            </section>

            {invites.length > 0 && (
                <section className="mt-3 grid min-w-0 gap-1">
                    <h2>Waiting for an answer</h2>
                    <ul className="grid">
                        {invites.map((invite) => (
                            <OtherRow key={invite.id}>
                                <RowLabel name={invite.email}>
                                    <span>Works until {formatDate(invite.expires_at)}</span>
                                    {invite.folder_name && <span>To {invite.folder_name}</span>}
                                    {invite.invited_by && invite.invited_by !== user.name && (
                                        <span>From {invite.invited_by}</span>
                                    )}
                                </RowLabel>
                                <RowMenu className="max-md:-mr-3" name={`the invite for ${invite.email}`}>
                                    <DropdownMenuItem
                                        onSelect={() =>
                                            router.delete(`/people/invites/${invite.id}`, { preserveScroll: true })
                                        }
                                    >
                                        <UserMinusIcon aria-hidden="true" />
                                        Cancel invite
                                    </DropdownMenuItem>
                                </RowMenu>
                            </OtherRow>
                        ))}
                    </ul>
                </section>
            )}

            {resetLinks.length > 0 && (
                <section className="mt-3 grid min-w-0 gap-1">
                    <h2>Unused reset links</h2>
                    <ul className="grid">
                        {resetLinks.map((link) => (
                            <OtherRow key={link.id}>
                                <RowLabel name={link.name}>
                                    <span>Works until {formatDateTime(link.expires_at)}</span>
                                </RowLabel>
                                <RowMenu className="max-md:-mr-3" name={`the reset link for ${link.name}`}>
                                    <DropdownMenuItem
                                        onSelect={() =>
                                            router.delete(`/people/reset-links/${link.id}`, { preserveScroll: true })
                                        }
                                    >
                                        <Link2OffIcon aria-hidden="true" />
                                        Turn off link
                                    </DropdownMenuItem>
                                </RowMenu>
                            </OtherRow>
                        ))}
                    </ul>
                </section>
            )}

            {removed.length > 0 && (
                <section className="mt-3 grid min-w-0 gap-1">
                    <h2>Removed</h2>
                    <ul className="grid">
                        {removed.map((person) => (
                            <OtherRow key={person.id}>
                                <RowLabel name={person.name}>
                                    <span>{person.email}</span>
                                    <span className="whitespace-normal">
                                        Will be deleted for good on {formatDate(person.deleted_for_good_at)}
                                        {person.private_folders > 0 &&
                                            `, with ${plural(person.private_folders, 'private folder', 'private folders')}`}
                                        {person.private_folders > 0 &&
                                            storage?.[person.id] !== undefined &&
                                            ` (${formatBytes(storage[person.id])})`}
                                    </span>
                                </RowLabel>
                                <Button
                                    variant="link"
                                    aria-label={`Undo removing ${person.name}`}
                                    onClick={() =>
                                        router.post(`/people/restore/${person.id}`, {}, { preserveScroll: true })
                                    }
                                >
                                    Undo
                                </Button>
                            </OtherRow>
                        ))}
                    </ul>
                </section>
            )}

            <InviteDialog open={inviteOpen} onOpenChange={setInviteOpen} />
            <BlockDialog person={blocking} onClose={() => setBlocking(null)} />
            <RemoveDialog person={removing} onClose={() => setRemoving(null)} />
        </>
    );
}

/** A row in the short lists below the accounts. */
function OtherRow({ children }: { children: ReactNode }) {
    return (
        <li className="flex min-h-16 items-center justify-between gap-3 py-2 max-md:border-b max-md:border-border max-md:last:border-b-0 md:min-h-13 md:py-1">
            {children}
        </li>
    );
}

/** Blocked isn't a sync state, so it's plain text with an icon, not red. */
function BlockedLabel({ className }: { className?: string }) {
    return (
        <span className={cn('inline-flex shrink-0 items-center gap-1 text-sm font-medium text-foreground', className)}>
            <BanIcon aria-hidden="true" className="size-3.5" />
            Blocked
        </span>
    );
}

function InviteDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
    const [email, setEmail] = useState('');
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | undefined>();

    function submit(event: FormEvent) {
        event.preventDefault();
        router.post(
            '/people/invites',
            { email },
            {
                preserveScroll: true,
                onStart: () => {
                    setBusy(true);
                    setError(undefined);
                },
                onError: (errors) => setError(errors.email ?? 'Could not make the invite. Try again.'),
                onSuccess: () => {
                    setEmail('');
                    onOpenChange(false);
                },
                onFinish: () => setBusy(false),
            },
        );
    }

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent>
                <DialogTitle>Invite someone</DialogTitle>
                <DialogDescription>
                    Make a link that lets them create an account with this email. Send it to them yourself. To give them
                    a shared folder too, invite them from that folder&rsquo;s People.
                </DialogDescription>
                <form onSubmit={submit} className="grid gap-4">
                    <Field label="Email" error={error}>
                        {(control) => (
                            <Input
                                type="email"
                                name="email"
                                required
                                placeholder="alex@example.com"
                                value={email}
                                onChange={(event) => setEmail(event.target.value)}
                                {...control}
                            />
                        )}
                    </Field>
                    <DialogFooter>
                        <DialogClose asChild>
                            <Button variant="outline">Cancel</Button>
                        </DialogClose>
                        <Button type="submit" disabled={busy}>
                            {busy ? 'Creating…' : 'Create invite link'}
                        </Button>
                    </DialogFooter>
                </form>
            </DialogContent>
        </Dialog>
    );
}

function BlockDialog({ person, onClose }: { person: Person | null; onClose: () => void }) {
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | undefined>();

    function block() {
        if (!person) return;
        router.post(
            `/people/block/${person.id}`,
            {},
            {
                preserveScroll: true,
                onStart: () => {
                    setBusy(true);
                    setError(undefined);
                },
                onError: (errors) => setError(errors.person ?? 'Could not block them. Try again.'),
                onSuccess: onClose,
                onFinish: () => setBusy(false),
            },
        );
    }

    return (
        <Dialog
            open={person !== null}
            onOpenChange={(open) => {
                if (!open) {
                    setError(undefined);
                    onClose();
                }
            }}
        >
            <DialogContent>
                {person && (
                    <>
                        <DialogTitle>Block {person.name}?</DialogTitle>
                        <DialogDescription>Until you unblock them:</DialogDescription>
                        <ul className="grid list-disc gap-1.5 pl-5 text-sm">
                            <li>They&rsquo;re signed out everywhere and can&rsquo;t sign in.</li>
                            <li>
                                {person.devices > 0
                                    ? `Their ${plural(person.devices, 'device stops', 'devices stop')} syncing.`
                                    : 'Any device they pair stops syncing.'}
                            </li>
                            <li>Share and drop links they made are paused, and invites they sent stop working.</li>
                        </ul>
                        <p className="text-sm text-muted-foreground">
                            Their files and folders stay as they are. Unblocking brings everything back, without pairing
                            devices again.
                        </p>
                        {error && (
                            <p role="alert" className="text-sm font-semibold text-down-text">
                                {error}
                            </p>
                        )}
                        <DialogFooter>
                            <DialogClose asChild>
                                <Button variant="outline">Cancel</Button>
                            </DialogClose>
                            <Button onClick={block} disabled={busy}>
                                {busy ? 'Blocking…' : `Block ${person.name}`}
                            </Button>
                        </DialogFooter>
                    </>
                )}
            </DialogContent>
        </Dialog>
    );
}

function RemoveDialog({ person, onClose }: { person: Person | null; onClose: () => void }) {
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | undefined>();

    function close() {
        setError(undefined);
        onClose();
    }

    function remove() {
        if (!person) return;
        router.delete(`/people/${person.id}`, {
            preserveScroll: true,
            onStart: () => {
                setBusy(true);
                setError(undefined);
            },
            onError: (errors) => setError(errors.person ?? 'Could not remove them. Try again.'),
            onSuccess: close,
            onFinish: () => setBusy(false),
        });
    }

    return (
        <Dialog open={person !== null} onOpenChange={(open) => !open && close()}>
            <DialogContent>
                {person && (
                    <>
                        <DialogTitle>Remove {person.name}?</DialogTitle>
                        <DialogDescription>
                            They&rsquo;re locked out right away. You can undo this for 30 days, and then their account
                            is deleted for good.
                        </DialogDescription>
                        <ul className="grid list-disc gap-1.5 pl-5 text-sm">
                            {person.private_folders > 0 && (
                                <li>
                                    {person.private_folders === 1
                                        ? 'Their private folder stays private, and is'
                                        : `Their ${person.private_folders} private folders stay private, and are`}{' '}
                                    deleted with the account. Nobody else can open{' '}
                                    {person.private_folders === 1 ? 'it' : 'them'}, not even you.
                                </li>
                            )}
                            {person.shared_folders > 0 && (
                                <li>
                                    {person.shared_folders === 1
                                        ? 'Their shared folder stays with the others in it. One of them takes it over after 30 days.'
                                        : `Their ${person.shared_folders} shared folders stay with the others in them. One of them takes each over after 30 days.`}
                                </li>
                            )}
                            <li>
                                Their devices stop syncing, and share and drop links they made stop working. Invites
                                they sent are cancelled.
                            </li>
                        </ul>
                        {error && (
                            <p role="alert" className="text-sm font-semibold text-down-text">
                                {error}
                            </p>
                        )}
                        <DialogFooter>
                            <DialogClose asChild>
                                <Button variant="outline">Cancel</Button>
                            </DialogClose>
                            <Button onClick={remove} disabled={busy}>
                                {busy ? 'Removing…' : `Remove ${person.name}`}
                            </Button>
                        </DialogFooter>
                    </>
                )}
            </DialogContent>
        </Dialog>
    );
}

People.layout = appLayout('admin');
