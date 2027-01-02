import { act, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, expect, test, vi } from 'vite-plus/test';

import { RealtimeToastViewport } from '@/components/RealtimeToast';
import { clearToasts, notifyRemoteFolderEntries, pushToast } from '@/lib/toast';

beforeEach(() => {
    vi.useFakeTimers();
    clearToasts();
});

afterEach(() => {
    clearToasts();
    vi.useRealTimers();
});

test('coalesces rapid remote folder updates into one calm toast and dismisses cleanly', () => {
    render(<RealtimeToastViewport />);

    act(() => {
        notifyRemoteFolderEntries(
            {
                folder_id: 3,
                folder_name: 'Photos',
                summary: { action: 'removed', count: 1, name: 'notes.pdf' },
            },
            3,
        );
    });
    expect(screen.getByRole('status')).toHaveTextContent('Removed notes.pdf');

    // A burst in the same folder within the coalesce window combines into one calm summary.
    act(() => {
        notifyRemoteFolderEntries(
            {
                folder_id: 3,
                folder_name: 'Photos',
                summary: { action: 'added', count: 2 },
            },
            3,
        );
    });
    expect(screen.getAllByRole('status')).toHaveLength(1);
    expect(screen.getByRole('status')).toHaveTextContent('3 files changed in Photos');

    // Manual dismiss button removes the toast immediately.
    fireEvent.click(screen.getByRole('button', { name: 'Dismiss notification' }));
    expect(screen.queryByRole('status')).not.toBeInTheDocument();
});

test('auto-dismisses toasts after timeout', () => {
    render(<RealtimeToastViewport />);

    act(() => {
        pushToast({ message: 'Added report.pdf', durationMs: 3_000 });
    });
    expect(screen.getByText('Added report.pdf')).toBeInTheDocument();

    act(() => {
        vi.advanceTimersByTime(3_000);
    });
    expect(screen.queryByText('Added report.pdf')).not.toBeInTheDocument();
});

test('keeps paused toast visible across coalescing and replaces conflict snapshots cleanly', () => {
    render(<RealtimeToastViewport />);

    act(() => {
        pushToast({ message: 'Two versions of budget.xlsx', scopeKey: 'conflicts:1', coalesceMode: 'replace' });
    });
    const toast = screen.getByRole('status');
    expect(toast).toHaveTextContent('Two versions of budget.xlsx');

    // Focus pauses dismissal even if pointer leaves.
    fireEvent.focus(toast);
    fireEvent.pointerEnter(toast);
    fireEvent.pointerLeave(toast);

    // Coalescing conflict toast replaces text (not "2 files changed") and stays paused.
    act(() => {
        pushToast({ message: '2 files have two versions', scopeKey: 'conflicts:1', coalesceMode: 'replace' });
        vi.advanceTimersByTime(10_000);
    });
    expect(screen.getByRole('status')).toHaveTextContent('2 files have two versions');
});
