import { router } from '@inertiajs/react';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { useState } from 'react';
import { afterEach, expect, test, vi } from 'vitest';

// Each test starts without a search kept in the browser's history.
vi.mock('@inertiajs/react', async (importOriginal) => ({
    ...(await importOriginal<typeof import('@inertiajs/react')>()),
    useRemember: (initial: string) => useState(initial),
}));

import Folder, { type Entry } from '@/pages/Folder';

const entries: Entry[] = [
    {
        name: 'Trips',
        path: 'Trips',
        kind: 'dir',
        size: 0,
        modified_at: '2026-12-20T10:00:00Z',
        preview_kind: '',
    },
    {
        name: 'Passport.pdf',
        path: 'Passport.pdf',
        kind: 'file',
        size: 1800000,
        modified_at: '2026-12-21T10:00:00Z',
        preview_kind: 'pdf',
    },
];

function openMenu(name: string) {
    fireEvent.keyDown(screen.getByRole('button', { name: `Actions for ${name}` }), { key: 'Enter' });
}

/** The menu with everything that can be done with the open folder. */
function openFolderMenu(name: string) {
    fireEvent.keyDown(screen.getByRole('button', { name: `More for ${name}` }), { key: 'Enter' });
}

/** Without it the window is as wide as a computer's, with room for the open file beside the list. */
function onPhone() {
    vi.stubGlobal('matchMedia', () => ({
        matches: false,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
    }));
}

afterEach(() => vi.unstubAllGlobals());

test('filters entries and toggles grid view', () => {
    window.localStorage.clear();
    render(
        <Folder
            user={{ name: 'Pat', role: 'owner' }}
            folder={{ id: 1, name: 'My files', kind: 'personal' }}
            role="editor"
            currentPath=""
            breadcrumbs={[]}
            entries={entries}
        />,
    );

    expect(screen.getByText('Trips')).toBeInTheDocument();
    expect(screen.getByText('Passport.pdf')).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText('Search My files'), { target: { value: 'pass' } });
    expect(screen.queryByText('Trips')).not.toBeInTheDocument();
    expect(screen.getByText('Passport.pdf')).toBeInTheDocument();

    openFolderMenu('My files');
    fireEvent.click(screen.getByRole('menuitemradio', { name: 'Grid' }));
    expect(window.localStorage.getItem('skrin.view')).toBe('grid');
});

test('hides editing actions for viewers', () => {
    render(
        <Folder
            user={{ name: 'Alex', role: 'member' }}
            folder={{ id: 2, name: 'Family', kind: 'shared' }}
            role="viewer"
            currentPath=""
            breadcrumbs={[]}
            entries={entries}
        />,
    );

    expect(screen.queryByRole('button', { name: 'New folder' })).not.toBeInTheDocument();

    openMenu('Passport.pdf');
    expect(screen.getByRole('menuitem', { name: 'Download' })).toBeInTheDocument();
    expect(screen.queryByRole('menuitem', { name: 'Rename' })).not.toBeInTheDocument();
    expect(screen.queryByRole('menuitem', { name: 'Move to Trash' })).not.toBeInTheDocument();
});

test('viewers download a directory as a ZIP from its menu', () => {
    render(
        <Folder
            user={{ name: 'Alex', role: 'member' }}
            folder={{ id: 2, name: 'Family', kind: 'shared' }}
            role="viewer"
            currentPath=""
            breadcrumbs={[]}
            entries={entries}
        />,
    );

    openMenu('Trips');
    const download = screen.getByRole('menuitem', { name: /^Download/ });
    expect(download).toHaveAttribute('href', '/folders/2/download?path=Trips');
    expect(within(download).getByText('ZIP')).toBeInTheDocument();
    expect(screen.queryByRole('menuitem', { name: 'Preview' })).not.toBeInTheDocument();
});

test('a file download has no ZIP hint', () => {
    render(
        <Folder
            user={{ name: 'Pat', role: 'owner' }}
            folder={{ id: 1, name: 'My files', kind: 'personal' }}
            role="editor"
            currentPath=""
            breadcrumbs={[]}
            entries={entries}
        />,
    );

    openMenu('Passport.pdf');
    const download = screen.getByRole('menuitem', { name: 'Download' });
    expect(download).toHaveAttribute('href', '/folders/1/download?path=Passport.pdf');
    expect(within(download).queryByText('ZIP')).not.toBeInTheDocument();
});

test('shares a single file from the default list view', () => {
    window.localStorage.clear();
    render(
        <Folder
            user={{ name: 'Pat', role: 'owner' }}
            folder={{ id: 1, name: 'My files', kind: 'personal' }}
            role="editor"
            currentPath=""
            breadcrumbs={[]}
            entries={entries}
        />,
    );

    openMenu('Passport.pdf');
    fireEvent.click(screen.getByRole('menuitem', { name: 'Share link' }));
    expect(screen.getByRole('dialog', { name: 'Share Passport.pdf' })).toBeInTheDocument();
});

test('shows total size limit selector when creating a drop link', () => {
    window.localStorage.clear();
    render(
        <Folder
            user={{ name: 'Pat', role: 'owner' }}
            folder={{ id: 1, name: 'My files', kind: 'personal' }}
            role="editor"
            currentPath=""
            breadcrumbs={[]}
            entries={entries}
        />,
    );

    openFolderMenu('My files');
    fireEvent.click(screen.getByRole('menuitem', { name: 'Share link' }));
    expect(screen.getByRole('dialog', { name: 'Share My files' })).toBeInTheDocument();
    expect(screen.queryByLabelText('Total size limit')).not.toBeInTheDocument();

    fireEvent.change(screen.getByLabelText('Link type'), { target: { value: 'drop' } });
    const limitSelect = screen.getByLabelText('Total size limit') as HTMLSelectElement;
    expect(limitSelect).toBeInTheDocument();
    expect(limitSelect.value).toBe(String(5 * 1024 * 1024 * 1024));
});

test('opens a file that has no preview', () => {
    window.localStorage.clear();
    render(
        <Folder
            user={{ name: 'Pat', role: 'owner' }}
            folder={{ id: 1, name: 'My files', kind: 'personal' }}
            role="editor"
            currentPath=""
            breadcrumbs={[]}
            entries={[{ ...entries[1], name: 'Budget.xlsx', path: 'Budget.xlsx', preview_kind: '' }]}
        />,
    );

    fireEvent.click(screen.getByText('Budget.xlsx'));
    expect(screen.getByRole('complementary', { name: 'Budget.xlsx' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Preview' })).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Download' })).toHaveAttribute(
        'href',
        '/folders/1/download?path=Budget.xlsx',
    );
});

test('lets a member manage people in a shared folder they made', () => {
    render(
        <Folder
            user={{ id: 2, name: 'Alex', role: 'member' }}
            folder={{ id: 7, name: 'Alex Shared', kind: 'shared' }}
            role="editor"
            currentPath=""
            breadcrumbs={[]}
            entries={entries}
            canManageMembers
            members={[
                { user_id: 2, name: 'Alex', email: 'alex@family.local', role: 'editor' },
                { user_id: 3, name: 'Sam', email: 'sam@family.local', role: 'viewer' },
            ]}
            allUsers={[
                { id: 2, name: 'Alex' },
                { id: 3, name: 'Sam' },
                { id: 4, name: 'Nova' },
            ]}
            pendingInvites={[{ id: 1, email: 'kim@family.local', folder_role: 'viewer' }]}
        />,
    );

    fireEvent.click(screen.getByRole('button', { name: 'Manage people' }));

    const dialog = screen.getByRole('dialog', { name: 'People in Alex Shared' });
    expect(within(dialog).queryByRole('button', { name: 'Remove Alex' })).not.toBeInTheDocument();
    expect(within(dialog).getByRole('button', { name: 'Remove Sam' })).toBeInTheDocument();
    expect(within(dialog).queryByRole('combobox', { name: 'Access for Alex' })).not.toBeInTheDocument();
    const access = within(dialog).getByRole('combobox', { name: 'Access for Sam' });
    expect(access).toHaveValue('viewer');
    const post = vi.spyOn(router, 'post').mockImplementation(() => undefined);
    fireEvent.change(access, { target: { value: 'editor' } });
    expect(post).toHaveBeenCalledWith('/folders/7/members', { user_id: 3, role: 'editor' }, expect.anything());
    post.mockRestore();

    // Only people who aren't in the folder can be added.
    const add = within(dialog).getByRole('combobox', { name: 'Someone with an account' });
    expect(within(add).getAllByRole('option')).toHaveLength(1);
    expect(within(add).getByRole('option', { name: 'Nova' })).toBeInTheDocument();
    expect(within(dialog).getByRole('button', { name: 'Add person' })).toBeInTheDocument();
    expect(within(dialog).getByRole('button', { name: 'Create invite link' })).toBeInTheDocument();
    expect(within(dialog).getByRole('button', { name: 'Cancel invite for kim@family.local' })).toBeInTheDocument();
});

test('hides people management in a shared folder a member was only added to', () => {
    render(
        <Folder
            user={{ id: 2, name: 'Alex', role: 'member' }}
            folder={{ id: 4, name: 'House', kind: 'shared' }}
            role="editor"
            currentPath=""
            breadcrumbs={[]}
            entries={entries}
            canManageMembers={false}
        />,
    );

    expect(screen.queryByRole('button', { name: 'Manage people' })).not.toBeInTheDocument();
});

test('a click anywhere on a row opens it, but not its other controls', () => {
    window.localStorage.clear();
    render(
        <Folder
            user={{ name: 'Pat', role: 'owner' }}
            folder={{ id: 1, name: 'My files', kind: 'personal' }}
            role="editor"
            currentPath=""
            breadcrumbs={[]}
            entries={entries}
        />,
    );
    const row = screen.getByText('Passport.pdf').closest('tr');
    if (!row) {
        throw new Error('The file is not in a row');
    }

    fireEvent.click(within(row).getByRole('button', { name: 'Actions for Passport.pdf' }));
    expect(screen.queryByRole('complementary')).not.toBeInTheDocument();

    fireEvent.click(row.cells[row.cells.length - 2]);
    expect(screen.getByRole('complementary', { name: 'Passport.pdf' })).toBeInTheDocument();
});

test('says there are no matches only once the search has answered', async () => {
    window.localStorage.clear();
    let answer: (response: Response) => void = () => undefined;
    vi.stubGlobal(
        'fetch',
        vi.fn(() => new Promise<Response>((resolve) => (answer = resolve))),
    );
    render(
        <Folder
            user={{ name: 'Pat', role: 'owner' }}
            folder={{ id: 1, name: 'My files', kind: 'personal' }}
            role="editor"
            currentPath=""
            breadcrumbs={[]}
            entries={entries}
        />,
    );
    const search = screen.getByLabelText('Search My files');

    fireEvent.change(search, { target: { value: 'zebra' } });
    expect(screen.queryByText('No matching files')).not.toBeInTheDocument();
    await waitFor(() => expect(fetch).toHaveBeenCalledOnce());
    answer(new Response(JSON.stringify({ entries: [] })));
    expect(await screen.findByText('No matching files')).toBeInTheDocument();

    fireEvent.change(search, { target: { value: 'zebras' } });
    await waitFor(() => expect(fetch).toHaveBeenCalledTimes(2));
    answer(new Response('', { status: 500 }));
    expect(await screen.findByText('Could not search this folder')).toBeInTheDocument();
    vi.unstubAllGlobals();
});

const listing: Entry[] = [
    { ...entries[0], name: 'Album 2', path: 'Album 2', modified_at: '2026-12-01T10:00:00Z' },
    { ...entries[0], name: 'Album 10', path: 'Album 10', modified_at: '2026-12-02T10:00:00Z' },
    { ...entries[1], name: 'a.pdf', path: 'a.pdf', size: 20, modified_at: '2026-12-03T10:00:00Z' },
    { ...entries[1], name: 'b.pdf', path: 'b.pdf', size: 30, modified_at: '2026-12-05T10:00:00Z' },
    { ...entries[1], name: 'c.pdf', path: 'c.pdf', size: 10, modified_at: '2026-12-04T10:00:00Z' },
];

function renderListing() {
    return render(
        <Folder
            user={{ name: 'Pat', role: 'owner' }}
            folder={{ id: 1, name: 'My files', kind: 'personal' }}
            role="editor"
            currentPath=""
            breadcrumbs={[]}
            entries={listing}
            sizes={{ total: 560, dirs: { 'Album 2': 100, 'Album 10': 400 } }}
        />,
    );
}

function listedNames() {
    return screen
        .getAllByRole('button', { name: /^Actions for / })
        .map((button) => button.getAttribute('aria-label')?.replace('Actions for ', ''));
}

test('clicking a heading sorts by it, and clicking again turns the order around', () => {
    window.localStorage.clear();
    renderListing();
    expect(listedNames()).toEqual(['Album 2', 'Album 10', 'a.pdf', 'b.pdf', 'c.pdf']);
    expect(screen.getByRole('columnheader', { name: 'Name' })).toHaveAttribute('aria-sort', 'ascending');

    fireEvent.click(screen.getByRole('button', { name: 'Size' }));
    expect(listedNames()).toEqual(['Album 10', 'Album 2', 'b.pdf', 'a.pdf', 'c.pdf']);
    expect(screen.getByRole('columnheader', { name: 'Size' })).toHaveAttribute('aria-sort', 'descending');
    expect(screen.getByRole('columnheader', { name: 'Name' })).not.toHaveAttribute('aria-sort');

    fireEvent.click(screen.getByRole('button', { name: 'Size' }));
    expect(listedNames()).toEqual(['Album 2', 'Album 10', 'c.pdf', 'a.pdf', 'b.pdf']);
});

test('sorts from the menu and remembers it for the next folder', () => {
    window.localStorage.clear();
    // A list has headings to click instead.
    window.localStorage.setItem('skrin.view', 'grid');
    const { unmount } = renderListing();

    openFolderMenu('My files');
    expect(screen.getByRole('menuitemradio', { name: 'Name A to Z' })).toBeChecked();
    fireEvent.click(screen.getByRole('menuitemradio', { name: 'Updated' }));
    expect(listedNames()).toEqual(['Album 10', 'Album 2', 'b.pdf', 'c.pdf', 'a.pdf']);

    openFolderMenu('My files');
    fireEvent.click(screen.getByRole('menuitemradio', { name: 'Updated Newest first' }));
    const oldestFirst = ['Album 2', 'Album 10', 'a.pdf', 'c.pdf', 'b.pdf'];
    expect(listedNames()).toEqual(oldestFirst);

    unmount();
    renderListing();
    expect(listedNames()).toEqual(oldestFirst);
    window.localStorage.clear();
});

test('Shift selects the items between two clicks in the order on screen', () => {
    window.localStorage.clear();
    renderListing();
    fireEvent.click(screen.getByRole('button', { name: 'Updated' }));

    fireEvent.click(screen.getByText('b.pdf'), { ctrlKey: true });
    fireEvent.click(screen.getByRole('checkbox', { name: /c\.pdf/ }), { shiftKey: true });
    expect(screen.getByRole('checkbox', { name: /a\.pdf/ })).not.toBeChecked();
    expect(screen.getByRole('checkbox', { name: /b\.pdf/ })).toBeChecked();
    expect(screen.getByRole('checkbox', { name: /c\.pdf/ })).toBeChecked();
    window.localStorage.clear();
});

const versions = [
    { version_path: 'Budget~20261228-080000.xlsx', size: 37000, modified_at: '2026-12-27T09:10:00Z' },
    { version_path: 'Budget~20261227-091000.xlsx', size: 34000, modified_at: '2026-12-08T18:03:00Z' },
];

function renderBudget(role: 'editor' | 'viewer' = 'editor') {
    window.localStorage.clear();

    return render(
        <Folder
            user={{ name: 'Pat', role: 'owner' }}
            folder={{ id: 1, name: 'My files', kind: 'personal' }}
            role={role}
            currentPath=""
            breadcrumbs={[]}
            entries={[
                entries[1],
                { ...entries[1], name: 'Budget.xlsx', path: 'Budget.xlsx', size: 38000, preview_kind: '' },
            ]}
        />,
    );
}

test('shows the versions of the open file and saves a copy of one', async () => {
    const fetched = vi.fn((url: string, options?: RequestInit) =>
        Promise.resolve(
            new Response(
                JSON.stringify(options?.method === 'POST' ? { name: 'Budget (restored).xlsx' } : { versions }),
            ),
        ),
    );
    vi.stubGlobal('fetch', fetched);
    const reload = vi.spyOn(router, 'reload').mockImplementation(() => undefined);
    renderBudget();

    fireEvent.click(screen.getByText('Budget.xlsx'));
    const panel = screen.getByRole('complementary', { name: 'Budget.xlsx' });
    expect(within(panel).getByText('Spreadsheet, 37 KB')).toBeInTheDocument();
    const [restore] = await within(panel).findAllByRole('button', { name: /^Restore the version from/ });
    expect(within(panel).getAllByRole('listitem')).toHaveLength(3);
    expect(fetched).toHaveBeenCalledWith('/folders/1/versions?path=Budget.xlsx', expect.anything());

    fireEvent.click(restore);
    expect(await within(panel).findByText('Saved as Budget (restored).xlsx')).toBeInTheDocument();
    expect(fetched).toHaveBeenLastCalledWith(
        '/folders/1/versions/restore',
        expect.objectContaining({ body: JSON.stringify({ version_path: 'Budget~20261228-080000.xlsx' }) }),
    );
    expect(reload).toHaveBeenCalledWith({ only: ['entries', 'sizes'] });
    reload.mockRestore();
});

test('says when versions could not be loaded or restored, and lets you try again', async () => {
    let working = false;
    vi.stubGlobal(
        'fetch',
        vi.fn((_url: string, options?: RequestInit) =>
            Promise.resolve(
                working && options?.method !== 'POST'
                    ? new Response(JSON.stringify({ versions }))
                    : new Response('', { status: 500 }),
            ),
        ),
    );
    renderBudget();
    fireEvent.click(screen.getByText('Budget.xlsx'));

    expect(await screen.findByText(/Could not load earlier versions/)).toBeInTheDocument();
    working = true;
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    const [restore] = await screen.findAllByRole('button', { name: /^Restore the version from/ });

    fireEvent.click(restore);
    expect(await screen.findByText('Could not restore it. Try again.')).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: /^Restore the version from/ })[0]).toBeEnabled();
});

test('viewers see a file without its versions or editing actions', () => {
    const fetched = vi.fn();
    vi.stubGlobal('fetch', fetched);
    renderBudget('viewer');

    fireEvent.click(screen.getByText('Budget.xlsx'));
    const panel = screen.getByRole('complementary', { name: 'Budget.xlsx' });
    expect(within(panel).getByRole('link', { name: 'Download' })).toBeInTheDocument();
    expect(within(panel).queryByText('Versions')).not.toBeInTheDocument();
    expect(within(panel).queryByRole('button', { name: /^More for/ })).not.toBeInTheDocument();
    expect(fetched).not.toHaveBeenCalled();
});

test('the panel follows the file that was clicked last, and Escape closes it', () => {
    renderBudget('viewer');

    fireEvent.click(screen.getByText('Budget.xlsx'));
    fireEvent.click(screen.getByText('Passport.pdf'));
    expect(screen.getAllByRole('complementary')).toHaveLength(1);
    expect(screen.getByRole('complementary', { name: 'Passport.pdf' })).toHaveFocus();

    fireEvent.keyDown(document.body, { key: 'Escape' });
    expect(screen.queryByRole('complementary')).not.toBeInTheDocument();
    // Someone on the keyboard is back on the row that they opened.
    expect(screen.getByRole('button', { name: /^Passport\.pdf/ })).toHaveFocus();
});

test('a double click previews a file, and closing that goes back to the panel', () => {
    renderBudget('viewer');

    fireEvent.click(screen.getByText('Passport.pdf'));
    fireEvent.doubleClick(screen.getAllByText('Passport.pdf')[0]);
    const preview = screen.getByRole('dialog', { name: 'Passport.pdf' });
    fireEvent.click(within(preview).getByRole('button', { name: 'Close' }));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(screen.getByRole('complementary', { name: 'Passport.pdf' })).toBeInTheDocument();
});

test('on a phone a file opens in a sheet, which makes way for its preview and for sharing', () => {
    onPhone();
    renderBudget('viewer');

    fireEvent.click(screen.getByText('Passport.pdf'));
    const sheet = screen.getByRole('dialog', { name: 'Passport.pdf' });
    expect(within(sheet).getByText('PDF, 1.7 MB')).toBeInTheDocument();
    fireEvent.click(within(sheet).getByRole('button', { name: 'Preview' }));
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
    expect(screen.getByTitle('Passport.pdf')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();

    fireEvent.click(screen.getByText('Passport.pdf'));
    fireEvent.click(screen.getByRole('button', { name: 'Share' }));
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
    expect(screen.getByRole('dialog', { name: 'Share Passport.pdf' })).toBeInTheDocument();
});

test('the menu of an open directory can change the directory itself', () => {
    const post = vi.spyOn(router, 'post').mockImplementation(() => undefined);
    const props = {
        user: { name: 'Pat', role: 'owner' },
        folder: { id: 1, name: 'My files', kind: 'personal' as const },
        currentPath: 'Trips/Rome',
        breadcrumbs: [
            { name: 'Trips', path: 'Trips' },
            { name: 'Rome', path: 'Trips/Rome' },
        ],
        entries: [],
    };
    const { rerender } = render(<Folder {...props} role="editor" />);

    openFolderMenu('Rome');
    expect(screen.getByRole('menuitem', { name: /^Download/ })).toHaveAttribute(
        'href',
        '/folders/1/download?path=Trips%2FRome',
    );
    fireEvent.click(screen.getByRole('menuitem', { name: 'Move to Trash' }));
    expect(post).toHaveBeenCalledWith('/folders/1/trash', { path: 'Trips/Rome' }, expect.anything());
    post.mockRestore();

    openFolderMenu('Rome');
    fireEvent.click(screen.getByRole('menuitem', { name: 'Rename' }));
    expect(screen.getByRole('dialog', { name: 'Rename Rome' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));

    rerender(<Folder {...props} role="viewer" />);
    openFolderMenu('Rome');
    expect(screen.queryByRole('menuitem', { name: 'Rename' })).not.toBeInTheDocument();
});
