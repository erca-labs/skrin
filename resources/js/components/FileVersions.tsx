import { type ReactNode, useEffect, useState } from 'react';

import { Button } from '@/components/ui/button';
import { formatBytes, formatVersionDate } from '@/lib/format';
import { cn } from '@/lib/utils';
import { type FileVersion, type VersionsApi, versionsApi } from '@/lib/versions';

interface Props {
    folderId: number;
    file: { path: string; size: number; modified_at: string };
    /** Called when a copy of an earlier version is in the folder. */
    onRestored: () => void;
    /** Where the versions come from, for /design. */
    api?: VersionsApi;
}

/** What became of the button to restore a version. */
type Restore = { state: 'busy' | 'failed' } | { state: 'done'; name: string };

/** The file as it is now and as it was before, newest first, with a way to get each earlier version back. */
export function FileVersions({ folderId, file, onRestored, api = versionsApi }: Props) {
    const [versions, setVersions] = useState<FileVersion[] | 'failed' | null>(null);
    const [attempt, setAttempt] = useState(0);
    const [restores, setRestores] = useState<Record<string, Restore>>({});

    useEffect(() => {
        const abort = new AbortController();
        setVersions(null);
        api.list(folderId, file.path, abort.signal).then(
            (found) => !abort.signal.aborted && setVersions(found),
            () => !abort.signal.aborted && setVersions('failed'),
        );

        return () => abort.abort();
    }, [api, folderId, file.path, file.modified_at, attempt]);

    async function restore(version: FileVersion) {
        const mark = (result: Restore) => setRestores((all) => ({ ...all, [version.version_path]: result }));
        mark({ state: 'busy' });
        try {
            mark({ state: 'done', name: await api.restore(folderId, version.version_path) });
            onRestored();
        } catch {
            mark({ state: 'failed' });
        }
    }

    const earlier = Array.isArray(versions) ? versions : [];

    return (
        <section aria-label="Versions" className="grid gap-3">
            <h3 className="text-sm font-semibold">Versions</h3>
            <ol className="grid">
                <Version
                    current
                    date={file.modified_at}
                    detail={formatBytes(file.size)}
                    end={<span className="text-sm text-muted-foreground">Current</span>}
                />
                {earlier.map((version) => {
                    const restored = restores[version.version_path];

                    return (
                        <Version
                            key={version.version_path}
                            date={version.modified_at}
                            detail={
                                restored?.state === 'done' ? (
                                    <span role="status">Saved as {restored.name}</span>
                                ) : restored?.state === 'failed' ? (
                                    <span role="alert" className="text-down-text">
                                        Could not restore it. Try again.
                                    </span>
                                ) : (
                                    formatBytes(version.size)
                                )
                            }
                            end={
                                restored?.state !== 'done' && (
                                    <Button
                                        variant="link"
                                        className="relative min-h-0 after:absolute after:-inset-3 disabled:no-underline"
                                        aria-label={`Restore the version from ${formatVersionDate(version.modified_at)}`}
                                        disabled={restored?.state === 'busy'}
                                        onClick={() => void restore(version)}
                                    >
                                        {restored?.state === 'busy' ? 'Restoring…' : 'Restore'}
                                    </Button>
                                )
                            }
                        />
                    );
                })}
            </ol>
            {versions === 'failed' ? (
                <p role="alert" className="text-sm text-muted-foreground">
                    Could not load earlier versions.{' '}
                    <Button
                        variant="link"
                        className="min-h-0 align-baseline"
                        onClick={() => setAttempt((count) => count + 1)}
                    >
                        Try again
                    </Button>
                </p>
            ) : (
                versions && (
                    <p className="text-code text-pretty text-muted-foreground">
                        {earlier.length > 0
                            ? 'Restoring saves a copy next to this file. Earlier versions are kept for 30 days.'
                            : 'When a synced Mac changes this file, the version before it is kept here for 30 days.'}
                    </p>
                )
            )}
        </section>
    );
}

function Version({
    date,
    detail,
    end,
    current = false,
}: {
    date: string;
    detail: ReactNode;
    end: ReactNode;
    current?: boolean;
}) {
    return (
        <li className="group/version relative flex min-h-13 items-start gap-3 last:min-h-0 max-md:min-h-14.5 max-md:last:min-h-0">
            {/* The line from this version's dot to the next one's. */}
            <span
                aria-hidden="true"
                className="absolute top-4 -bottom-1 left-[4.5px] w-px bg-border group-last/version:hidden"
            />
            <span
                aria-hidden="true"
                className={cn(
                    'relative mt-1.5 size-2.5 shrink-0 rounded-full',
                    current ? 'bg-primary ring-4 ring-selected' : 'border-[1.5px] border-input bg-panel max-lg:bg-card',
                )}
            />
            <span className="grid min-w-0 flex-1">
                <span className="text-sm font-medium tabular-nums">{formatVersionDate(date)}</span>
                <span className="text-code wrap-anywhere text-muted-foreground tabular-nums">{detail}</span>
            </span>
            {end}
        </li>
    );
}
