import { expect, test } from 'vitest';

import { hasDirectory, pickedFromInput, readDropped, takeDropped } from '@/lib/pickedFiles';

// Small stand-ins for the browser's FileSystemEntry tree.
function fileEntry(name: string, { unreadable = false } = {}): FileSystemEntry {
    return {
        name,
        isFile: true,
        isDirectory: false,
        file: (ok: (file: File) => void, fail: (err: Error) => void) =>
            queueMicrotask(() => (unreadable ? fail(new Error('NotReadableError')) : ok(new File(['x'], name)))),
    } as unknown as FileSystemEntry;
}

/** Hands out at most 100 children per readEntries call, as Chromium does. */
function dirEntry(name: string, children: FileSystemEntry[]): FileSystemEntry {
    return {
        name,
        isFile: false,
        isDirectory: true,
        createReader: () => {
            let at = 0;
            return {
                readEntries: (ok: (batch: FileSystemEntry[]) => void) =>
                    queueMicrotask(() => {
                        const batch = children.slice(at, at + 100);
                        at += batch.length;
                        ok(batch);
                    }),
            };
        },
    } as unknown as FileSystemEntry;
}

function paths(files: { file: File; dir: string }[]): string[] {
    return files.map(({ file, dir }) => (dir ? `${dir}/${file.name}` : file.name));
}

test('reads every file of a dropped directory with more than 100 entries, keeping its structure', async () => {
    const photos = Array.from({ length: 250 }, (_, i) => fileEntry(`photo-${String(i).padStart(3, '0')}.jpg`));
    const tree = dirEntry('Holiday', [...photos, dirEntry('Day two', [fileEntry('boat.jpg')]), dirEntry('Empty', [])]);

    const { files, unreadable } = await readDropped([{ entry: tree }]);

    expect(files).toHaveLength(251);
    expect(unreadable).toEqual([]);
    expect(paths(files)).toContain('Holiday/Day two/boat.jpg');
    expect(paths(files)).toContain('Holiday/photo-249.jpg');
    expect(files.find((f) => f.file.name === 'photo-000.jpg')?.dir).toBe('Holiday');
});

test('skips system files and everything inside system directories', async () => {
    const tree = dirEntry('Disk', [
        fileEntry('.DS_Store'),
        fileEntry('._report.pdf'),
        fileEntry('.syncthing.report.pdf.tmp'),
        fileEntry('report.pdf'),
        dirEntry('.Trashes', [dirEntry('501', [fileEntry('deleted.txt')])]),
        dirEntry('.Spotlight-V100', [fileEntry('store.db')]),
    ]);

    const { files, unreadable } = await readDropped([{ entry: tree }, { entry: fileEntry('.DS_Store') }]);

    expect(paths(files)).toEqual(['Disk/report.pdf']);
    expect(unreadable).toEqual([]);
});

test('a file that cannot be read does not stop the rest, and files and directories mix', async () => {
    const { files, unreadable } = await readDropped([
        { entry: fileEntry('loose.txt') },
        { file: new File(['x'], 'plain.txt') },
        { entry: dirEntry('Docs', [fileEntry('locked.pdf', { unreadable: true }), fileEntry('open.pdf')]) },
    ]);

    expect(paths(files)).toEqual(['Docs/open.pdf', 'loose.txt', 'plain.txt']);
    expect(unreadable).toEqual(['Docs/locked.pdf']);
});

test('takes drop entries synchronously and notices directories', () => {
    const dir = dirEntry('Holiday', []);
    const file = new File(['x'], 'a.txt');
    const dataTransfer = {
        items: [
            { kind: 'file', webkitGetAsEntry: () => dir, getAsFile: () => null },
            { kind: 'file', webkitGetAsEntry: () => null, getAsFile: () => file },
            { kind: 'string', webkitGetAsEntry: () => null, getAsFile: () => null },
        ],
        files: [],
    } as unknown as DataTransfer;

    const taken = takeDropped(dataTransfer);

    expect(taken).toEqual([{ entry: dir }, { file }]);
    expect(hasDirectory(taken)).toBe(true);
    expect(hasDirectory([{ file }])).toBe(false);
});

test('keeps the structure of a chosen directory and leaves system files out', () => {
    function relative(path: string): File {
        const file = new File(['x'], path.split('/').pop()!);
        Object.defineProperty(file, 'webkitRelativePath', { value: path });
        return file;
    }
    const list = [
        relative('Holiday/beach.jpg'),
        relative('Holiday/Day two/boat.jpg'),
        relative('Holiday/.DS_Store'),
        relative('Holiday/.Trashes/501/old.jpg'),
        new File(['x'], 'single.txt'),
    ] as unknown as FileList;

    expect(paths(pickedFromInput(list))).toEqual(['Holiday/beach.jpg', 'Holiday/Day two/boat.jpg', 'single.txt']);
});
