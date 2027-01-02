import { Form } from '@inertiajs/react';
import { CheckCircle2Icon } from 'lucide-react';
import { type ReactNode, useEffect, useState } from 'react';

import { Breadcrumbs } from '@/components/Breadcrumbs';
import { EmptyState } from '@/components/EmptyState';
import { EntryIcon } from '@/components/EntryIcon';
import { PhoneBar } from '@/components/PhoneBar';
import { RowLabel } from '@/components/RowLabel';
import { appLayout } from '@/layouts/AppLayout';
import { Alert } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { formatBytes, formatLocation, formatVersionDate } from '@/lib/format';
import { type RealtimeCursor, useRealtimeMessage } from '@/lib/realtime';

interface ConflictEntry {
    folder_id: number;
    folder_name: string;
    conflict_path: string;
    original_path: string;
    name: string;
    conflict_size: number;
    original_size: number;
    original_exists: boolean;
    conflict_modified: string;
    original_modified: string;
    created_label: string;
}

interface Props {
    user: {
        name: string;
        role: string;
    };
    conflicts: ConflictEntry[];
    notice?: string;
    realtime?: RealtimeCursor;
}

/** One of the two files, with the button that keeps it. */
function Version({
    title,
    name,
    size,
    modified,
    removed = false,
    children,
}: {
    title: string;
    name: string;
    size: number;
    modified: string;
    removed?: boolean;
    children: ReactNode;
}) {
    return (
        <div className="grid content-between gap-4 rounded-lg bg-muted p-4">
            <RowLabel icon={<EntryIcon name={name} kind="file" />} name={title}>
                {removed ? (
                    <span>Removed on the server</span>
                ) : (
                    <>
                        <span>{formatVersionDate(modified)}</span>
                        <span>{formatBytes(size)}</span>
                    </>
                )}
            </RowLabel>
            {children}
        </div>
    );
}

function Choice({
    item,
    choice,
    children,
}: {
    item: ConflictEntry;
    choice: 'keep_original' | 'keep_conflict' | 'keep_both';
    children: string;
}) {
    return (
        <Form action={`/folders/${item.folder_id}/conflicts/resolve`} method="post" className="grid md:justify-start">
            <input type="hidden" name="conflict_path" value={item.conflict_path} />
            <input type="hidden" name="choice" value={choice} />
            <Button type="submit" variant="outline">
                {children}
            </Button>
        </Form>
    );
}

export default function Conflicts({ conflicts, notice, realtime }: Props) {
    const [liveConflicts, setLiveConflicts] = useState(conflicts);

    useEffect(() => setLiveConflicts(conflicts), [conflicts]);

    useRealtimeMessage(
        (msg) => {
            if (msg.type !== 'conflicts.changed') {
                return;
            }
            const { folder_id: folderId, conflicts: nextForFolder } = msg.payload;
            setLiveConflicts((prev) => [...prev.filter((item) => item.folder_id !== folderId), ...nextForFolder]);
        },
        {
            cursor: realtime,
            types: ['conflicts.changed'],
            reloadOnly: ['conflicts'],
        },
    );

    return (
        <>
            <PhoneBar back={{ href: '/', label: 'Folders' }} />
            <div className="grid gap-3">
                <div className="max-md:hidden">
                    <Breadcrumbs items={[{ label: 'Folders', href: '/' }]} />
                </div>
                <div className="grid gap-1">
                    <h1>Conflicts</h1>
                    <p className="text-sm text-muted-foreground">
                        When a file changes on two devices while offline, Skrin saves both copies here so nothing is
                        lost.
                    </p>
                </div>
            </div>

            {notice && (
                <Alert>
                    <p className="text-sm">{notice}</p>
                </Alert>
            )}

            {liveConflicts.length === 0 ? (
                <EmptyState icon={CheckCircle2Icon} title="No conflicts to review" iconClassName="text-up-text">
                    Every synced file has a single clean version.
                </EmptyState>
            ) : (
                <div className="grid gap-10">
                    {liveConflicts.map((item) => (
                        <article key={`${item.folder_id}:${item.conflict_path}`} className="grid gap-4">
                            <div className="grid min-w-0 gap-0.5">
                                <h2 className="wrap-anywhere">Two versions of {item.name}</h2>
                                <p className="text-sm wrap-anywhere text-muted-foreground">
                                    In {formatLocation(item.folder_name, item.original_path)}, found{' '}
                                    {item.created_label}
                                </p>
                            </div>

                            <div className="grid gap-3 md:grid-cols-2">
                                <Version
                                    title="Current version"
                                    name={item.name}
                                    size={item.original_size}
                                    modified={item.original_modified}
                                    removed={!item.original_exists}
                                >
                                    <Choice item={item} choice="keep_original">
                                        Keep current
                                    </Choice>
                                </Version>
                                <Version
                                    title="From the other device"
                                    name={item.name}
                                    size={item.conflict_size}
                                    modified={item.conflict_modified}
                                >
                                    <Choice item={item} choice="keep_conflict">
                                        Use other version
                                    </Choice>
                                </Version>
                            </div>
                            <Choice item={item} choice="keep_both">
                                Keep both
                            </Choice>
                        </article>
                    ))}
                </div>
            )}
        </>
    );
}

Conflicts.layout = appLayout('files');
