import { useEffect, useRef, useSyncExternalStore } from 'react';

import type { PickedFile } from '@/lib/pickedFiles';
import { startTusUpload, type UploadCallbacks, type UploadHandle } from '@/lib/uploader';

/** How many uploads run at once. The rest wait their turn. */
export const UPLOAD_LIMIT = 3;

export type UploadStatus = 'waiting' | 'uploading' | 'done' | 'error';

export interface UploadItem {
    id: string;
    /** The file's name, with the directories it was dropped in: "Holiday/Day two/boat.jpg". */
    name: string;
    size: number;
    uploaded: number;
    status: UploadStatus;
    error?: string;
    /** False for a failure that trying again can't fix, such as a file the browser couldn't read. */
    retryable?: boolean;
}

/** Where one upload goes. It is fixed when the file is added, so it never follows later navigation. */
export interface UploadTarget {
    folderId: number;
    /** The directory inside the folder, '' for its top. */
    dir: string;
    /** The tus endpoint, when it isn't the folder's own (a drop link). */
    endpoint?: string;
}

export interface UploadRequest extends UploadTarget {
    file: File;
    /** What the queue shows, when it isn't the file's own name. */
    name?: string;
}

export type StartUpload = (request: UploadRequest, callbacks: UploadCallbacks) => UploadHandle;

interface Job {
    item: UploadItem;
    /** Kept until the upload is done, so a failed one can be tried again. */
    request?: UploadRequest;
    handle?: UploadHandle;
    running?: boolean;
}

export interface UploadQueueStore {
    add: (requests: UploadRequest[]) => void;
    /** Shows a file that couldn't even be read as failed, so it is counted and named. */
    addFailed: (name: string, error: string) => void;
    cancel: (id: string) => void;
    /** Cancels everything still waiting or uploading. */
    cancelAll: () => void;
    retry: (id: string) => void;
    retryFailed: () => void;
    clearDone: () => void;
    /** Removes the failed uploads from the list, without trying them again. */
    clearFailed: () => void;
    /** Cancels what's left and empties the list. */
    reset: () => void;
    subscribe: (listener: () => void) => () => void;
    getSnapshot: () => readonly UploadItem[];
    /** Called when one upload has finished, with where it went. */
    onFinished: (listener: (target: UploadTarget) => void) => () => void;
}

const defaultStart: StartUpload = (request, callbacks) =>
    startTusUpload(request.folderId, request.dir, request.file, callbacks, request.endpoint);

let nextId = 0;

export function createUploadQueue({
    limit = UPLOAD_LIMIT,
    start = defaultStart,
}: { limit?: number; start?: StartUpload } = {}): UploadQueueStore {
    const jobs = new Map<string, Job>();
    // Ids in the order they should start. Ids that are no longer waiting are skipped.
    let waiting: string[] = [];
    let running = 0;
    let snapshot: readonly UploadItem[] = [];
    let dirty = false;
    const listeners = new Set<() => void>();
    const finishedListeners = new Set<(target: UploadTarget) => void>();

    // Hundreds of small files finish close together: tell React once per tick, not once per change.
    function changed() {
        if (dirty) {
            return;
        }
        dirty = true;
        queueMicrotask(() => {
            dirty = false;
            snapshot = Array.from(jobs.values(), (job) => job.item);
            listeners.forEach((listener) => listener());
        });
    }

    function update(id: string, patch: Partial<UploadItem>) {
        const job = jobs.get(id);
        if (job) {
            job.item = { ...job.item, ...patch };
            changed();
        }
    }

    function pump() {
        while (running < limit && waiting.length > 0) {
            const id = waiting.shift()!;
            const job = jobs.get(id);
            if (!job || job.item.status !== 'waiting' || !job.request) {
                continue;
            }
            run(id, job, job.request);
        }
    }

    function settle(job: Job) {
        if (job.running) {
            job.running = false;
            job.handle = undefined;
            running -= 1;
        }
        pump();
    }

    function run(id: string, job: Job, request: UploadRequest) {
        running += 1;
        job.running = true;
        update(id, { status: 'uploading', uploaded: 0, error: undefined });
        job.handle = start(request, {
            onProgress: (uploaded) => {
                if (jobs.get(id) === job) {
                    update(id, { uploaded });
                }
            },
            onSuccess: () => {
                if (jobs.get(id) !== job) {
                    return;
                }
                job.request = undefined;
                update(id, { status: 'done', uploaded: job.item.size });
                settle(job);
                finishedListeners.forEach((listener) => listener(request));
            },
            onError: (error) => {
                if (jobs.get(id) !== job) {
                    return;
                }
                update(id, { status: 'error', error, retryable: true });
                settle(job);
            },
        });
    }

    function remove(id: string) {
        const job = jobs.get(id);
        if (!job) {
            return;
        }
        jobs.delete(id);
        if (job.running) {
            job.handle?.cancel();
            job.handle = undefined;
            job.running = false;
            running -= 1;
        }
        changed();
    }

    function requeue(id: string) {
        const job = jobs.get(id);
        if (!job || job.item.status !== 'error' || !job.request) {
            return;
        }
        update(id, { status: 'waiting', uploaded: 0, error: undefined });
        waiting.push(id);
    }

    return {
        add(requests) {
            for (const request of requests) {
                nextId += 1;
                const id = `upload-${nextId}`;
                jobs.set(id, {
                    request,
                    item: {
                        id,
                        name: request.name ?? request.file.name,
                        size: request.file.size,
                        uploaded: 0,
                        status: 'waiting',
                    },
                });
                waiting.push(id);
            }
            changed();
            pump();
        },
        addFailed(name, error) {
            nextId += 1;
            const id = `upload-${nextId}`;
            jobs.set(id, { item: { id, name, size: 0, uploaded: 0, status: 'error', error, retryable: false } });
            changed();
        },
        cancel(id) {
            remove(id);
            pump();
        },
        cancelAll() {
            for (const [id, job] of jobs) {
                if (job.item.status === 'waiting' || job.item.status === 'uploading') {
                    remove(id);
                }
            }
            waiting = [];
        },
        retry(id) {
            requeue(id);
            pump();
        },
        retryFailed() {
            for (const id of jobs.keys()) {
                requeue(id);
            }
            pump();
        },
        clearDone() {
            for (const [id, job] of jobs) {
                if (job.item.status === 'done') {
                    jobs.delete(id);
                }
            }
            changed();
        },
        clearFailed() {
            for (const [id, job] of jobs) {
                if (job.item.status === 'error') {
                    jobs.delete(id);
                }
            }
            changed();
        },
        reset() {
            for (const id of jobs.keys()) {
                remove(id);
            }
            waiting = [];
        },
        subscribe(listener) {
            listeners.add(listener);
            return () => listeners.delete(listener);
        },
        getSnapshot: () => snapshot,
        onFinished(listener) {
            finishedListeners.add(listener);
            return () => finishedListeners.delete(listener);
        },
    };
}

/**
 * Empties the queue when someone signs out or someone else signs in, since neither
 * reloads the page. Nobody else gets to see what they uploaded, or carries it on.
 * Call the returned function with every page that opens.
 */
export function keepUploadsPersonal(queue: UploadQueueStore) {
    let owner: number | undefined;

    return (component: string, userId?: number) => {
        const signedOut = component === 'SignIn';
        if (signedOut || (userId !== undefined && owner !== undefined && userId !== owner)) {
            queue.reset();
        }
        if (signedOut || userId !== undefined) {
            owner = userId;
        }
    };
}

/** The items of a queue, kept up to date. */
export function useUploadItems(queue: UploadQueueStore): readonly UploadItem[] {
    return useSyncExternalStore(queue.subscribe, queue.getSnapshot, queue.getSnapshot);
}

/**
 * Runs refresh after uploads finish, at most once per interval while many finish,
 * and once more after the last. One small upload refreshes straight away, as before.
 */
export function useRefreshAfterUploads(
    queue: UploadQueueStore,
    matches: (target: UploadTarget) => boolean,
    refresh: () => void,
    interval = 1500,
) {
    const latest = useRef({ matches, refresh });
    latest.current = { matches, refresh };

    useEffect(() => {
        let last = 0;
        let timer: number | undefined;

        function fire() {
            timer = undefined;
            last = Date.now();
            latest.current.refresh();
        }

        const stop = queue.onFinished((target) => {
            if (!latest.current.matches(target) || timer !== undefined) {
                return;
            }
            const wait = last + interval - Date.now();
            if (wait <= 0) {
                fire();
            } else {
                timer = window.setTimeout(fire, wait);
            }
        });

        return () => {
            stop();
            if (timer !== undefined) {
                window.clearTimeout(timer);
            }
        };
    }, [queue, interval]);
}

/**
 * Requests for files added while dir was open in a folder. Each keeps that directory,
 * with the directories it was dropped in below it.
 */
export function folderRequests(folderId: number, dir: string, picked: PickedFile[]): UploadRequest[] {
    return picked.map(({ file, dir: sub }) => ({
        file,
        folderId,
        dir: [dir, sub].filter(Boolean).join('/'),
        name: sub ? `${sub}/${file.name}` : file.name,
    }));
}

/** Every upload the folder pages start. It outlives navigation, so the limit holds across folders. */
export const folderUploadQueue = createUploadQueue();

/** Every upload the public drop page starts. */
export const dropUploadQueue = createUploadQueue();
