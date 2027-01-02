import type { ReactNode } from 'react';

import { DeviceIcon } from '@/components/DeviceIcon';
import { StatusDot } from '@/components/StatusDot';
import { AllWell, DiskRow, ProblemList, StatusGroup, StatusRow } from '@/components/StatusRows';
import { formatBytes, formatDateTime, formatLastSeen } from '@/lib/format';

interface Problem {
    kind: string;
    title: string;
    detail: string;
    since: string | null;
}

interface Disk {
    label: string;
    free: number | null;
    total: number | null;
    low: boolean;
}

interface Device {
    id: number;
    name: string;
    owner: string;
    last_seen: string;
    connection: 'direct' | 'relay' | 'none';
    away: boolean;
}

export interface ServerStatus {
    checked_at: string | null;
    problems: Problem[];
    sync: {
        configured: boolean;
        running: boolean;
        since: string | null;
        folders_failing: number | null;
        last_problem: { title: string; at: string; solved_at: string | null } | null;
    };
    disks: Disk[];
    uploads: { count: number; bytes: number } | null;
    backup: {
        state: 'ok' | 'unchecked' | 'old' | 'damaged' | 'missing' | 'never' | 'unknown';
        made_at: string | null;
    };
    devices: Device[];
    messages: {
        on: boolean;
        last_delivery: { at: string; ok: boolean; reason?: string } | null;
    };
}

const backupLabel: Record<ServerStatus['backup']['state'], string> = {
    ok: 'Passed its check',
    unchecked: 'Not checked yet',
    old: 'More than 36 hours old',
    damaged: 'Failed its check',
    missing: 'The backup file is gone',
    never: 'No backup found',
    unknown: "Couldn't look at the backup folder just now",
};

function sinceLine(problem: Problem) {
    return problem.since ? `Since ${formatDateTime(problem.since)}` : undefined;
}

function foldersLine(failing: number | null) {
    switch (failing) {
        case null:
            return undefined;
        case 0:
            return 'Every folder can sync';
        case 1:
            return "1 folder can't sync";
        default:
            return `${failing} folders can't sync`;
    }
}

/** How the server is doing, with problems first. Its children go between those and the facts. */
export function ServerHealth({
    status,
    version,
    children,
}: {
    status: ServerStatus;
    /** The VersionRow, last among the facts. */
    version?: ReactNode;
    children?: ReactNode;
}) {
    const { problems, sync, disks, uploads, backup, devices } = status;
    const checked = status.checked_at ? `Checked ${formatDateTime(status.checked_at)}` : undefined;
    const folders = foldersLine(sync.folders_failing);

    return (
        <>
            {problems.length === 0 ? (
                <AllWell checked={checked}>Everything is working.</AllWell>
            ) : (
                <ProblemList
                    checked={checked}
                    problems={problems.map((problem) => ({
                        title: problem.title,
                        detail: problem.detail,
                        since: sinceLine(problem),
                    }))}
                />
            )}

            {children}

            {disks.length > 0 && (
                <StatusGroup title="Storage">
                    {disks.map((disk) => (
                        <DiskRow key={disk.label} {...disk} />
                    ))}
                </StatusGroup>
            )}

            <StatusGroup title="Status">
                <StatusRow
                    label="Sync"
                    detail={
                        sync.configured &&
                        (folders || sync.since) && (
                            <>
                                {folders && <span>{folders}</span>}
                                {sync.since && <span>Since {formatDateTime(sync.since)}</span>}
                            </>
                        )
                    }
                >
                    {!sync.configured ? (
                        'Not set up on this server'
                    ) : sync.running ? (
                        <StatusDot state="synced" label="Running" />
                    ) : (
                        <StatusDot state="error" label="Not answering" />
                    )}
                </StatusRow>
                {sync.configured && sync.last_problem && (
                    <StatusRow
                        label="Last sync problem"
                        detail={
                            <>
                                <span>Since {formatDateTime(sync.last_problem.at)}</span>
                                <span>
                                    {sync.last_problem.solved_at
                                        ? `Solved ${formatDateTime(sync.last_problem.solved_at)}`
                                        : 'Not solved yet'}
                                </span>
                            </>
                        }
                    >
                        {sync.last_problem.title}
                    </StatusRow>
                )}
                <StatusRow
                    label="Database backup"
                    detail={
                        backup.state === 'never' ? (
                            <span className="whitespace-normal!">
                                Skrin looks for .backups/skrin.sqlite in its state folder.
                            </span>
                        ) : (
                            backup.made_at && <span>{backupLabel[backup.state]}</span>
                        )
                    }
                >
                    {backup.made_at ? (
                        formatDateTime(backup.made_at)
                    ) : backup.state === 'missing' ? (
                        <StatusDot state="error" label={backupLabel.missing} />
                    ) : (
                        backupLabel[backup.state]
                    )}
                </StatusRow>
                {uploads?.count !== 0 && (
                    <StatusRow
                        label="Unfinished uploads"
                        detail={uploads && uploads.bytes > 0 && <span>{formatBytes(uploads.bytes)} so far</span>}
                    >
                        {uploads === null ? "Couldn't count them just now" : uploads.count}
                    </StatusRow>
                )}
                {version}
            </StatusGroup>

            <StatusGroup title="Devices">
                {devices.length === 0 ? (
                    <p className="py-2 text-sm text-muted-foreground">
                        No devices yet. Connect a Mac in Devices to see it here.
                    </p>
                ) : (
                    devices.map((device) => (
                        <StatusRow
                            key={device.id}
                            label={device.name}
                            icon={<DeviceIcon on={device.connection !== 'none'} />}
                            detail={
                                <>
                                    <span>{device.owner}</span>
                                    {device.connection === 'relay' && <span>Through a relay</span>}
                                    {device.connection === 'none' && <span>{formatLastSeen(device.last_seen)}</span>}
                                </>
                            }
                        >
                            <StatusDot
                                state={device.connection === 'none' ? 'offline' : 'synced'}
                                label={device.connection === 'none' ? 'Not connected' : 'Connected'}
                            />
                        </StatusRow>
                    ))
                )}
            </StatusGroup>
        </>
    );
}
