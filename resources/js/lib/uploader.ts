import { CLIENT_ID_HEADER, getClientId } from '@/lib/realtime';

const TUS_VERSION = '1.0.0';
const CHUNK_SIZE = 4 * 1024 * 1024; // 4 MiB chunks resume cleanly on flaky mobile Wi-Fi.
const MAX_RETRIES = 3;
const RESUME_PREFIX = 'skrin.tus.';

// macOS writes these beside your files, and Syncthing its half-copied ones; nobody chooses
// to send them. They match IsHidden (internal/storage/storage.go), which the server refuses.
const MAC_SYSTEM_NAMES = new Set(['.DS_Store', '.localized', '.Spotlight-V100', '.Trashes']);

export function isSystemFile(name: string): boolean {
    return (
        MAC_SYSTEM_NAMES.has(name.normalize('NFC')) ||
        name.startsWith('._') ||
        (name.startsWith('.syncthing.') && name.endsWith('.tmp'))
    );
}

/** Leaves system files out of a chosen or dropped file list, quietly. */
export function uploadableFiles(list: FileList | null): File[] {
    return Array.from(list ?? []).filter((file) => !isSystemFile(file.name));
}

export interface UploadCallbacks {
    onProgress: (uploadedBytes: number) => void;
    onSuccess: () => void;
    onError: (message: string) => void;
}

export interface UploadHandle {
    cancel: () => void;
    promise: Promise<void>;
}

function csrfToken(): string {
    return document.querySelector<HTMLMetaElement>('meta[name="csrf-token"]')?.content ?? '';
}

function encodeBase64(value: string): string {
    const bytes = new TextEncoder().encode(value);
    let binary = '';
    for (const byte of bytes) {
        binary += String.fromCharCode(byte);
    }

    return btoa(binary);
}

function resumeKey(folderId: number, dir: string, file: File): string {
    return `${RESUME_PREFIX}${folderId}:${dir}:${file.name}:${file.size}:${file.lastModified}`;
}

function tusHeaders(extra: Record<string, string> = {}): Record<string, string> {
    const token = csrfToken();
    return {
        'Tus-Resumable': TUS_VERSION,
        [CLIENT_ID_HEADER]: getClientId(),
        ...(token ? { 'X-CSRF-TOKEN': token } : {}),
        ...extra,
    };
}

/**
 * Uploads a file to /folders/{folderId}/uploads using tus 1.0.0 with resume,
 * chunked retries, and abort support.
 */
export function startTusUpload(
    folderId: number,
    dir: string,
    file: File,
    callbacks: UploadCallbacks,
    baseUrl?: string,
): UploadHandle {
    const endpoint = baseUrl ?? `/folders/${folderId}/uploads`;
    const key = `${resumeKey(folderId, dir, file)}:${endpoint}`;
    const controller = new AbortController();
    let cancelled = false;
    let uploadUrl = '';

    const promise = (async () => {
        try {
            let offset = 0;
            const savedUrl = window.localStorage.getItem(key);

            if (savedUrl) {
                const head = await fetch(savedUrl, {
                    method: 'HEAD',
                    headers: tusHeaders(),
                    signal: controller.signal,
                });
                if (head.ok) {
                    uploadUrl = savedUrl;
                    offset = Number(head.headers.get('Upload-Offset') ?? '0');
                } else {
                    window.localStorage.removeItem(key);
                }
            }

            if (!uploadUrl) {
                const metadata = [`filename ${encodeBase64(file.name)}`];
                if (dir) {
                    metadata.push(`dir ${encodeBase64(dir)}`);
                }

                const created = await fetch(endpoint, {
                    method: 'POST',
                    headers: tusHeaders({
                        'Upload-Length': String(file.size),
                        'Upload-Metadata': metadata.join(','),
                    }),
                    signal: controller.signal,
                });
                if (!created.ok) {
                    const detail = (await created.text()).trim();
                    throw new Error(detail || 'Could not start upload.');
                }

                const location = created.headers.get('Location');
                if (!location) {
                    throw new Error('Upload server did not return a Location header.');
                }
                uploadUrl = location;
                if (file.size > 0) {
                    window.localStorage.setItem(key, uploadUrl);
                }
            }

            callbacks.onProgress(offset);

            while (offset < file.size) {
                const end = Math.min(offset + CHUNK_SIZE, file.size);
                const chunk = file.slice(offset, end);
                offset = await patchWithRetry(uploadUrl, offset, chunk, controller.signal);
                callbacks.onProgress(offset);
            }

            window.localStorage.removeItem(key);
            callbacks.onSuccess();
        } catch (err) {
            if (cancelled || (err instanceof DOMException && err.name === 'AbortError')) {
                return;
            }
            const message = err instanceof Error ? err.message : 'Upload failed.';
            callbacks.onError(message);
        }
    })();

    return {
        promise,
        cancel: () => {
            cancelled = true;
            controller.abort();
            window.localStorage.removeItem(key);
            if (uploadUrl) {
                void fetch(uploadUrl, { method: 'DELETE', headers: tusHeaders() }).catch(() => undefined);
            }
        },
    };
}

async function patchWithRetry(url: string, offset: number, chunk: Blob, signal: AbortSignal): Promise<number> {
    let lastErr: unknown;

    for (let attempt = 0; attempt < MAX_RETRIES; attempt += 1) {
        try {
            const res = await fetch(url, {
                method: 'PATCH',
                headers: tusHeaders({
                    'Content-Type': 'application/offset+octet-stream',
                    'Upload-Offset': String(offset),
                }),
                body: chunk,
                signal,
            });
            if (res.status === 409) {
                const head = await fetch(url, { method: 'HEAD', headers: tusHeaders(), signal });
                if (head.ok) {
                    return Number(head.headers.get('Upload-Offset') ?? String(offset));
                }
            }
            if (!res.ok) {
                const detail = (await res.text()).trim();
                throw new Error(detail || 'Upload failed.');
            }

            return Number(res.headers.get('Upload-Offset') ?? String(offset + chunk.size));
        } catch (err) {
            if (err instanceof DOMException && err.name === 'AbortError') {
                throw err;
            }
            lastErr = err;
            if (attempt < MAX_RETRIES - 1) {
                await new Promise((resolve) => setTimeout(resolve, 400 * 2 ** attempt));
            }
        }
    }

    throw lastErr instanceof Error ? lastErr : new Error('Upload failed after retrying.');
}
