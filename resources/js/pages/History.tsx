import { router } from '@inertiajs/react';
import { HistoryIcon } from 'lucide-react';
import { useEffect, useState } from 'react';

import { Breadcrumbs } from '@/components/Breadcrumbs';
import { EmptyState } from '@/components/EmptyState';
import { EntryIcon } from '@/components/EntryIcon';
import { PhoneBar } from '@/components/PhoneBar';
import { RestoreActions } from '@/components/RestoreActions';
import { RowLabel } from '@/components/RowLabel';
import { appLayout } from '@/layouts/AppLayout';
import { Alert } from '@/components/ui/alert';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { formatBytes, formatLocation, formatVersionDate } from '@/lib/format';
import { type RealtimeCursor, useRealtimeMessage } from '@/lib/realtime';

interface VersionEntry {
    folder_id: number;
    folder_name: string;
    version_path: string;
    original_path: string;
    name: string;
    size: number;
    saved_at: string;
}

interface Props {
    user: {
        name: string;
        role: string;
    };
    /** Missing until the server has looked through the folders once. */
    versions?: VersionEntry[];
    notice?: string;
    realtime?: RealtimeCursor;
}

export default function History({ versions, notice, realtime }: Props) {
    const [liveVersions, setLiveVersions] = useState(versions);

    useEffect(() => setLiveVersions(versions), [versions]);

    useRealtimeMessage(
        (msg) => {
            if (msg.type !== 'history.changed') {
                return;
            }
            const { folder_id: folderId, versions: nextForFolder } = msg.payload;
            setLiveVersions((prev) =>
                [...(prev ?? []).filter((item) => item.folder_id !== folderId), ...nextForFolder].sort(
                    (a, b) => Date.parse(b.saved_at) - Date.parse(a.saved_at),
                ),
            );
        },
        {
            cursor: realtime,
            types: ['history.changed'],
            reloadOnly: ['versions'],
        },
    );

    return (
        <>
            <PhoneBar back={{ href: '/trash', label: 'Trash' }} />
            <div className="grid gap-3">
                <div className="max-md:hidden">
                    <Breadcrumbs items={[{ label: 'Trash', href: '/trash' }]} />
                </div>
                <div className="grid gap-1">
                    <h1>Version history</h1>
                    <p className="text-sm text-muted-foreground">
                        Earlier copies of files that were replaced or moved on a synced Mac.
                    </p>
                </div>
            </div>

            {notice && (
                <Alert>
                    <p className="text-sm">{notice}</p>
                </Alert>
            )}

            {liveVersions === undefined ? (
                <p role="status" className="text-sm text-muted-foreground">
                    Looking for earlier copies…
                </p>
            ) : liveVersions.length === 0 ? (
                <EmptyState icon={HistoryIcon} title="No previous versions yet">
                    When a synced Mac replaces a file, the copy it had before shows up here. Deleted files are in Trash.
                </EmptyState>
            ) : (
                <Table>
                    <TableHeader className="max-md:hidden">
                        <TableRow>
                            <TableHead>Name</TableHead>
                            <TableHead className="max-lg:hidden">From</TableHead>
                            <TableHead>Saved</TableHead>
                            <TableHead data-numeric>Size</TableHead>
                            <TableHead>
                                <span className="sr-only">Actions</span>
                            </TableHead>
                        </TableRow>
                    </TableHeader>
                    <TableBody>
                        {liveVersions.map((item) => (
                            <TableRow key={`${item.folder_id}:${item.version_path}`}>
                                <TableCell className="w-full max-w-0 max-md:first:after:left-15 lg:w-1/2">
                                    <RowLabel
                                        icon={<EntryIcon name={item.name} kind="file" />}
                                        name={item.name}
                                        factsClassName="flex-nowrap lg:hidden"
                                    >
                                        <span className="shrink-0 md:hidden">{formatVersionDate(item.saved_at)}</span>
                                        <span>{formatLocation(item.folder_name, item.original_path)}</span>
                                    </RowLabel>
                                </TableCell>
                                <TableCell
                                    title={formatLocation(item.folder_name, item.original_path)}
                                    className="w-1/2 max-w-0 truncate text-sm text-muted-foreground max-lg:hidden"
                                >
                                    {formatLocation(item.folder_name, item.original_path)}
                                </TableCell>
                                <TableCell className="text-sm whitespace-nowrap text-muted-foreground tabular-nums max-md:hidden">
                                    {formatVersionDate(item.saved_at)}
                                </TableCell>
                                <TableCell data-numeric>{formatBytes(item.size)}</TableCell>
                                <TableCell className="w-0 max-md:pl-0">
                                    <RestoreActions
                                        name={item.name}
                                        label={`${item.name} from ${formatVersionDate(item.saved_at)}`}
                                        onRestore={() =>
                                            router.post(`/folders/${item.folder_id}/history/restore`, {
                                                version_path: item.version_path,
                                            })
                                        }
                                    />
                                </TableCell>
                            </TableRow>
                        ))}
                    </TableBody>
                </Table>
            )}
        </>
    );
}

History.layout = appLayout('trash');
