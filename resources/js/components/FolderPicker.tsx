import { ChevronRightIcon } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';

import { EntryIcon } from '@/components/EntryIcon';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';

interface Directory {
    name: string;
    path: string;
}

interface Props {
    /** The top-level folder to choose within. */
    folder: { id: number; name: string };
    /** The chosen place: a path inside the folder, or '' for its top. */
    value: string;
    onChange: (path: string) => void;
    /** Folders that can't be opened here, such as the ones being moved. */
    unavailable?: string[];
    /** Where the lists come from. The same function every time. */
    load?: (folderId: number, path: string, signal: AbortSignal) => Promise<Directory[]>;
}

async function loadDirectories(folderId: number, path: string, signal: AbortSignal): Promise<Directory[]> {
    const res = await fetch(`/folders/${folderId}/directories?path=${encodeURIComponent(path)}`, {
        headers: { Accept: 'application/json' },
        signal,
    });
    const data = (res.ok ? await res.json() : null) as { directories?: Directory[] } | null;
    if (!Array.isArray(data?.directories)) {
        throw new Error('The server gave no list of folders');
    }

    return data.directories;
}

/** Chooses a place in a folder by opening it. Where you are is what's chosen. */
export function FolderPicker({ folder, value, onChange, unavailable = [], load = loadDirectories }: Props) {
    const [directories, setDirectories] = useState<Directory[]>([]);
    const [state, setState] = useState<'loading' | 'shown' | 'failed'>('loading');
    const [attempt, setAttempt] = useState(0);
    const listRef = useRef<HTMLDivElement>(null);

    useEffect(() => {
        const abort = new AbortController();
        setState('loading');
        load(folder.id, value, abort.signal)
            .then((found) => {
                if (!abort.signal.aborted) {
                    setDirectories(found);
                    setState('shown');
                }
            })
            .catch(() => {
                if (!abort.signal.aborted) {
                    setState('failed');
                }
            });

        return () => abort.abort();
    }, [folder.id, value, attempt, load]);

    function open(path: string) {
        onChange(path);
        // The button that was pressed goes away, so keep the keyboard in the list.
        if (listRef.current) {
            listRef.current.focus();
            listRef.current.scrollTop = 0;
        }
    }

    const parts = value.split('/').filter(Boolean);
    const trail = [
        { name: folder.name, path: '' },
        ...parts.map((name, index) => ({ name, path: parts.slice(0, index + 1).join('/') })),
    ];

    return (
        <div className="grid min-w-0 gap-2">
            <nav aria-label="Move to" className="flex flex-wrap items-center gap-x-1 text-sm">
                {trail.map((step, index) => {
                    const here = index === trail.length - 1;

                    return (
                        <span key={step.path} className="inline-flex max-w-full min-w-0 items-center gap-1">
                            {index > 0 && (
                                <ChevronRightIcon
                                    aria-hidden="true"
                                    className="size-4 shrink-0 text-muted-foreground"
                                />
                            )}
                            {here ? (
                                <span aria-current="location" className="truncate py-1.5 font-semibold">
                                    {step.name}
                                </span>
                            ) : (
                                <button
                                    type="button"
                                    className="cursor-pointer truncate rounded-sm py-1.5 text-muted-foreground hover:text-foreground"
                                    onClick={() => open(step.path)}
                                >
                                    {step.name}
                                </button>
                            )}
                        </span>
                    );
                })}
            </nav>
            {/* One height whatever is in it, so the buttons below stay put from folder to folder. */}
            <div
                ref={listRef}
                role="group"
                aria-label={`Folders in ${trail[trail.length - 1].name}`}
                aria-busy={state === 'loading'}
                tabIndex={-1}
                className="h-60 overflow-y-auto overscroll-contain rounded-md border border-border outline-none"
            >
                {state === 'failed' ? (
                    <div className="grid h-full content-center justify-items-center gap-3 p-4 text-center">
                        <p role="alert" className="text-sm text-muted-foreground">
                            Could not open this folder. Check your connection.
                        </p>
                        <Button variant="outline" onClick={() => setAttempt((count) => count + 1)}>
                            Try again
                        </Button>
                    </div>
                ) : state === 'shown' && directories.length === 0 ? (
                    <p className="grid h-full place-content-center p-4 text-center text-sm text-muted-foreground">
                        No folders in here
                    </p>
                ) : (
                    // The last list stays, out of reach, until the next one is here.
                    <ul className={cn(state === 'loading' && 'pointer-events-none opacity-40')}>
                        {directories.map((directory) => (
                            <li key={directory.path} className="border-b border-border last:border-b-0">
                                <button
                                    type="button"
                                    disabled={state === 'loading' || unavailable.includes(directory.path)}
                                    className="flex min-h-12 w-full cursor-pointer items-center gap-3 px-3 text-left text-sm font-medium not-disabled:hover:bg-muted/60 not-disabled:active:bg-muted disabled:cursor-default disabled:opacity-40"
                                    onClick={() => open(directory.path)}
                                >
                                    <EntryIcon name={directory.name} kind="dir" />
                                    <span className="min-w-0 flex-1 truncate">{directory.name}</span>
                                    <ChevronRightIcon
                                        aria-hidden="true"
                                        className="size-4 shrink-0 text-muted-foreground"
                                    />
                                </button>
                            </li>
                        ))}
                    </ul>
                )}
            </div>
        </div>
    );
}
