import { render, screen } from '@testing-library/react';
import { expect, test } from 'vitest';

import Conflicts from '@/pages/Conflicts';

test('renders plain-English conflict cards and resolution actions', () => {
    render(
        <Conflicts
            user={{ name: 'Pat', role: 'owner' }}
            conflicts={[
                {
                    folder_id: 1,
                    folder_name: 'My files',
                    conflict_path: 'Budget.sync-conflict-20261225-120000-MAC.xlsx',
                    original_path: 'Budget.xlsx',
                    name: 'Budget.xlsx',
                    conflict_size: 4096,
                    original_size: 2048,
                    original_exists: true,
                    conflict_modified: '2026-12-25T12:00:00Z',
                    original_modified: '2026-12-25T11:30:00Z',
                    created_label: '25 Dec',
                },
            ]}
        />,
    );

    expect(screen.getByRole('heading', { name: 'Two versions of Budget.xlsx' })).toBeInTheDocument();
    for (const [name, choice] of [
        ['Keep current', 'keep_original'],
        ['Use other version', 'keep_conflict'],
        ['Keep both', 'keep_both'],
    ]) {
        const form = screen.getByRole('button', { name }).closest('form')!;
        expect(form).toHaveAttribute('action', '/folders/1/conflicts/resolve');
        expect(Object.fromEntries(new FormData(form))).toEqual({
            conflict_path: 'Budget.sync-conflict-20261225-120000-MAC.xlsx',
            choice,
        });
    }
});
