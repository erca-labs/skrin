import { isSystemFile } from '@/lib/uploader';

/** A file to upload, with the directory it sat in relative to what was dropped or chosen. */
export interface PickedFile {
    file: File;
    /** Slash-separated, '' for a file dropped or chosen on its own. */
    dir: string;
}

/** What came out of reading a drop or a chosen directory. */
export interface PickedFiles {
    files: PickedFile[];
    /** Paths of files or directories the browser could not read. */
    unreadable: string[];
}

/** One thing dropped: a file or directory entry, or a plain file where entries aren't supported. */
export type DroppedItem = { entry: FileSystemEntry } | { file: File };

/**
 * Takes what was dropped, synchronously: the browser empties the DataTransfer as
 * soon as the drop event returns, so read it before awaiting anything.
 */
export function takeDropped(dataTransfer: DataTransfer): DroppedItem[] {
    const out: DroppedItem[] = [];
    const items = dataTransfer.items ? Array.from(dataTransfer.items) : [];

    if (items.length > 0) {
        for (const item of items) {
            if (item.kind !== 'file') {
                continue;
            }
            const entry = typeof item.webkitGetAsEntry === 'function' ? item.webkitGetAsEntry() : null;
            if (entry) {
                out.push({ entry });
                continue;
            }
            const file = item.getAsFile();
            if (file) {
                out.push({ file });
            }
        }

        return out;
    }

    return Array.from(dataTransfer.files ?? []).map((file) => ({ file }));
}

/** Whether a drop holds at least one directory. */
export function hasDirectory(items: DroppedItem[]): boolean {
    return items.some((item) => 'entry' in item && item.entry.isDirectory);
}

/** The plain files of a drop, leaving directories and system files out. */
export function droppedFilesOnly(items: DroppedItem[]): Promise<PickedFiles> {
    return readDropped(items.filter((item) => !('entry' in item) || item.entry.isFile));
}

function readFile(entry: FileSystemFileEntry): Promise<File> {
    return new Promise((resolve, reject) => entry.file(resolve, reject));
}

function readBatch(reader: FileSystemDirectoryReader): Promise<FileSystemEntry[]> {
    return new Promise((resolve, reject) => reader.readEntries(resolve, reject));
}

/** Reads every entry of a directory: Chromium returns at most 100 per readEntries call. */
async function readAllEntries(directory: FileSystemDirectoryEntry): Promise<FileSystemEntry[]> {
    const reader = directory.createReader();
    const all: FileSystemEntry[] = [];
    for (;;) {
        const batch = await readBatch(reader);
        if (batch.length === 0) {
            return all;
        }
        all.push(...batch);
    }
}

function join(dir: string, name: string): string {
    return dir ? `${dir}/${name}` : name;
}

async function walk(entry: FileSystemEntry, dir: string, out: PickedFiles): Promise<void> {
    // .DS_Store and friends are skipped, and so is everything inside .Trashes and the like.
    if (isSystemFile(entry.name)) {
        return;
    }

    if (entry.isFile) {
        try {
            out.files.push({ file: await readFile(entry as FileSystemFileEntry), dir });
        } catch {
            out.unreadable.push(join(dir, entry.name));
        }

        return;
    }

    if (!entry.isDirectory) {
        return;
    }

    const path = join(dir, entry.name);
    let children: FileSystemEntry[];
    try {
        children = await readAllEntries(entry as FileSystemDirectoryEntry);
    } catch {
        out.unreadable.push(path);

        return;
    }
    // Empty directories hold nothing to upload, so they are left out.
    await Promise.all(children.map((child) => walk(child, path, out)));
}

/** Reads a drop into files with their relative directories. One unreadable file doesn't stop the rest. */
export async function readDropped(items: DroppedItem[]): Promise<PickedFiles> {
    const out: PickedFiles = { files: [], unreadable: [] };
    await Promise.all(
        items.map(async (item) => {
            if ('file' in item) {
                if (!isSystemFile(item.file.name)) {
                    out.files.push({ file: item.file, dir: '' });
                }

                return;
            }
            await walk(item.entry, '', out);
        }),
    );
    // Reading runs side by side, so put the files back in the order a file browser shows them.
    const key = (picked: PickedFile) => join(picked.dir, picked.file.name);
    out.files.sort((a, b) => key(a).localeCompare(key(b)));

    return out;
}

/**
 * Turns files from an input into picked files. With webkitdirectory each file has a
 * webkitRelativePath such as "Holiday/Day two/boat.jpg", which keeps its structure.
 */
export function pickedFromInput(list: FileList | null): PickedFile[] {
    const out: PickedFile[] = [];
    for (const file of Array.from(list ?? [])) {
        const parts = (file.webkitRelativePath || file.name).split('/').filter(Boolean);
        if (parts.length === 0 || parts.some(isSystemFile)) {
            continue;
        }
        out.push({ file, dir: parts.slice(0, -1).join('/') });
    }

    return out;
}

/** Whether this browser can choose a whole directory: desktop browsers can, phones can't. */
export function canPickDirectories(): boolean {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
        return false;
    }
    const input = document.createElement('input');

    return 'webkitdirectory' in input && window.matchMedia('(pointer: fine)').matches;
}
