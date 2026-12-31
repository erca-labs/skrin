import { fireEvent, render, screen, within } from '@testing-library/react';
import { expect, test } from 'vitest';

import Home from '@/pages/Home';

test('renders the user folders with access roles and storage sizes', () => {
    render(
        <Home
            user={{ name: 'Pat', role: 'owner' }}
            folders={[
                { id: 1, name: 'My files', kind: 'personal', role: 'editor', mine: true, can_trash: true },
                { id: 2, name: 'Summer 2026', kind: 'shared', role: 'viewer', mine: false, can_trash: false },
            ]}
            stats={{
                sizes: { 1: 1500, 2: 2_000_000 },
                conflicts_count: 1,
                storage: {
                    total_bytes: 2_001_500,
                    disk_free_bytes: 10_000_000_000,
                    disk_total_bytes: 50_000_000_000,
                },
            }}
        />,
    );

    expect(screen.getByRole('heading', { name: 'Folders' })).toBeInTheDocument();
    expect(screen.getByText('My files')).toBeInTheDocument();
    expect(screen.getByText('Summer 2026')).toBeInTheDocument();
    expect(screen.getAllByText('Private').length).toBeGreaterThan(0);
    expect(screen.getAllByText('Shared, view only').length).toBeGreaterThan(0);
    expect(screen.getByText(/used$/)).toBeInTheDocument();
    expect(screen.getByText(/free on server$/)).toBeInTheDocument();
    expect(screen.getByText('1 file has two versions.')).toBeInTheDocument();
    expect(screen.getByRole('cell', { name: '1.9 MB' })).toBeInTheDocument();
});

test('shows the folders while the server is still counting them', () => {
    const user = { name: 'Pat', role: 'owner' };
    const folders = [
        { id: 1, name: 'My files', kind: 'personal', role: 'editor', mine: true, can_trash: true } as const,
    ];
    const { rerender } = render(<Home user={user} folders={folders} />);

    expect(screen.getByText('My files')).toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent('Adding up sizes…');

    rerender(
        <Home
            user={user}
            folders={folders}
            stats={{
                sizes: { 1: 1500 },
                storage: {
                    total_bytes: 1500,
                },
                conflicts_count: 2,
            }}
        />,
    );

    expect(screen.queryByText('Adding up sizes…')).not.toBeInTheDocument();
    expect(screen.getByRole('cell', { name: '1.5 KB' })).toBeInTheDocument();
    expect(screen.getByText('2 files have two versions.')).toBeInTheDocument();
});

test('lets a member choose private or shared for a new folder', () => {
    render(
        <Home
            user={{ name: 'Alex', role: 'member' }}
            folders={[{ id: 1, name: 'My files', kind: 'personal', role: 'editor', mine: true, can_trash: true }]}
        />,
    );

    fireEvent.click(screen.getByRole('button', { name: 'New folder' }));

    const dialog = screen.getByRole('dialog', { name: 'New folder' });
    const access = within(dialog).getByRole('combobox', { name: 'Access' });
    expect(access).toHaveValue('personal');
    expect(within(access).getByRole('option', { name: 'Shared (invite people inside)' })).toBeInTheDocument();
});

test('moves a folder to Trash after saying what stops, and only where you may', () => {
    const { rerender } = render(
        <Home
            user={{ name: 'Pat', role: 'owner' }}
            folders={[
                { id: 1, name: 'My files', kind: 'personal', role: 'editor', mine: true, can_trash: true },
                { id: 2, name: 'Family', kind: 'shared', role: 'editor', mine: false, can_trash: true },
                { id: 3, name: 'House', kind: 'shared', role: 'editor', mine: false, can_trash: false },
            ]}
        />,
    );
    const open = (name: string) => {
        fireEvent.keyDown(screen.getByRole('button', { name: `Actions for ${name}` }), { key: 'Enter' });
        fireEvent.click(screen.getByRole('menuitem', { name: 'Move to Trash…' }));

        return screen.getByRole('dialog', { name: `Move ${name} to Trash?` });
    };

    expect(screen.queryByRole('button', { name: 'Actions for House' })).not.toBeInTheDocument();

    const mine = open('My files');
    expect(mine).toHaveTextContent('You can restore it for 30 days');
    expect(mine).not.toHaveTextContent('Nobody in it');
    expect(within(mine).getByRole('button', { name: 'Move to Trash' }).closest('form')).toHaveAttribute(
        'action',
        '/folders/1',
    );
    fireEvent.click(within(mine).getByRole('button', { name: 'Cancel' }));

    const theirs = open('Family');
    expect(theirs).toHaveTextContent('Only the person who made it can restore it.');
    expect(theirs).toHaveTextContent('Nobody in it can open it any more.');

    rerender(
        <Home user={{ name: 'Pat', role: 'owner' }} folders={[]} notice="Moved My files to Trash." noticeInTrash />,
    );
    expect(screen.getByText('Moved My files to Trash.')).toBeInTheDocument();
    expect(screen.getByText('Open Trash')).toHaveAttribute('href', '/trash');
});
