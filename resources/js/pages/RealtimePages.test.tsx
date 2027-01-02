import { router } from '@inertiajs/react';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, expect, test, vi } from 'vite-plus/test';

import { RealtimeToastViewport } from '@/components/RealtimeToast';
import { appRealtime, getShareRealtimeClientForTesting, setClientIdForTesting } from '@/lib/realtime';
import { clearToasts } from '@/lib/toast';
import Conflicts from '@/pages/Conflicts';
import Devices from '@/pages/Devices';
import Folder from '@/pages/Folder';
import History from '@/pages/History';
import Home from '@/pages/Home';
import ShareDrop from '@/pages/ShareDrop';
import ShareView from '@/pages/ShareView';
import Trash from '@/pages/Trash';

const baseUser = { id: 1, name: 'Pat', role: 'owner' };

beforeEach(() => {
    clearToasts();
    setClientIdForTesting('tab-current');
});

afterEach(() => {
    clearToasts();
    vi.restoreAllMocks();
});

test('Home patches engine status, conflicts, folders, and sizes live without /status polling', () => {
    vi.useFakeTimers();
    const fetchSpy = vi.spyOn(globalThis, 'fetch');
    const reloadSpy = vi.spyOn(router, 'reload').mockImplementation(() => undefined);

    render(
        <Home
            user={baseUser}
            engineRunning={false}
            folders={[{ id: 1, name: 'My files', kind: 'personal', role: 'editor', mine: true, can_trash: true }]}
            stats={{
                sizes: { 1: 1000 },
                conflicts_count: 0,
                storage: { total_bytes: 1000 },
            }}
        />,
    );

    expect(screen.getByText('Sync is off')).toBeInTheDocument();

    // Advancing 60 seconds must NOT poll /status.
    act(() => {
        vi.advanceTimersByTime(60_000);
    });
    expect(fetchSpy).not.toHaveBeenCalled();

    // Live WebSocket patches engine status, conflicts count, new folder, and size.
    act(() => {
        appRealtime.dispatchForTesting({
            type: 'engine.status',
            seq: 1,
            payload: { engine_running: true, conflicts_count: 2 },
        });
        appRealtime.dispatchForTesting({
            type: 'folders.changed',
            seq: 2,
            payload: {
                action: 'upsert',
                folder_id: 2,
                folder_name: 'Family',
                folder: { id: 2, name: 'Family', kind: 'shared', role: 'editor', mine: true, can_trash: true },
            },
        });
        appRealtime.dispatchForTesting({
            type: 'folder.entries',
            seq: 3,
            payload: { folder_id: 1, folder_name: 'My files', folder_bytes: 5_000 },
        });
    });

    expect(screen.getByText('Sync is on')).toBeInTheDocument();
    expect(screen.getByText('2 files have two versions.')).toBeInTheDocument();
    expect(screen.getByText('Family')).toBeInTheDocument();
    expect(screen.getByRole('cell', { name: '4.9 KB' })).toBeInTheDocument();
    expect(reloadSpy).toHaveBeenCalledWith(expect.objectContaining({ only: ['stats'] }));

    vi.useRealTimers();
});

test('Folder patches entries live, preserves selection, closes preview on delete with notice, and follows rename', () => {
    render(
        <>
            <Folder
                user={baseUser}
                folder={{ id: 1, name: 'Photos', kind: 'personal' }}
                role="editor"
                currentPath=""
                breadcrumbs={[]}
                entries={[
                    {
                        name: 'notes.txt',
                        path: 'notes.txt',
                        kind: 'file',
                        size: 120,
                        modified_at: '2026-12-20T10:00:00Z',
                        preview_kind: 'text',
                    },
                    {
                        name: 'keep.txt',
                        path: 'keep.txt',
                        kind: 'file',
                        size: 80,
                        modified_at: '2026-12-20T10:00:00Z',
                        preview_kind: 'text',
                    },
                ]}
                sizes={{ total: 200, dirs: {} }}
            />
            <RealtimeToastViewport />
        </>,
    );

    // Remote file added in same folder patches in place without reload.
    act(() => {
        appRealtime.dispatchForTesting({
            type: 'folder.entries',
            seq: 10,
            payload: {
                folder_id: 1,
                folder_name: 'Photos',
                upserts: [
                    {
                        name: 'from-mac.pdf',
                        path: 'from-mac.pdf',
                        kind: 'file',
                        size: 2048,
                        modified_at: '2026-12-25T10:00:00Z',
                        preview_kind: 'pdf',
                    },
                ],
                dir_sizes: { '': 2248 },
                summary: { action: 'added', count: 1, name: 'from-mac.pdf' },
            },
        });
    });
    expect(screen.getByText('from-mac.pdf')).toBeInTheDocument();

    // Open preview on notes.txt, then rename it remotely -> preview follows rename!
    fireEvent.click(screen.getByText('notes.txt'));
    fireEvent.click(screen.getByRole('button', { name: 'Preview' }));
    expect(screen.getByRole('dialog')).toHaveTextContent('notes.txt');

    act(() => {
        appRealtime.dispatchForTesting({
            type: 'folder.entries',
            seq: 11,
            payload: {
                folder_id: 1,
                folder_name: 'Photos',
                upserts: [
                    {
                        name: 'journal.txt',
                        path: 'journal.txt',
                        kind: 'file',
                        size: 120,
                        modified_at: '2026-12-25T10:01:00Z',
                        preview_kind: 'text',
                    },
                ],
                removed: ['notes.txt'],
                renames: [{ from: 'notes.txt', to: 'journal.txt' }],
            },
        });
    });
    expect(screen.getByRole('dialog')).toHaveTextContent('journal.txt');
    expect(screen.queryByText('notes.txt')).not.toBeInTheDocument();

    // Delete the previewed file remotely -> preview closes with a clear notice!
    act(() => {
        appRealtime.dispatchForTesting({
            type: 'folder.entries',
            seq: 12,
            payload: {
                folder_id: 1,
                folder_name: 'Photos',
                removed: ['journal.txt'],
            },
        });
    });
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(screen.getAllByText('journal.txt was removed.').length).toBeGreaterThan(0);
    expect(screen.getByText('keep.txt')).toBeInTheDocument();
});

test('Trash, History, Conflicts, and Devices patch state live from typed deltas', () => {
    const { unmount: unmountTrash } = render(
        <Trash user={baseUser} items={[]} syncedItems={[]} deletedFolders={[]} sizes={{ total: 0, folders: {} }} />,
    );
    expect(screen.getByText('Trash is empty')).toBeInTheDocument();

    act(() => {
        appRealtime.dispatchForTesting({
            type: 'trash.changed',
            seq: 20,
            payload: {
                upserts: [
                    {
                        id: 9,
                        folder_id: 1,
                        folder_name: 'My files',
                        name: 'old.pdf',
                        original_path: 'old.pdf',
                        kind: 'file',
                        size: 1024,
                        deleted_at: '2026-12-25T10:00:00Z',
                    },
                ],
            },
        });
    });
    expect(screen.getByText('old.pdf')).toBeInTheDocument();
    unmountTrash();

    const { unmount: unmountHistory } = render(<History user={baseUser} versions={[]} />);
    act(() => {
        appRealtime.dispatchForTesting({
            type: 'history.changed',
            seq: 21,
            payload: {
                folder_id: 1,
                versions: [
                    {
                        folder_id: 1,
                        folder_name: 'My files',
                        version_path: 'report~20261225.pdf',
                        original_path: 'report.pdf',
                        name: 'report.pdf',
                        size: 4096,
                        saved_at: '2026-12-25T10:00:00Z',
                    },
                ],
            },
        });
    });
    expect(screen.getByText('report.pdf')).toBeInTheDocument();
    unmountHistory();

    const { unmount: unmountConflicts } = render(<Conflicts user={baseUser} conflicts={[]} />);
    act(() => {
        appRealtime.dispatchForTesting({
            type: 'conflicts.changed',
            seq: 22,
            payload: {
                folder_id: 1,
                conflicts: [
                    {
                        folder_id: 1,
                        folder_name: 'My files',
                        conflict_path: 'budget.sync-conflict-20261225-100000-MAC.xlsx',
                        original_path: 'budget.xlsx',
                        name: 'budget.xlsx',
                        conflict_size: 2048,
                        original_size: 2000,
                        original_exists: true,
                        conflict_modified: '2026-12-25T10:00:00Z',
                        original_modified: '2026-12-25T09:50:00Z',
                        created_label: '25 Dec 2026',
                    },
                ],
                total_conflicts: 1,
            },
        });
    });
    expect(screen.getByText('Two versions of budget.xlsx')).toBeInTheDocument();
    unmountConflicts();

    render(
        <Devices
            user={baseUser}
            devices={[{ id: 3, name: 'MacBook Air', kind: 'mac', connected: false, paused: false, last_seen_at: '' }]}
        />,
    );
    expect(screen.getAllByText('Sleeping').length).toBeGreaterThan(0);

    act(() => {
        appRealtime.dispatchForTesting({
            type: 'devices.changed',
            seq: 23,
            payload: {
                upserts: [
                    { id: 3, name: 'MacBook Air', kind: 'mac', connected: true, paused: false, last_seen_at: '' },
                ],
            },
        });
    });
    expect(screen.getAllByText('Connected').length).toBeGreaterThan(0);
});

test('ShareView and ShareDrop patch live updates and handle revocation', () => {
    class StubWS {
        readyState = 1;
        send = vi.fn();
        close = vi.fn();
    }
    vi.stubGlobal('WebSocket', StubWS);

    const { unmount } = render(
        <ShareView slug="trip-slug" name="Trip" kind="dir" size={0} previewKind="" entries={[]} expiresAt="" />,
    );
    expect(screen.getByText('This folder is empty')).toBeInTheDocument();

    const shareClient = getShareRealtimeClientForTesting('trip-slug');
    expect(shareClient).toBeDefined();

    act(() => {
        shareClient?.dispatchForTesting({
            type: 'share.entries',
            seq: 1,
            payload: {
                kind: 'dir',
                upserts: [
                    {
                        name: 'beach.jpg',
                        path: 'beach.jpg',
                        kind: 'file',
                        size: 5000,
                        modified_at: '2026-12-25T10:00:00Z',
                        preview_kind: 'image',
                    },
                ],
                summary: { action: 'added', count: 1, name: 'beach.jpg' },
            },
        });
    });
    expect(screen.getByText('beach.jpg')).toBeInTheDocument();

    act(() => {
        shareClient?.dispatchForTesting({
            type: 'revoked',
            payload: { scope: 'share', reason: 'share_deleted' },
        });
    });
    expect(screen.getByText('This share link is no longer available.')).toBeInTheDocument();
    unmount();

    render(
        <ShareDrop
            slug="drop-slug"
            name="Guest photos"
            expiresAt=""
            maxBytes={10_000}
            uploadedBytes={0}
            remainingBytes={10_000}
        />,
    );
    const dropClient = getShareRealtimeClientForTesting('drop-slug');
    act(() => {
        dropClient?.dispatchForTesting({
            type: 'share.drop',
            seq: 2,
            payload: { max_bytes: 10_000, uploaded_bytes: 4_000, remaining_bytes: 6_000 },
        });
    });
    expect(screen.getByText(/5\.9 KB of 9\.8 KB left/)).toBeInTheDocument();

    vi.unstubAllGlobals();
});

test('Home preserves newer realtime stats arriving during an in-flight stats reload', () => {
    let capturedOnSuccess: ((page: { props: Record<string, unknown> }) => void) | undefined;
    vi.spyOn(router, 'reload').mockImplementation((opts?: Record<string, unknown>) => {
        capturedOnSuccess = opts?.onSuccess as typeof capturedOnSuccess;
        return undefined as never;
    });

    const initialProps = {
        user: baseUser,
        engineRunning: true,
        folders: [
            {
                id: 1,
                name: 'My files',
                kind: 'personal' as const,
                role: 'editor' as const,
                mine: true,
                can_trash: true,
            },
        ],
        stats: {
            sizes: { 1: 1000 },
            conflicts_count: 0,
            storage: { total_bytes: 1000 },
        },
    };

    const { rerender } = render(<Home {...initialProps} />);

    // Folder 2 added -> triggers in-flight stats reload.
    act(() => {
        appRealtime.dispatchForTesting({
            type: 'folders.changed',
            seq: 1,
            payload: {
                action: 'upsert',
                folder_id: 2,
                folder_name: 'Family',
                folder: { id: 2, name: 'Family', kind: 'shared', role: 'editor', mine: true, can_trash: true },
            },
        });
    });

    // Newer size (5000 B) and conflict count (3) arrive BEFORE the reload finishes.
    act(() => {
        appRealtime.dispatchForTesting({
            type: 'folder.entries',
            seq: 2,
            payload: { folder_id: 1, folder_name: 'My files', folder_bytes: 5_000 },
        });
        appRealtime.dispatchForTesting({
            type: 'conflicts.changed',
            seq: 3,
            payload: { folder_id: 1, conflicts: [], total_conflicts: 3 },
        });
    });

    // Stale reload response returns older size (1000 B) for folder 1 and conflicts_count=0,
    // plus folder 2's initial size (2000 B).
    const staleResponseStats = {
        sizes: { 1: 1000, 2: 2000 },
        conflicts_count: 0,
        storage: { total_bytes: 3000 },
    };
    act(() => {
        capturedOnSuccess?.({ props: { stats: staleResponseStats } });
        rerender(<Home {...initialProps} stats={staleResponseStats} />);
    });

    // Folder 1 must keep 4.9 KB (5000 B), folder 2 gets 2.0 KB (2000 B), and 3 conflicts stays visible!
    expect(screen.getByRole('cell', { name: '4.9 KB' })).toBeInTheDocument();
    expect(screen.getByRole('cell', { name: '2.0 KB' })).toBeInTheDocument();
    expect(screen.getByText('3 files have two versions.')).toBeInTheDocument();
});

test('ShareView closes open preview with notice when resync snapshot omits the file', () => {
    class StubWS {
        readyState = 1;
        send = vi.fn();
        close = vi.fn();
    }
    vi.stubGlobal('WebSocket', StubWS);

    let capturedOnSuccess: ((page: { props: Record<string, unknown> }) => void) | undefined;
    vi.spyOn(router, 'reload').mockImplementation((opts?: Record<string, unknown>) => {
        capturedOnSuccess = opts?.onSuccess as typeof capturedOnSuccess;
        return undefined as never;
    });

    render(
        <ShareView
            slug="resync-slug"
            name="Trip"
            kind="dir"
            size={0}
            previewKind=""
            expiresAt=""
            entries={[
                {
                    name: 'sunset.jpg',
                    path: 'sunset.jpg',
                    kind: 'file',
                    size: 4000,
                    modified_at: '2026-12-25T10:00:00Z',
                    preview_kind: 'image',
                },
            ]}
        />,
    );

    fireEvent.click(screen.getByText('sunset.jpg'));
    expect(screen.getByRole('dialog', { name: 'sunset.jpg' })).toBeInTheDocument();

    const shareClient = getShareRealtimeClientForTesting('resync-slug');
    act(() => {
        shareClient?.dispatchForTesting({ type: 'resync', payload: { reason: 'gap' } });
    });
    act(() => {
        capturedOnSuccess?.({ props: { entries: [], size: 0 } });
    });

    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(screen.getAllByText('sunset.jpg was removed.').length).toBeGreaterThanOrEqual(1);

    vi.unstubAllGlobals();
});

test('Folder maintains name sort order on live upsert and reconciles updates consumed during navigation', () => {
    appRealtime.resetCursor();
    appRealtime.seedCursor({ seq: 10, server_id: 'srv-nav' });

    // Event 11 arrives on the open socket BEFORE Folder mounts with snapshot cursor 10.
    act(() => {
        appRealtime.dispatchForTesting({
            type: 'folder.entries',
            seq: 11,
            payload: {
                folder_id: 5,
                folder_name: 'Docs',
                upserts: [
                    {
                        name: 'alpha.txt',
                        path: 'alpha.txt',
                        kind: 'file',
                        size: 50,
                        modified_at: '2026-12-26T10:00:00Z',
                        preview_kind: 'text',
                    },
                ],
            },
        });
    });

    render(
        <Folder
            user={baseUser}
            folder={{ id: 5, name: 'Docs', kind: 'personal' }}
            role="editor"
            currentPath=""
            breadcrumbs={[]}
            realtime={{ seq: 10, server_id: 'srv-nav' }}
            entries={[
                {
                    name: 'bravo.txt',
                    path: 'bravo.txt',
                    kind: 'file',
                    size: 100,
                    modified_at: '2026-12-20T10:00:00Z',
                    preview_kind: 'text',
                },
                {
                    name: 'charlie.txt',
                    path: 'charlie.txt',
                    kind: 'file',
                    size: 120,
                    modified_at: '2026-12-21T10:00:00Z',
                    preview_kind: 'text',
                },
            ]}
            sizes={{ total: 220, dirs: {} }}
        />,
    );

    const rows = screen
        .getAllByRole('row')
        .slice(1)
        .map((r) => r.textContent);
    expect(rows[0]).toContain('alpha.txt');
    expect(rows[1]).toContain('bravo.txt');
    expect(rows[2]).toContain('charlie.txt');

    appRealtime.resetCursor();
});

test('ShareView keeps closed preview closed and preserves live entry when resync completes', () => {
    class StubWS {
        readyState = 1;
        send = vi.fn();
        close = vi.fn();
    }
    vi.stubGlobal('WebSocket', StubWS);

    let capturedOnSuccess: ((page: { props: Record<string, unknown> }) => void) | undefined;
    vi.spyOn(router, 'reload').mockImplementation((opts?: Record<string, unknown>) => {
        capturedOnSuccess = opts?.onSuccess as typeof capturedOnSuccess;
        return undefined as never;
    });

    const initialEntries = [
        {
            name: 'sunset.jpg',
            path: 'sunset.jpg',
            kind: 'file' as const,
            size: 4000,
            modified_at: '2026-12-25T10:00:00Z',
            preview_kind: 'image' as const,
        },
    ];

    render(
        <ShareView
            slug="keep-closed-slug"
            name="Trip"
            kind="dir"
            size={0}
            previewKind=""
            expiresAt=""
            entries={initialEntries}
        />,
    );

    // Open preview, start resync, close preview, receive live entry before reload completes.
    fireEvent.click(screen.getByText('sunset.jpg'));
    expect(screen.getByRole('dialog', { name: 'sunset.jpg' })).toBeInTheDocument();

    const shareClient = getShareRealtimeClientForTesting('keep-closed-slug');
    act(() => {
        shareClient?.dispatchForTesting({ type: 'resync', payload: { reason: 'gap' } });
    });

    // User closes preview while reload is in flight.
    fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();

    // Live file arrives during the in-flight reload.
    act(() => {
        shareClient?.dispatchForTesting({
            type: 'share.entries',
            seq: 2,
            payload: {
                kind: 'dir',
                upserts: [
                    {
                        name: 'new.jpg',
                        path: 'new.jpg',
                        kind: 'file',
                        size: 2000,
                        modified_at: '2026-12-26T10:00:00Z',
                        preview_kind: 'image',
                    },
                ],
            },
        });
    });

    // Older reload snapshot completes with only sunset.jpg.
    act(() => {
        capturedOnSuccess?.({ props: { entries: initialEntries, size: 0 } });
    });

    // Preview must STAY closed and new.jpg must STAY visible!
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(screen.getByText('new.jpg')).toBeInTheDocument();

    vi.unstubAllGlobals();
});

test('ShareDrop preserves newer live quota received during an in-flight quota reload', () => {
    class StubWS {
        readyState = 1;
        send = vi.fn();
        close = vi.fn();
    }
    vi.stubGlobal('WebSocket', StubWS);

    let capturedOnSuccess: ((page: { props: Record<string, unknown> }) => void) | undefined;
    const reloadSpy = vi.spyOn(router, 'reload').mockImplementation((opts?: Record<string, unknown>) => {
        capturedOnSuccess = opts?.onSuccess as typeof capturedOnSuccess;
        return undefined as never;
    });

    const { rerender } = render(
        <ShareDrop
            slug="drop-reload-slug"
            name="Guest photos"
            expiresAt=""
            maxBytes={10_000}
            uploadedBytes={0}
            remainingBytes={10_000}
        />,
    );

    const dropClient = getShareRealtimeClientForTesting('drop-reload-slug');
    act(() => {
        dropClient?.dispatchForTesting({ type: 'resync', payload: { reason: 'gap' } });
    });

    expect(reloadSpy).toHaveBeenCalledWith(
        expect.objectContaining({ only: ['uploadedBytes', 'remainingBytes', 'maxBytes'] }),
    );
    expect(capturedOnSuccess).toBeDefined();

    // Newer live quota arrives during reload.
    act(() => {
        dropClient?.dispatchForTesting({
            type: 'share.drop',
            seq: 5,
            payload: { max_bytes: 10_000, uploaded_bytes: 4_000, remaining_bytes: 6_000 },
        });
    });

    // Older reload snapshot arrives with 10_000 remaining.
    act(() => {
        capturedOnSuccess!({ props: { maxBytes: 10_000, uploadedBytes: 0, remainingBytes: 10_000 } });
        rerender(
            <ShareDrop
                slug="drop-reload-slug"
                name="Guest photos"
                expiresAt=""
                maxBytes={10_000}
                uploadedBytes={0}
                remainingBytes={10_000}
            />,
        );
    });

    expect(screen.getByText(/5\.9 KB of 9\.8 KB left/)).toBeInTheDocument();

    vi.unstubAllGlobals();
});

test('Trash reconciles missed trash.changed updates consumed during navigation', () => {
    appRealtime.resetCursor();
    appRealtime.seedCursor({ seq: 20, server_id: 'srv-trash' });

    act(() => {
        appRealtime.dispatchForTesting({
            type: 'trash.changed',
            seq: 21,
            payload: {
                upserts: [
                    {
                        id: 99,
                        folder_id: 1,
                        folder_name: 'My files',
                        name: 'missed-during-nav.txt',
                        original_path: 'missed-during-nav.txt',
                        kind: 'file',
                        size: 512,
                        deleted_at: '2026-12-26T10:00:00Z',
                    },
                ],
            },
        });
    });

    render(<Trash user={baseUser} items={[]} syncedItems={[]} realtime={{ seq: 20, server_id: 'srv-trash' }} />);

    expect(screen.getByText('missed-during-nav.txt')).toBeInTheDocument();
    appRealtime.resetCursor();
});
