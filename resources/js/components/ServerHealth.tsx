import type { ReactNode } from 'react';

import { StatusDot } from '@/components/StatusDot';
import { AllWell, ProblemList, StatusGroup, StatusRow } from '@/components/StatusRows';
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

const connectionLabel = {
    direct: 'Connected',
    relay: 'Connected through a relay',
    none: 'Not connected',
} as const;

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

/** How the server is doing, with problems first. Its children are groups that go before the others. */
export function ServerHealth({ status, children }: { status: ServerStatus; children?: ReactNode }) {
    const { problems, sync, disks, uploads, backup, devices } = status;

    return (
        <>
            {problems.length === 0 ? (
                <AllWell>Everything is working.</AllWell>
            ) : (
                <ProblemList
                    problems={problems.map((problem) => ({
                        title: problem.title,
                        detail: problem.detail,
                        since: sinceLine(problem),
                    }))}
                />
            )}

            <div className="grid gap-8">
                {children}
                <StatusGroup title="Sync">
                    <StatusRow
                        label="Status"
                        detail={sync.configured && sync.since ? `Since ${formatDateTime(sync.since)}` : undefined}
                    >
                        {!sync.configured ? (
                            <span className="text-muted-foreground">Not set up on this server</span>
                        ) : sync.running ? (
                            <StatusDot state="synced" label="Running" className="text-foreground" />
                        ) : (
                            <StatusDot state="error" label="Not answering" />
                        )}
                    </StatusRow>
                    {sync.configured && (
                        <StatusRow label="Folders">
                            {sync.folders_failing === null
                                ? 'Not known while sync is down'
                                : sync.folders_failing === 0
                                  ? 'Every folder can sync'
                                  : sync.folders_failing === 1
                                    ? "1 folder can't sync"
                                    : `${sync.folders_failing} folders can't sync`}
                        </StatusRow>
                    )}
                    {sync.configured && (
                        <StatusRow
                            label="Last problem"
                            detail={
                                sync.last_problem
                                    ? `Since ${formatDateTime(sync.last_problem.at)}, ${
                                          sync.last_problem.solved_at
                                              ? `solved ${formatDateTime(sync.last_problem.solved_at)}`
                                              : 'not solved yet'
                                      }`
                                    : undefined
                            }
                        >
                            {sync.last_problem ? sync.last_problem.title : 'None so far'}
                        </StatusRow>
                    )}
                </StatusGroup>

                <StatusGroup title="Storage">
                    {disks.map((disk) => (
                        <StatusRow
                            key={disk.label}
                            label={disks.length === 1 ? 'Free space' : `Free space for ${disk.label.toLowerCase()}`}
                        >
                            {disk.free === null || disk.total === null ? (
                                <span className="text-muted-foreground">Couldn't read the disk just now</span>
                            ) : disk.low ? (
                                <StatusDot
                                    state="error"
                                    label={`Only ${formatBytes(disk.free)} free of ${formatBytes(disk.total)}`}
                                />
                            ) : (
                                <span className="tabular-nums">
                                    {formatBytes(disk.free)} free of {formatBytes(disk.total)}
                                </span>
                            )}
                        </StatusRow>
                    ))}
                    <StatusRow label="Unfinished uploads">
                        {uploads === null ? (
                            <span className="text-muted-foreground">Couldn't count them just now</span>
                        ) : uploads.count === 0 ? (
                            'None'
                        ) : (
                            <span className="tabular-nums">
                                {uploads.count === 1 ? '1 upload' : `${uploads.count} uploads`},{' '}
                                {formatBytes(uploads.bytes)} so far
                            </span>
                        )}
                    </StatusRow>
                    <StatusRow
                        label="Database backup"
                        detail={
                            backup.state === 'never'
                                ? 'Skrin looks for .backups/skrin.sqlite in its state folder.'
                                : backup.made_at
                                  ? backupLabel[backup.state]
                                  : undefined
                        }
                    >
                        {backup.made_at ? (
                            `Made ${formatDateTime(backup.made_at)}`
                        ) : backup.state === 'missing' ? (
                            <StatusDot state="error" label={backupLabel.missing} />
                        ) : (
                            backupLabel[backup.state]
                        )}
                    </StatusRow>
                </StatusGroup>

                <StatusGroup title="Devices">
                    {devices.length === 0 ? (
                        <p className="py-3 text-sm text-muted-foreground">
                            No devices yet. Connect a Mac in Devices to see it here.
                        </p>
                    ) : (
                        devices.map((device) => (
                            <StatusRow
                                key={device.id}
                                label={device.name}
                                detail={
                                    <>
                                        <span>{device.owner}</span>
                                        {device.connection === 'none' && (
                                            <span>{formatLastSeen(device.last_seen)}</span>
                                        )}
                                    </>
                                }
                            >
                                <StatusDot
                                    state={device.connection === 'none' ? 'offline' : 'synced'}
                                    label={connectionLabel[device.connection]}
                                    className="text-foreground"
                                />
                            </StatusRow>
                        ))
                    )}
                </StatusGroup>
            </div>

            {status.checked_at && (
                <p className="text-sm text-muted-foreground">Last full check {formatDateTime(status.checked_at)}</p>
            )}
        </>
    );
}
