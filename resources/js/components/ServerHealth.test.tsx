import { render, screen } from '@testing-library/react';
import { expect, test } from 'vitest';

import { ServerHealth, type ServerStatus } from './ServerHealth';

const allWell: ServerStatus = {
    // Without a time zone, so that the date is the same wherever the test runs.
    checked_at: '2026-12-27T12:00:00',
    problems: [],
    sync: { configured: true, running: true, since: '2026-12-27T08:00:00Z', folders_failing: 0, last_problem: null },
    disks: [{ label: 'Files and database', free: 500 * 2 ** 30, total: 1000 * 2 ** 30, low: false }],
    uploads: { count: 0, bytes: 0 },
    backup: { state: 'ok', made_at: '2026-12-27T03:00:00Z' },
    devices: [
        {
            id: 1,
            name: 'MacBook Air',
            owner: 'Pat',
            last_seen: '2026-12-27T12:00:00Z',
            connection: 'relay',
            away: false,
        },
    ],
    messages: { on: false, last_delivery: null },
};

test('says in one line that all is well', () => {
    render(<ServerHealth status={allWell} />);
    expect(screen.getByRole('status')).toHaveTextContent('Everything is working.');
    expect(screen.queryByText(/need attention|needs attention/)).not.toBeInTheDocument();
    expect(screen.getByText('Connected')).toBeInTheDocument();
    expect(screen.getByText('Through a relay')).toBeInTheDocument();
    expect(screen.getByText('Every folder can sync')).toBeInTheDocument();
    expect(screen.getByText('500 GB free of 1000 GB')).toBeInTheDocument();
    expect(screen.getByText(/^Checked 27 Dec, /)).toBeInTheDocument();
});

test('leaves out what has nothing to tell', () => {
    const { rerender } = render(<ServerHealth status={allWell} />);
    expect(screen.queryByText('Unfinished uploads')).not.toBeInTheDocument();
    expect(screen.queryByText('Last sync problem')).not.toBeInTheDocument();

    rerender(
        <ServerHealth
            status={{
                ...allWell,
                uploads: { count: 2, bytes: 3 * 2 ** 20 },
                sync: {
                    ...allWell.sync,
                    last_problem: {
                        title: 'Sync stopped answering',
                        at: '2026-12-20T08:00:00',
                        solved_at: '2026-12-21T08:00:00',
                    },
                },
            }}
        />,
    );
    expect(screen.getByText('3.0 MB so far')).toBeInTheDocument();
    expect(screen.getByText('Sync stopped answering')).toBeInTheDocument();
    expect(screen.getByText(/^Solved 21 Dec, /)).toBeInTheDocument();
});

test('puts problems first', () => {
    render(
        <ServerHealth
            status={{
                ...allWell,
                problems: [
                    { kind: 'disk', title: 'Disk space is low', detail: 'Less than 20 GB free.', since: null },
                    { kind: 'folders', title: "1 folder can't sync", detail: '', since: null },
                ],
                sync: { ...allWell.sync, running: false, folders_failing: null },
                backup: { state: 'never', made_at: null },
            }}
        />,
    );
    const heading = screen.getByRole('heading', { name: '2 things need attention' });
    const sync = screen.getByRole('heading', { name: 'Status' });
    expect(heading.compareDocumentPosition(sync) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(screen.queryByText('Everything is working.')).not.toBeInTheDocument();
    expect(screen.getByText('Not answering')).toBeInTheDocument();
    expect(screen.getByText('No backup found')).toBeInTheDocument();
});
