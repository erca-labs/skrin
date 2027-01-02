import { Form, router } from '@inertiajs/react';
import { ChevronRightIcon, CopyIcon, DownloadIcon, ExternalLinkIcon, PlusIcon, Trash2Icon } from 'lucide-react';
import { type ReactNode, useEffect, useState } from 'react';

import { CopyableCode } from '@/components/CopyableCode';
import { DeviceIcon } from '@/components/DeviceIcon';
import { PhoneAction } from '@/components/PhoneAction';
import { RowLabel } from '@/components/RowLabel';
import { RowMenu } from '@/components/RowMenu';
import { StatusDot } from '@/components/StatusDot';
import { appLayout } from '@/layouts/AppLayout';
import { Button } from '@/components/ui/button';
import { DropdownMenuItem } from '@/components/ui/dropdown-menu';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { copyText } from '@/lib/clipboard';
import { formatLastSeen, formatSince } from '@/lib/format';
import { type RealtimeCursor, useRealtimeMessage } from '@/lib/realtime';

interface DeviceItem {
    id: number;
    name: string;
    kind: string;
    connected: boolean;
    paused: boolean;
    last_seen_at: string;
}

interface Props {
    user: {
        name: string;
        role: string;
    };
    devices: DeviceItem[];
    pairingCode?: string;
    macDownload?: string;
    realtime?: RealtimeCursor;
}

/** Steps that few people need, behind their title. */
function Disclosure({ title, children }: { title: string; children: ReactNode }) {
    return (
        <details className="group min-w-0 open:w-full">
            <summary className="inline-flex cursor-pointer list-none items-center gap-1.5 text-sm font-medium text-muted-foreground hover:text-foreground [&::-webkit-details-marker]:hidden">
                <ChevronRightIcon aria-hidden="true" className="size-4 transition-transform group-open:rotate-90" />
                {title}
            </summary>
            <div className="mt-3">{children}</div>
        </details>
    );
}

export default function Devices({ devices, pairingCode, macDownload, realtime }: Props) {
    const [liveDevices, setLiveDevices] = useState(devices);
    const [copiedCode, setCopiedCode] = useState(false);

    useEffect(() => setLiveDevices(devices), [devices]);

    useRealtimeMessage(
        (msg) => {
            if (msg.type !== 'devices.changed') {
                return;
            }
            const { upserts = [], removed_ids: removedIds = [] } = msg.payload;
            if (upserts.length === 0 && removedIds.length === 0) {
                return;
            }
            const removedSet = new Set(removedIds);
            setLiveDevices((prev) => {
                const kept = prev.filter((item) => !removedSet.has(item.id));
                const byId = new Map(kept.map((item) => [item.id, item]));
                for (const d of upserts) {
                    byId.set(d.id, d);
                }
                return Array.from(byId.values()).sort((a, b) => a.id - b.id);
            });
        },
        {
            cursor: realtime,
            types: ['devices.changed'],
            reloadOnly: ['devices'],
        },
    );

    const origin = window.location.origin;
    const deepLink = pairingCode
        ? `skrin://pair?server=${encodeURIComponent(origin)}&code=${encodeURIComponent(pairingCode)}`
        : '';

    return (
        <>
            <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="grid gap-1">
                    <h1>Devices</h1>
                    <p className="text-sm text-muted-foreground">
                        Pair a Mac that has the Skrin app to keep its folders in sync.
                    </p>
                </div>
                {!pairingCode && (
                    <Form id="pair" action="/devices/pairings" method="post" disableWhileProcessing>
                        {({ processing }) => (
                            <>
                                <Button type="submit" disabled={processing} className="max-md:hidden">
                                    <PlusIcon aria-hidden="true" />
                                    Pair a Mac
                                </Button>
                                <PhoneAction>
                                    <Button
                                        type="submit"
                                        form="pair"
                                        variant="round"
                                        aria-label="Pair a Mac"
                                        disabled={processing}
                                    >
                                        <PlusIcon aria-hidden="true" />
                                    </Button>
                                </PhoneAction>
                            </>
                        )}
                    </Form>
                )}
            </div>

            {pairingCode && (
                <section aria-label="Pairing code" className="grid gap-4 rounded-lg bg-muted p-4 md:p-5">
                    <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-4">
                        <div className="grid gap-1">
                            <code className="text-title-lg font-semibold tracking-[0.06em]">{pairingCode}</code>
                            <p className="text-sm text-muted-foreground">Works once, for 15 minutes.</p>
                        </div>
                        <div className="flex flex-wrap gap-2 max-md:w-full max-md:*:flex-1">
                            <Button variant="outline" onClick={() => void copyText(pairingCode).then(setCopiedCode)}>
                                <CopyIcon aria-hidden="true" />
                                {copiedCode ? 'Copied' : 'Copy code'}
                            </Button>
                            <Button asChild>
                                <a href={deepLink}>
                                    <ExternalLinkIcon aria-hidden="true" />
                                    Open Skrin app
                                </a>
                            </Button>
                        </div>
                    </div>
                    <p className="text-sm text-muted-foreground">
                        On the Mac you want to pair, open the Skrin app from here, or paste the code in it.
                    </p>
                    <div className="flex flex-wrap items-start justify-between gap-x-6 gap-y-3">
                        <Disclosure title="Pair from the command line">
                            <CopyableCode
                                code={`skrin-agent pair --server ${origin} --code ${pairingCode}`}
                                name="the pairing command"
                                className="bg-card"
                            />
                        </Disclosure>
                        <Form action="/devices/pairings" method="post" disableWhileProcessing>
                            {({ processing }) => (
                                <Button type="submit" variant="link" disabled={processing} className="min-h-0">
                                    New code
                                </Button>
                            )}
                        </Form>
                    </div>
                </section>
            )}

            {liveDevices.length > 0 && (
                <Table>
                    <TableHeader className="max-md:hidden">
                        <TableRow>
                            <TableHead>Name</TableHead>
                            <TableHead>Status</TableHead>
                            <TableHead>Last seen</TableHead>
                            <TableHead>
                                <span className="sr-only">Actions</span>
                            </TableHead>
                        </TableRow>
                    </TableHeader>
                    <TableBody>
                        {liveDevices.map((device) => {
                            const connected = device.connected && !device.paused;
                            const status = {
                                state: connected ? 'synced' : 'offline',
                                label: device.paused ? 'Paused' : device.connected ? 'Connected' : 'Sleeping',
                            } as const;

                            return (
                                <TableRow key={device.id}>
                                    <TableCell className="w-full max-w-0 max-md:first:after:left-15">
                                        <RowLabel
                                            icon={<DeviceIcon on={connected} />}
                                            name={device.name}
                                            factsClassName="md:hidden"
                                        >
                                            <StatusDot {...status} className="text-code" />
                                        </RowLabel>
                                    </TableCell>
                                    <TableCell className="max-md:hidden">
                                        <StatusDot {...status} />
                                    </TableCell>
                                    <TableCell className="text-sm whitespace-nowrap text-muted-foreground tabular-nums max-md:text-right">
                                        <span className="max-md:hidden">
                                            {device.connected
                                                ? 'Now'
                                                : device.last_seen_at
                                                  ? formatSince(device.last_seen_at)
                                                  : 'Never'}
                                        </span>
                                        {/* No heading says what the date is on a phone. */}
                                        {!device.connected && (
                                            <span className="md:hidden">
                                                {device.last_seen_at
                                                    ? formatLastSeen(device.last_seen_at)
                                                    : 'Never seen'}
                                            </span>
                                        )}
                                    </TableCell>
                                    <TableCell className="w-0 text-right max-md:pl-0">
                                        <RowMenu name={device.name} className="max-md:-mr-3">
                                            <DropdownMenuItem onSelect={() => router.delete(`/devices/${device.id}`)}>
                                                <Trash2Icon aria-hidden="true" />
                                                Remove device
                                            </DropdownMenuItem>
                                        </RowMenu>
                                    </TableCell>
                                </TableRow>
                            );
                        })}
                    </TableBody>
                </Table>
            )}

            <section className="mt-3 grid min-w-0 gap-4">
                {macDownload ? (
                    <>
                        <div className="grid gap-1">
                            <h2>Install Skrin on a Mac</h2>
                            <p className="max-w-2xl text-sm text-muted-foreground">
                                Open the download and drag Skrin to Applications. The first time you open Skrin, your
                                Mac says it can&rsquo;t verify the app. Choose Done, then go to System Settings, Privacy
                                &amp; Security, and click Open Anyway. After that Skrin keeps itself up to date.
                            </p>
                        </div>
                        <Button asChild variant="outline" className="justify-self-start">
                            <a href={macDownload}>
                                <DownloadIcon aria-hidden="true" />
                                Download for Mac
                            </a>
                        </Button>
                        <div className="grid min-w-0 gap-2">
                            <p className="text-sm text-muted-foreground">
                                Or skip those steps: open Terminal, paste this line, and press Return.
                            </p>
                            <CopyableCode
                                code={`curl -fsSL ${origin}/install-mac | sh`}
                                name="the install command for Mac"
                            />
                        </div>
                    </>
                ) : (
                    <h2>Install Skrin</h2>
                )}

                <Disclosure
                    title={macDownload ? 'Command line or Linux' : 'Build instructions, command line, or Linux'}
                >
                    <div className="grid min-w-0 gap-4">
                        {!macDownload && (
                            <div className="grid min-w-0 gap-2">
                                <p className="text-sm font-semibold">Build the Mac app from the repo</p>
                                <CopyableCode code="./scripts/build-macos-app.sh" name="the build command" />
                            </div>
                        )}

                        <div className="grid min-w-0 gap-2">
                            <p className="text-sm font-semibold">Command-line helper</p>
                            <CopyableCode code={`curl -fsSL ${origin}/install | sh`} name="the install command" />
                        </div>
                        <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-sm text-muted-foreground">
                            <span>Or download it for</span>
                            <Button asChild variant="link">
                                <a href="/downloads/agent/darwin/arm64">Apple Silicon</a>
                            </Button>
                            <Button asChild variant="link">
                                <a href="/downloads/agent/darwin/amd64">Intel Mac</a>
                            </Button>
                            <Button asChild variant="link">
                                <a href="/downloads/agent/linux/amd64">Linux</a>
                            </Button>
                        </div>
                    </div>
                </Disclosure>
            </section>
        </>
    );
}

Devices.layout = appLayout('devices');
