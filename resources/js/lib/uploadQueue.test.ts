import { expect, test, vi } from 'vitest';

import type { UploadCallbacks } from '@/lib/uploader';
import { createUploadQueue, folderRequests, keepUploadsPersonal, type UploadRequest } from '@/lib/uploadQueue';

interface Started {
    request: UploadRequest;
    callbacks: UploadCallbacks;
    cancel: ReturnType<typeof vi.fn>;
}

function fakeQueue(limit = 3) {
    const started: Started[] = [];
    const queue = createUploadQueue({
        limit,
        start: (request, callbacks) => {
            const cancel = vi.fn();
            started.push({ request, callbacks, cancel });
            return { cancel, promise: Promise.resolve() };
        },
    });

    return { queue, started };
}

function files(count: number, dir = ''): UploadRequest[] {
    return Array.from({ length: count }, (_, i) => ({ file: new File(['x'], `f${i}.txt`), folderId: 1, dir }));
}

const flush = () => new Promise<void>((resolve) => queueMicrotask(resolve));

test('runs only a few uploads at once, the rest wait their turn', async () => {
    const { queue, started } = fakeQueue();
    queue.add(files(1000));
    await flush();

    expect(started).toHaveLength(3);
    const items = queue.getSnapshot();
    expect(items.filter((item) => item.status === 'uploading')).toHaveLength(3);
    expect(items.filter((item) => item.status === 'waiting')).toHaveLength(997);

    started[0].callbacks.onSuccess();
    started[1].callbacks.onError('Network error');
    expect(started).toHaveLength(5);
    expect(started.map((s) => s.request.file.name)).toEqual(['f0.txt', 'f1.txt', 'f2.txt', 'f3.txt', 'f4.txt']);

    // The limit is shared between everything added to the queue.
    queue.add(files(2, 'Later'));
    expect(started).toHaveLength(5);
});

test('cancelling a waiting or running upload frees its place, and cancel all stops everything left', async () => {
    const { queue, started } = fakeQueue(2);
    queue.add(files(5));
    await flush();
    const [first, second, third] = queue.getSnapshot();

    queue.cancel(third.id); // waiting
    expect(started).toHaveLength(2);
    queue.cancel(first.id); // running
    expect(started[0].cancel).toHaveBeenCalled();
    expect(started.map((s) => s.request.file.name)).toEqual(['f0.txt', 'f1.txt', 'f3.txt']);

    started[1].callbacks.onSuccess();
    queue.cancelAll();
    await flush();
    expect(started[2].cancel).toHaveBeenCalled();
    expect(queue.getSnapshot().map((item) => [item.id, item.status])).toEqual([[second.id, 'done']]);

    // A late callback from a cancelled upload changes nothing.
    started[0].callbacks.onError('aborted');
    await flush();
    expect(queue.getSnapshot()).toHaveLength(1);
});

test('retry goes through the same queue and keeps the directory the upload started in', async () => {
    const { queue, started } = fakeQueue(1);
    const onFinished = vi.fn();
    queue.onFinished(onFinished);

    queue.add(folderRequests(7, 'Photos', [{ file: new File(['x'], 'a.jpg'), dir: 'Holiday' }]));
    started[0].callbacks.onError('Network error');
    await flush();

    // The person opens another directory and adds more there.
    queue.add(folderRequests(7, 'Taxes', [{ file: new File(['x'], 'b.pdf'), dir: '' }]));
    expect(started[1].request.dir).toBe('Taxes');

    const failed = queue.getSnapshot().find((item) => item.status === 'error')!;
    expect(failed.name).toBe('Holiday/a.jpg');
    queue.retry(failed.id);
    await flush();
    // It waits behind the running upload rather than starting at once.
    expect(started).toHaveLength(2);
    expect(queue.getSnapshot().find((item) => item.id === failed.id)?.status).toBe('waiting');

    started[1].callbacks.onSuccess();
    expect(started).toHaveLength(3);
    expect(started[2].request).toMatchObject({ folderId: 7, dir: 'Photos/Holiday' });
    started[2].callbacks.onSuccess();
    expect(onFinished.mock.calls.map(([target]) => target.dir)).toEqual(['Taxes', 'Photos/Holiday']);
});

test('retry all requeues every failed upload, but not files that could not be read', async () => {
    const { queue, started } = fakeQueue(3);
    queue.add(files(2));
    queue.addFailed('Docs/locked.pdf', 'Could not read');
    started[0].callbacks.onError('x');
    started[1].callbacks.onError('y');
    queue.retryFailed();
    await flush();

    expect(started).toHaveLength(4);
    expect(queue.getSnapshot().map((item) => item.status)).toEqual(['uploading', 'uploading', 'error']);

    queue.clearFailed();
    await flush();
    expect(queue.getSnapshot().map((item) => item.status)).toEqual(['uploading', 'uploading']);
});

test('tells subscribers once per batch of changes', async () => {
    const { queue, started } = fakeQueue(3);
    const listener = vi.fn();
    queue.subscribe(listener);
    queue.add(files(3));
    started.forEach((s) => {
        s.callbacks.onProgress(1);
        s.callbacks.onSuccess();
    });
    await flush();

    expect(listener).toHaveBeenCalledTimes(1);
});

test('reloads once per interval while hundreds finish, and once after the last', async () => {
    const { renderHook } = await import('@testing-library/react');
    const { useRefreshAfterUploads } = await import('@/lib/uploadQueue');
    vi.useFakeTimers();
    try {
        const { queue, started } = fakeQueue(500);
        const refresh = vi.fn();
        renderHook(() => useRefreshAfterUploads(queue, (target) => target.folderId === 1, refresh, 1000));

        queue.add(files(300));
        queue.add([{ file: new File(['x'], 'other.txt'), folderId: 2, dir: '' }]);
        started[0].callbacks.onSuccess();
        expect(refresh).toHaveBeenCalledTimes(1);
        for (const s of started.slice(1, 300)) {
            s.callbacks.onSuccess();
        }
        started[300].callbacks.onSuccess(); // Another folder: no reload for this page.
        expect(refresh).toHaveBeenCalledTimes(1);

        vi.advanceTimersByTime(1000);
        expect(refresh).toHaveBeenCalledTimes(2);
        vi.advanceTimersByTime(5000);
        expect(refresh).toHaveBeenCalledTimes(2);
    } finally {
        vi.useRealTimers();
    }
});

test('signing out, or someone else signing in, empties the queue and stops what is left', async () => {
    const { queue, started } = fakeQueue(2);
    const opened = keepUploadsPersonal(queue);
    opened('Folder', 1);
    queue.add(files(5));
    started[0].callbacks.onSuccess();
    opened('Home', 1);
    opened('Error');
    await flush();
    expect(queue.getSnapshot()).toHaveLength(5);

    opened('SignIn');
    await flush();
    expect(queue.getSnapshot()).toHaveLength(0);
    expect(started[1].cancel).toHaveBeenCalled();
    expect(started[2].cancel).toHaveBeenCalled();
    expect(started).toHaveLength(3);

    // The limit still holds for whoever comes next.
    opened('Folder', 2);
    queue.add(files(5));
    expect(started).toHaveLength(5);
    opened('Folder', 3);
    await flush();
    expect(queue.getSnapshot()).toHaveLength(0);
});
