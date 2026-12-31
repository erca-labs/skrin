import { afterEach, beforeEach, expect, test, vi } from 'vitest';

import { startTusUpload } from '@/lib/uploader';

function createDeferred<T = void>() {
    let resolve!: (value: T | PromiseLike<T>) => void;
    let reject!: (reason?: unknown) => void;
    const promise = new Promise<T>((res, rej) => {
        resolve = res;
        reject = rej;
    });
    return { promise, resolve, reject };
}

beforeEach(() => {
    window.localStorage.clear();
});

afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
});

test.each([
    {
        label: 'folder upload',
        folderId: 42,
        dir: 'Photos',
        baseUrl: undefined,
        expectedEndpoint: '/folders/42/uploads',
        uploadUrl: '/folders/42/uploads/upload-1',
    },
    {
        label: 'drop link upload',
        folderId: 0,
        dir: '',
        baseUrl: '/s/drop-slug/uploads',
        expectedEndpoint: '/s/drop-slug/uploads',
        uploadUrl: '/s/drop-slug/uploads/upload-2',
    },
])(
    'cancelling $label removes the exact saved localStorage key even if DELETE fails',
    async ({ folderId, dir, baseUrl, expectedEndpoint, uploadUrl }) => {
        const file = new File(['hello world'], 'clip.mp4', {
            type: 'video/mp4',
            lastModified: 1700000000000,
        });
        const expectedKey = `skrin.tus.${folderId}:${dir}:${file.name}:${file.size}:${file.lastModified}:${expectedEndpoint}`;

        const patchStarted = createDeferred();
        let postCount = 0;

        const fetchMock = vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
            const method = init?.method ?? 'GET';
            if (method === 'POST') {
                postCount += 1;
                return new Response(null, {
                    status: 201,
                    headers: { Location: uploadUrl },
                });
            }
            if (method === 'PATCH') {
                patchStarted.resolve();
                return await new Promise<Response>((_resolve, reject) => {
                    init?.signal?.addEventListener('abort', () => {
                        reject(new DOMException('Aborted', 'AbortError'));
                    });
                });
            }
            if (method === 'DELETE') {
                throw new Error('network down');
            }
            throw new Error(`unexpected ${method}`);
        });

        vi.stubGlobal('fetch', fetchMock);

        const onError = vi.fn();
        const handle = startTusUpload(
            folderId,
            dir,
            file,
            {
                onProgress: vi.fn(),
                onSuccess: vi.fn(),
                onError,
            },
            baseUrl,
        );

        await patchStarted.promise;
        expect(window.localStorage.getItem(expectedKey)).toBe(uploadUrl);

        handle.cancel();
        await handle.promise;

        expect(window.localStorage.getItem(expectedKey)).toBeNull();
        expect(onError).not.toHaveBeenCalled();

        // A subsequent upload of the same file must start fresh with POST rather than HEAD.
        const secondPatch = createDeferred();
        fetchMock.mockImplementationOnce(async (_input: RequestInfo | URL, init?: RequestInit) => {
            if (init?.method === 'POST') {
                postCount += 1;
                return new Response(null, {
                    status: 201,
                    headers: { Location: `${uploadUrl}-fresh` },
                });
            }
            throw new Error(`expected POST, got ${init?.method}`);
        });
        fetchMock.mockImplementationOnce(async () => {
            secondPatch.resolve();
            return new Response(null, {
                status: 204,
                headers: { 'Upload-Offset': String(file.size) },
            });
        });

        const second = startTusUpload(
            folderId,
            dir,
            file,
            {
                onProgress: vi.fn(),
                onSuccess: vi.fn(),
                onError: vi.fn(),
            },
            baseUrl,
        );
        await secondPatch.promise;
        await second.promise;

        expect(postCount).toBe(2);
    },
);
