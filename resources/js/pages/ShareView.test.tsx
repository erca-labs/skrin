import { fireEvent, render, screen, within } from '@testing-library/react';
import { expect, test } from 'vitest';

import type { Entry } from '@/pages/Folder';
import ShareView from '@/pages/ShareView';

const entries: Entry[] = [
    {
        name: 'Göteborg',
        path: 'Göteborg',
        kind: 'dir',
        size: 0,
        modified_at: '2026-12-20T10:00:00Z',
        preview_kind: '',
    },
    {
        name: 'plan.txt',
        path: 'plan.txt',
        kind: 'file',
        size: 1200,
        modified_at: '2026-12-21T10:00:00Z',
        preview_kind: '',
    },
];

test('a shared directory downloads whole, and each directory in it from its row', () => {
    render(<ShareView slug="abc" name="Trips" kind="dir" size={0} previewKind="" entries={entries} expiresAt="" />);

    expect(screen.getByRole('link', { name: 'Download all' })).toHaveAttribute('href', '/s/abc/download');
    expect(screen.getByRole('link', { name: 'Download Göteborg as ZIP' })).toHaveAttribute(
        'href',
        '/s/abc/download?path=G%C3%B6teborg',
    );
    expect(screen.getByRole('link', { name: 'Download plan.txt' })).toHaveAttribute(
        'href',
        '/s/abc/download?path=plan.txt',
    );
});

test('an empty shared directory offers nothing to download', () => {
    render(<ShareView slug="abc" name="Trips" kind="dir" size={0} previewKind="" entries={[]} expiresAt="" />);

    expect(screen.queryByRole('link', { name: 'Download all' })).not.toBeInTheDocument();
    expect(screen.getByText('This folder is empty')).toBeInTheDocument();
});

test('a shared file keeps its single Download button', () => {
    render(<ShareView slug="abc" name="plan.pdf" kind="file" size={1000} previewKind="" entries={[]} expiresAt="" />);

    expect(screen.getByRole('link', { name: 'Download' })).toHaveAttribute('href', '/s/abc/download');
    expect(screen.queryByRole('link', { name: 'Download all' })).not.toBeInTheDocument();
});

const file = { size: 1500, modified_at: '2026-12-20T10:00:00Z', kind: 'file' } as const;

test('opens a file in a shared folder without downloading it', () => {
    render(
        <ShareView
            slug="abc123"
            name="Trips"
            kind="dir"
            size={0}
            previewKind=""
            expiresAt=""
            entries={[
                { ...file, name: 'Maps', path: 'Maps', kind: 'dir', preview_kind: '' },
                { ...file, name: 'Lake & boat.jpg', path: 'Lake & boat.jpg', preview_kind: 'image' },
            ]}
        />,
    );

    fireEvent.click(screen.getByText('Maps'));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();

    const row = screen.getByText('Lake & boat.jpg').closest('tr');
    if (!row) {
        throw new Error('The file is not in a row');
    }
    fireEvent.click(row.cells[1]);
    const dialog = screen.getByRole('dialog', { name: 'Lake & boat.jpg' });
    expect(within(dialog).getByRole('img')).toHaveAttribute('src', '/s/abc123/preview?path=Lake%20%26%20boat.jpg');
    expect(within(dialog).getByRole('link', { name: 'Download' })).toHaveAttribute(
        'href',
        '/s/abc123/download?path=Lake%20%26%20boat.jpg',
    );
});
