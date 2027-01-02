import { csrfToken } from '@/lib/csrf';
import { CLIENT_ID_HEADER, getClientId } from '@/lib/realtime';

/** An earlier copy of a file, kept when a synced Mac replaced it. */
export interface FileVersion {
    version_path: string;
    size: number;
    modified_at: string;
}

export interface VersionsApi {
    list: (folderId: number, path: string, signal: AbortSignal) => Promise<FileVersion[]>;
    /** Saves a copy of the version beside the file, and gives the copy's name. */
    restore: (folderId: number, versionPath: string) => Promise<string>;
}

async function read(response: Response): Promise<Record<string, unknown>> {
    if (!response.ok) {
        throw new Error(`The server answered ${response.status}`);
    }

    return (await response.json()) as Record<string, unknown>;
}

export const versionsApi: VersionsApi = {
    async list(folderId, path, signal) {
        const { versions } = await read(
            await fetch(`/folders/${folderId}/versions?path=${encodeURIComponent(path)}`, {
                headers: { Accept: 'application/json' },
                signal,
            }),
        );
        if (!Array.isArray(versions)) {
            throw new Error('The server gave no list');
        }

        return versions as FileVersion[];
    },
    async restore(folderId, versionPath) {
        const { name } = await read(
            await fetch(`/folders/${folderId}/versions/restore`, {
                method: 'POST',
                headers: {
                    Accept: 'application/json',
                    'Content-Type': 'application/json',
                    'X-CSRF-TOKEN': csrfToken(),
                    [CLIENT_ID_HEADER]: getClientId(),
                },
                body: JSON.stringify({ version_path: versionPath }),
            }),
        );

        return String(name);
    },
};
