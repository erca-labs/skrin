import { fireEvent, render, screen, within } from '@testing-library/react';
import { beforeEach, expect, test, vi } from 'vitest';

const { router } = vi.hoisted(() => ({ router: { put: vi.fn(), delete: vi.fn(), post: vi.fn() } }));

vi.mock('@inertiajs/react', () => ({
    Link: ({ children, href, ...props }: React.AnchorHTMLAttributes<HTMLAnchorElement> & { href: string }) => (
        <a href={href} {...props}>
            {children}
        </a>
    ),
    router,
    usePage: () => ({ props: { user: { name: 'Pat', role: 'owner' } } }),
}));

import People, { type PendingInvite, type Person } from './People';

const owner = { id: 1, name: 'Pat', role: 'owner' };

const people: Person[] = [
    {
        id: 1,
        name: 'Pat',
        email: 'pat@family.local',
        role: 'owner',
        blocked_at: null,
        private_folders: 1,
        shared_folders: 1,
        devices: 1,
    },
    {
        id: 2,
        name: 'Alex',
        email: 'alex@family.local',
        role: 'member',
        blocked_at: null,
        private_folders: 2,
        shared_folders: 1,
        devices: 2,
    },
    {
        id: 3,
        name: 'Sam',
        email: 'sam@family.local',
        role: 'member',
        blocked_at: '2026-12-27T10:00:00Z',
        private_folders: 1,
        shared_folders: 0,
        devices: 0,
    },
];

const invites: PendingInvite[] = [
    { id: 7, email: 'kim@family.local', folder_name: null, invited_by: 'Pat', expires_at: '2027-01-03T10:00:00Z' },
];

beforeEach(() => {
    router.post.mockReset();
    router.delete.mockReset();
});

/** Opens the "···" menu of a row. */
function openMenu(name: string) {
    const trigger = screen.getByRole('button', { name: `Actions for ${name}` });
    fireEvent.pointerDown(trigger, { button: 0, ctrlKey: false, pointerType: 'mouse' });
}

test('lists everyone with their role and storage, and the invites waiting', () => {
    render(<People user={owner} people={people} invites={invites} storage={{ 1: 2048, 2: 300, 3: 0 }} />);

    const rows = screen.getAllByRole('row');
    expect(within(rows[1]).getAllByText('pat@family.local')[0]).toBeInTheDocument();
    expect(within(rows[1]).getByText('You')).toBeInTheDocument();
    expect(within(rows[2]).getAllByText('300 B').length).toBeGreaterThan(0);
    expect(within(rows[3]).getAllByText('Blocked').length).toBeGreaterThan(0);
    // You can't block or remove yourself from here.
    expect(screen.queryByRole('button', { name: 'Actions for Pat' })).not.toBeInTheDocument();

    expect(screen.getByText('Waiting for an answer')).toBeInTheDocument();
    expect(screen.getByText('kim@family.local')).toBeInTheDocument();
    expect(screen.getByText(/^Works until/)).toBeInTheDocument();
});

test('says sizes are being counted until they load', () => {
    render(<People user={owner} people={people} invites={[]} />);

    expect(screen.getAllByText('Counting…')).toHaveLength(3);
    expect(screen.queryByText('Waiting for an answer')).not.toBeInTheDocument();
});

test('explains an empty server', () => {
    render(<People user={owner} people={people.slice(0, 1)} invites={[]} storage={{ 1: 0 }} />);

    expect(screen.getByText('Nobody else has an account yet')).toBeInTheDocument();
});

test('shows a new invite link once, and invites by email', () => {
    render(
        <People
            user={owner}
            people={people}
            invites={invites}
            inviteUrl="/invites/secret-token"
            inviteFor="kim@family.local"
        />,
    );

    expect(screen.getByText('Invite link for kim@family.local')).toBeInTheDocument();
    expect(screen.getByText(/\/invites\/secret-token$/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Invite someone' }));
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'nova@family.local' } });
    fireEvent.click(screen.getByRole('button', { name: 'Create invite link' }));

    expect(router.post).toHaveBeenCalledWith('/people/invites', { email: 'nova@family.local' }, expect.anything());
});

test('blocking says what stops, and unblocking is one step', () => {
    render(<People user={owner} people={people} invites={[]} storage={{}} />);

    openMenu('Alex');
    fireEvent.click(screen.getByRole('menuitem', { name: 'Block…' }));
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByText('Block Alex?')).toBeInTheDocument();
    expect(within(dialog).getByText(/Their 2 devices stop syncing/)).toBeInTheDocument();
    expect(within(dialog).getByText(/links they made are paused/)).toBeInTheDocument();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Block Alex' }));
    expect(router.post).toHaveBeenCalledWith('/people/block/2', {}, expect.anything());
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));

    openMenu('Sam');
    fireEvent.click(screen.getByRole('menuitem', { name: 'Unblock' }));
    expect(router.delete).toHaveBeenCalledWith('/people/block/3', expect.anything());
});

test('removing says what stays private and what the others keep', () => {
    render(<People user={owner} people={people} invites={[]} storage={{}} />);

    openMenu('Alex');
    fireEvent.click(screen.getByRole('menuitem', { name: 'Remove…' }));
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByText(/You can undo this for 30 days/)).toBeInTheDocument();
    expect(within(dialog).getByText(/2 private folders stay private.*not even you/)).toBeInTheDocument();
    expect(within(dialog).getByText(/shared folder stays with the others in it/)).toBeInTheDocument();

    fireEvent.click(within(dialog).getByRole('button', { name: 'Remove Alex' }));
    expect(router.delete).toHaveBeenCalledWith('/people/2', expect.anything());
});

test('someone removed can be brought back until they are deleted for good', () => {
    render(
        <People
            user={owner}
            people={people.slice(0, 1)}
            removed={[
                {
                    id: 2,
                    name: 'Alex',
                    email: 'alex@family.local',
                    deleted_for_good_at: '2027-01-26T10:00:00Z',
                    private_folders: 2,
                },
            ]}
            invites={[]}
            storage={{ 1: 0, 2: 300 }}
        />,
    );

    expect(screen.getByText(/Will be deleted for good on .*, with 2 private folders \(300 B\)/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Undo removing Alex' }));
    expect(router.post).toHaveBeenCalledWith('/people/restore/2', {}, expect.anything());
});

test('makes a reset link from the menu, and not for someone blocked', () => {
    render(<People user={owner} people={people} invites={[]} />);

    openMenu('Alex');
    fireEvent.click(screen.getByRole('menuitem', { name: 'Make reset link' }));
    expect(router.post).toHaveBeenCalledWith('/people/reset-links', { user_id: 2 }, expect.anything());

    openMenu('Sam');
    expect(screen.queryByRole('menuitem', { name: 'Make reset link' })).not.toBeInTheDocument();
});

test('shows a new reset link once, and revokes unused ones', () => {
    render(
        <People
            user={owner}
            people={people}
            invites={[]}
            resetLinks={[
                { id: 7, user_id: 2, name: 'Alex', email: 'alex@family.local', expires_at: '2026-12-28T14:05:00Z' },
            ]}
            resetUrl="/reset/secret-token"
            resetFor="Alex"
        />,
    );

    expect(screen.getByText('Reset link for Alex')).toBeInTheDocument();
    expect(screen.getByText(/\/reset\/secret-token$/)).toBeInTheDocument();
    openMenu('the reset link for Alex');
    fireEvent.click(screen.getByRole('menuitem', { name: 'Turn off link' }));
    expect(router.delete).toHaveBeenCalledWith('/people/reset-links/7', expect.anything());
});
