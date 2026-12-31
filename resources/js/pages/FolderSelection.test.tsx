import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { type FormEvent, type ReactNode, useState } from 'react';
import { beforeEach, expect, test, vi } from 'vitest';

interface VisitOptions {
    onSuccess?: (page: { flash: Record<string, unknown> }) => void;
    onFinish?: () => void;
}

const { router, submitted, downloadSelection } = vi.hoisted(() => ({
    router: { post: vi.fn(), put: vi.fn(), reload: vi.fn(), flushAll: vi.fn() },
    submitted: [] as { action: string; data: Record<string, string[]> }[],
    downloadSelection: vi.fn(),
}));

vi.mock('@/lib/downloadSelection', () => ({ downloadSelection }));

vi.mock('@inertiajs/react', () => ({
    Form: ({
        children,
        action,
        onBefore,
        options: _options,
        onSuccess: _onSuccess,
        onFinish: _onFinish,
        ...props
    }: {
        children: (state: {
            errors: Record<string, string>;
            processing: boolean;
            clearErrors: () => void;
        }) => ReactNode;
        action: string;
        onBefore?: () => boolean | void;
        options?: unknown;
        onSuccess?: unknown;
        onFinish?: unknown;
        className?: string;
    }) => (
        <form
            {...props}
            onSubmit={(event: FormEvent<HTMLFormElement>) => {
                event.preventDefault();
                if (onBefore?.() === false) {
                    return;
                }
                const data: Record<string, string[]> = {};
                new FormData(event.currentTarget).forEach((value, key) => {
                    (data[key] ??= []).push(typeof value === 'string' ? value : value.name);
                });
                submitted.push({ action, data });
            }}
        >
            {children({ errors: {}, processing: false, clearErrors: () => undefined })}
        </form>
    ),
    Link: ({ children, ...props }: React.AnchorHTMLAttributes<HTMLAnchorElement>) => <a {...props}>{children}</a>,
    router,
    useRemember: (initial: string) => useState(initial),
}));

import Folder, { type Entry } from './Folder';

function entry(name: string, kind: 'file' | 'dir' = 'file'): Entry {
    return {
        name,
        path: name,
        kind,
        size: 1000,
        modified_at: '2026-12-20T10:00:00Z',
        preview_kind: name.endsWith('.jpg') ? 'image' : '',
    };
}

const entries = [entry('Trips', 'dir'), entry('a.jpg'), entry('b.jpg'), entry('c.jpg'), entry('d.jpg')];

function renderFolder(role: 'editor' | 'viewer' = 'editor') {
    return render(
        <Folder
            user={{ name: 'Pat', role: 'owner' }}
            folder={{ id: 1, name: 'My files', kind: 'personal' }}
            role={role}
            currentPath=""
            breadcrumbs={[]}
            entries={entries}
        />,
    );
}

function box(name: string) {
    return screen.getByRole('checkbox', { name: `Select ${name}` });
}

/** Selects a file the way a mouse does, without opening it. */
function pick(name: string) {
    fireEvent.click(screen.getByText(name), { ctrlKey: true });
}

/** Starts from the menu, with nothing selected yet. */
function startSelecting() {
    fireEvent.keyDown(screen.getByRole('button', { name: 'More for My files' }), { key: 'Enter' });
    fireEvent.click(screen.getByRole('menuitem', { name: 'Select' }));
}

function bar() {
    return screen.getByRole('toolbar', { name: 'Selected items' });
}

beforeEach(() => {
    window.localStorage.clear();
    router.post.mockReset();
    downloadSelection.mockReset();
    submitted.length = 0;
});

test('shows no selection bar until something is selected', () => {
    renderFolder();

    expect(screen.queryByRole('toolbar', { name: 'Selected items' })).not.toBeInTheDocument();
    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument();
    pick('a.jpg');
    expect(within(bar()).getByText('1 selected')).toBeInTheDocument();

    fireEvent.click(box('a.jpg'));
    expect(screen.queryByRole('toolbar', { name: 'Selected items' })).not.toBeInTheDocument();
});

test('a click on an item selects it instead of opening it once selecting', () => {
    renderFolder();

    startSelecting();
    expect(within(bar()).getByText('Nothing selected')).toBeInTheDocument();

    fireEvent.click(screen.getByText('b.jpg'));
    fireEvent.click(screen.getByText('Trips'));
    expect(box('b.jpg')).toBeChecked();
    expect(box('Trips')).toBeChecked();
    expect(screen.queryByRole('complementary')).not.toBeInTheDocument();
    expect(within(bar()).getByText('2 selected')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Stop selecting' }));
    expect(screen.queryByRole('toolbar', { name: 'Selected items' })).not.toBeInTheDocument();
    fireEvent.click(screen.getByText('b.jpg'));
    expect(screen.getByRole('complementary', { name: 'b.jpg' })).toBeInTheDocument();
});

test('selects a range with Shift, by mouse and by keyboard', () => {
    renderFolder();

    pick('a.jpg');
    fireEvent.click(box('c.jpg'), { shiftKey: true });
    expect(box('a.jpg')).toBeChecked();
    expect(box('b.jpg')).toBeChecked();
    expect(box('c.jpg')).toBeChecked();
    expect(box('d.jpg')).not.toBeChecked();

    // Shift+Space on a checkbox: the keyboard says Shift is held, then the box is ticked.
    fireEvent.keyDown(box('d.jpg'), { key: 'Shift', shiftKey: true });
    fireEvent.click(box('Trips'));
    fireEvent.keyUp(box('d.jpg'), { key: 'Shift', shiftKey: false });
    expect(within(bar()).getByText('4 selected')).toBeInTheDocument();
    expect(box('Trips')).toBeChecked();
});

test('selects all with the keyboard and leaves with Escape', () => {
    renderFolder();

    fireEvent.keyDown(screen.getByText('a.jpg'), { key: 'a', ctrlKey: true });
    expect(within(bar()).getByText('5 selected')).toBeInTheDocument();
    expect(screen.getByRole('checkbox', { name: 'Select all' })).toBeChecked();

    fireEvent.keyDown(document.body, { key: 'Escape' });
    expect(screen.queryByRole('toolbar', { name: 'Selected items' })).not.toBeInTheDocument();
    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument();
});

test('selects in grid view too', () => {
    window.localStorage.setItem('skrin.view', 'grid');
    renderFolder();

    fireEvent.click(box('a.jpg'));
    fireEvent.click(screen.getByText('b.jpg'));
    expect(within(bar()).getByText('2 selected')).toBeInTheDocument();
    expect(screen.queryByRole('complementary')).not.toBeInTheDocument();
});

test('moves to Trash together and says which ones failed', () => {
    router.post.mockImplementation((_url: string, _data: unknown, options: VisitOptions) => {
        options.onSuccess?.({
            flash: {
                bulk: {
                    action: 'trash',
                    message: 'Moved 1 of 2 items to Trash. 1 was not moved.',
                    done: 1,
                    failed: [{ path: 'b.jpg', name: 'b.jpg', reason: 'It is no longer here.' }],
                },
            },
        });
        options.onFinish?.();
    });
    renderFolder();

    pick('a.jpg');
    fireEvent.click(box('b.jpg'));
    fireEvent.click(within(bar()).getByRole('button', { name: 'Move to Trash' }));

    expect(router.post).toHaveBeenCalledWith(
        '/folders/1/trash',
        { paths: ['a.jpg', 'b.jpg'] },
        expect.objectContaining({ preserveState: true }),
    );
    const alert = screen.getByRole('alert');
    expect(alert).toHaveTextContent('Moved 1 of 2 items to Trash. 1 was not moved.');
    expect(alert).toHaveTextContent('b.jpg · It is no longer here.');
    // What failed stays selected, so it can be tried again.
    expect(box('b.jpg')).toBeChecked();
    expect(box('a.jpg')).not.toBeChecked();
    expect(within(bar()).getByText('1 selected')).toBeInTheDocument();
});

test('moves several to the folder opened in the dialog, but not where they are or into themselves', async () => {
    vi.stubGlobal(
        'fetch',
        vi.fn((url: string) =>
            Promise.resolve(
                new Response(
                    JSON.stringify({
                        directories: url.endsWith('path=')
                            ? [
                                  { name: 'Archive', path: 'Archive' },
                                  { name: 'Trips', path: 'Trips' },
                              ]
                            : [],
                    }),
                ),
            ),
        ),
    );
    renderFolder();

    pick('a.jpg');
    fireEvent.click(box('Trips'));
    fireEvent.click(within(bar()).getByRole('button', { name: 'Move' }));

    const dialog = screen.getByRole('dialog', { name: 'Move 2 items' });
    const move = within(dialog).getByRole('button', { name: 'Move here' });
    expect(move).toBeDisabled();
    const archive = await within(dialog).findByRole('button', { name: 'Archive' });
    expect(within(dialog).getByRole('button', { name: 'Trips' })).toBeDisabled();

    fireEvent.click(archive);
    expect(await within(dialog).findByText('No folders in here')).toBeInTheDocument();
    fireEvent.click(move);
    expect(submitted).toEqual([
        { action: '/folders/1/move', data: { 'paths[]': ['Trips', 'a.jpg'], target_dir: ['Archive'] } },
    ]);
    vi.unstubAllGlobals();
});

test('downloads the selection and keeps it selected', () => {
    renderFolder();

    pick('b.jpg');
    fireEvent.click(box('Trips'));
    fireEvent.click(within(bar()).getByRole('button', { name: 'Download' }));

    expect(downloadSelection).toHaveBeenCalledWith(1, '', ['Trips', 'b.jpg'], expect.any(Function));
    expect(within(bar()).getByRole('button', { name: 'Starting…' })).toBeDisabled();
    expect(box('Trips')).toBeChecked();
    expect(box('b.jpg')).toBeChecked();
    expect(within(bar()).getByText('2 selected')).toBeInTheDocument();
});

test('says what is missing when nothing was downloaded', () => {
    downloadSelection.mockImplementation(
        (_folder: number, _dir: string, _paths: string[], onRefused: (refusal: unknown) => void) =>
            onRefused({
                message: 'Nothing was downloaded.',
                failed: [{ path: 'c.jpg', name: 'c.jpg', reason: 'It is no longer here.' }],
            }),
    );
    renderFolder();

    pick('a.jpg');
    fireEvent.click(box('c.jpg'));
    fireEvent.click(within(bar()).getByRole('button', { name: 'Download' }));

    const alert = screen.getByRole('alert');
    expect(alert).toHaveTextContent('Nothing was downloaded.');
    expect(alert).toHaveTextContent('c.jpg · It is no longer here.');
    expect(within(bar()).getByRole('button', { name: 'Download' })).toBeEnabled();
    expect(within(bar()).getByText('2 selected')).toBeInTheDocument();
});

test('gives editors Download, Move and Move to Trash', () => {
    renderFolder();
    pick('a.jpg');

    const buttons = within(bar())
        .getAllByRole('button')
        .map((button) => button.getAttribute('aria-label') ?? button.textContent);
    expect(buttons).toEqual(['Stop selecting', 'Select all', 'Download', 'Move', 'Move to Trash']);
});

test('lets viewers select in every way, and download only', () => {
    vi.useFakeTimers();
    try {
        renderFolder('viewer');

        // Select in the menu.
        startSelecting();
        fireEvent.click(screen.getByText('a.jpg'));
        expect(screen.queryByRole('complementary')).not.toBeInTheDocument();
        expect(within(bar()).getByText('1 selected')).toBeInTheDocument();
        const buttons = within(bar())
            .getAllByRole('button')
            .map((button) => button.getAttribute('aria-label') ?? button.textContent);
        expect(buttons).toEqual(['Stop selecting', 'Select all', 'Download']);

        // Escape leaves.
        fireEvent.keyDown(document.body, { key: 'Escape' });
        expect(screen.queryByRole('toolbar', { name: 'Selected items' })).not.toBeInTheDocument();

        // A click with Ctrl, then a checkbox with Shift for a range.
        pick('a.jpg');
        fireEvent.click(box('c.jpg'), { shiftKey: true });
        expect(within(bar()).getByText('3 selected')).toBeInTheDocument();
        fireEvent.click(within(bar()).getByRole('button', { name: 'Stop selecting' }));

        // Ctrl+A.
        fireEvent.keyDown(screen.getByText('a.jpg'), { key: 'a', ctrlKey: true });
        expect(within(bar()).getByText('5 selected')).toBeInTheDocument();
        fireEvent.click(within(bar()).getByRole('button', { name: 'Download' }));
        expect(downloadSelection).toHaveBeenCalledWith(
            1,
            '',
            ['Trips', 'a.jpg', 'b.jpg', 'c.jpg', 'd.jpg'],
            expect.any(Function),
        );
        fireEvent.keyDown(document.body, { key: 'Escape' });

        // A long press on a phone.
        fireEvent.pointerDown(screen.getByText('d.jpg'), { pointerType: 'touch', clientX: 5, clientY: 5 });
        act(() => {
            vi.advanceTimersByTime(600);
        });
        expect(box('d.jpg')).toBeChecked();
        expect(within(bar()).getByText('1 selected')).toBeInTheDocument();
    } finally {
        vi.useRealTimers();
    }
});
