import { router } from '@inertiajs/react';
import { fireEvent, render, screen } from '@testing-library/react';
import { expect, test, vi } from 'vitest';

import History from '@/pages/History';

test('tells versions of one file apart and restores the chosen one', () => {
    const post = vi.spyOn(router, 'post').mockImplementation(() => undefined);
    const version = {
        folder_id: 4,
        folder_name: 'Documents',
        original_path: 'Money/Budget.xlsx',
        name: 'Budget.xlsx',
        size: 2048,
    };
    render(
        <History
            user={{ name: 'Pat', role: 'owner' }}
            versions={[
                { ...version, version_path: 'b.xlsx', saved_at: '2025-12-24T15:30:00' },
                { ...version, version_path: 'a.xlsx', saved_at: '2025-12-24T09:10:00' },
            ]}
        />,
    );

    expect(screen.getAllByText('Documents / Money').length).toBeGreaterThan(0);
    fireEvent.click(screen.getByRole('button', { name: 'Restore Budget.xlsx from 24 Dec 2025, 09:10' }));
    expect(post).toHaveBeenCalledWith('/folders/4/history/restore', { version_path: 'a.xlsx' });
});
