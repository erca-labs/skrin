import { fireEvent, render, screen } from '@testing-library/react';
import { expect, test, vi } from 'vitest';

import { type UploadItem, UploadQueue } from '@/components/UploadQueue';

function noop() {}

test('shows progress, retry, cancel, and clear actions', () => {
    const onCancel = vi.fn();
    const onRetry = vi.fn();
    const onClearDone = vi.fn();

    render(
        <UploadQueue
            items={[
                { id: '1', name: 'clip.mp4', size: 1000, uploaded: 500, status: 'uploading' },
                { id: '2', name: 'done.pdf', size: 2000, uploaded: 2000, status: 'done' },
                { id: '3', name: 'bad.jpg', size: 500, uploaded: 0, status: 'error', error: 'Network error' },
            ]}
            onCancel={onCancel}
            onRetry={onRetry}
            onClearDone={onClearDone}
        />,
    );

    expect(screen.getByText('Uploading 1 file')).toBeInTheDocument();
    expect(screen.getByRole('progressbar', { name: 'Progress for clip.mp4' })).toHaveAttribute('aria-valuenow', '50');
    expect(screen.getByText('Network error')).toBeInTheDocument();
    expect(screen.getByRole('alert')).toHaveTextContent('One file could not be uploaded.');
    expect(screen.queryByRole('progressbar', { name: 'Overall upload progress' })).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Cancel clip.mp4' }));
    expect(onCancel).toHaveBeenCalledWith('1');

    fireEvent.click(screen.getByRole('button', { name: 'Retry bad.jpg' }));
    expect(onRetry).toHaveBeenCalledWith('3');

    fireEvent.click(screen.getByRole('button', { name: 'Clear finished' }));
    expect(onClearDone).toHaveBeenCalled();
});

test('a queue of 1,000 files shows one overall line, a few rows, and every failed file', () => {
    const items: UploadItem[] = Array.from({ length: 1000 }, (_, i) => {
        const name = `Holiday/photo-${i}.jpg`;
        if (i < 400) return { id: String(i), name, size: 100, uploaded: 100, status: 'done' };
        if (i < 403) return { id: String(i), name, size: 100, uploaded: 50, status: 'uploading' };
        if (i < 410) return { id: String(i), name, size: 100, uploaded: 0, status: 'error', error: 'Network error' };
        return { id: String(i), name, size: 100, uploaded: 0, status: 'waiting' };
    });
    const onCancelAll = vi.fn();
    const onRetryFailed = vi.fn();
    const onCancel = vi.fn();
    const onDismissFailed = vi.fn();

    render(
        <UploadQueue
            items={items}
            onDismissFailed={onDismissFailed}
            onCancel={onCancel}
            onRetry={noop}
            onClearDone={noop}
            onCancelAll={onCancelAll}
            onRetryFailed={onRetryFailed}
        />,
    );

    expect(screen.getByText('Uploading 593 files')).toBeInTheDocument();
    expect(screen.getByText('400 of 1,000 done · 590 waiting')).toBeInTheDocument();
    expect(screen.getByRole('progressbar', { name: 'Overall upload progress' })).toHaveAttribute('aria-valuenow', '40');
    // One overall bar stands in for a bar on every row.
    expect(screen.getAllByRole('progressbar')).toHaveLength(1);
    expect(screen.getByRole('alert')).toHaveTextContent('7 files could not be uploaded.');
    expect(screen.getAllByRole('button', { name: /^Retry Holiday/ })).toHaveLength(3);
    // The shared reason is said once.
    expect(screen.getAllByText('Network error')).toHaveLength(1);
    expect(screen.getByText('589 more files waiting · 400 more done')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Show all 7 failed' }));
    expect(screen.getAllByRole('button', { name: /^Retry Holiday/ })).toHaveLength(7);

    // Waiting files can be cancelled one by one.
    fireEvent.click(screen.getByRole('button', { name: 'Cancel Holiday/photo-410.jpg' }));
    expect(onCancel).toHaveBeenCalledWith('410');
    expect(screen.getAllByText('Waiting · 100 B')).toHaveLength(1);

    fireEvent.click(screen.getByRole('button', { name: 'Retry all' }));
    expect(onRetryFailed).toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Dismiss' }));
    expect(onDismissFailed).toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Cancel all' }));
    expect(onCancelAll).toHaveBeenCalled();
});

test('a large queue that has finished shows only its summary', () => {
    const items: UploadItem[] = Array.from({ length: 300 }, (_, i) => ({
        id: String(i),
        name: `f${i}.txt`,
        size: 10,
        uploaded: 10,
        status: 'done',
    }));
    render(<UploadQueue items={items} onCancel={noop} onRetry={noop} onClearDone={noop} />);

    expect(screen.getByText('300 of 300 done')).toBeInTheDocument();
    expect(screen.queryByText('f299.txt')).not.toBeInTheDocument();
    expect(screen.queryByText(/more done/)).not.toBeInTheDocument();
});
