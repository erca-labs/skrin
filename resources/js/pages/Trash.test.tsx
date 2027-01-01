import { router } from '@inertiajs/react';
import { fireEvent, render, screen } from '@testing-library/react';
import { expect, test, vi } from 'vitest';

import Trash from '@/pages/Trash';

const user = { name: 'Pat', role: 'owner' };
const file = { folder_id: 4, folder_name: 'Documents', kind: 'file' as const, size: 2048 };
const inSkrin = {
    ...file,
    id: 7,
    name: 'Letter.pdf',
    original_path: 'Letter.pdf',
    deleted_at: '2026-12-20T10:00:00Z',
};
const onMac = {
    ...file,
    name: 'Budget.xlsx',
    original_path: 'Money/Budget.xlsx',
    deleted_at: '2026-12-24T10:00:00Z',
};

test('lists files deleted on a Mac with the others, newest first, and restores both kinds', () => {
    const post = vi.spyOn(router, 'post').mockImplementation(() => undefined);
    render(<Trash user={user} items={[inSkrin]} syncedItems={[onMac]} sizes={{ total: 2048, folders: {} }} />);

    const restore = screen.getAllByRole('button', { name: /^Restore / });
    expect(restore.map((button) => button.getAttribute('aria-label'))).toEqual([
        'Restore Budget.xlsx',
        'Restore Letter.pdf',
    ]);
    expect(screen.getByText(/in Trash now/)).toHaveTextContent('4');

    fireEvent.click(restore[0]);
    expect(post).toHaveBeenLastCalledWith('/trash/synced/4/restore', { path: 'Money/Budget.xlsx' });
    fireEvent.click(restore[1]);
    expect(post).toHaveBeenLastCalledWith('/trash/7/restore');
});

test("doesn't say that Trash is empty before the server has looked for files deleted on a Mac", () => {
    const { rerender } = render(<Trash user={user} items={[]} />);
    expect(screen.queryByText('Trash is empty')).not.toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent('Looking for files deleted on a Mac…');

    rerender(<Trash user={user} items={[]} syncedItems={[]} />);
    expect(screen.getByText('Trash is empty')).toBeInTheDocument();
});
