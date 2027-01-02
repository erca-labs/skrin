import { DownloadIcon, EllipsisIcon, PencilIcon, PlusIcon, Trash2Icon, UploadIcon } from 'lucide-react';
import { type ReactNode, useEffect, useState } from 'react';

import { ActionResult } from '@/components/ActionResult';
import { AdminHeader } from '@/components/AdminHeader';
import { AppTile } from '@/components/AppTile';
import { Breadcrumbs } from '@/components/Breadcrumbs';
import { CheckboxField } from '@/components/CheckboxField';
import { CopyableCode } from '@/components/CopyableCode';
import { DeviceIcon } from '@/components/DeviceIcon';
import { EmptyState } from '@/components/EmptyState';
import { EntryIcon } from '@/components/EntryIcon';
import { OneTimeLink } from '@/components/OneTimeLink';
import { PagePlaceholder } from '@/components/PagePlaceholder';
import { PasswordInput } from '@/components/PasswordInput';
import { FilePreview } from '@/components/FilePreview';
import { FilePreviewDialog } from '@/components/FilePreviewDialog';
import { FilePanel, FileSheet } from '@/components/FilePanel';
import { FolderMenu, type ViewMode } from '@/components/FolderMenu';
import { FolderPicker } from '@/components/FolderPicker';
import { PhoneBarButtons } from '@/components/PhoneBar';
import { PreviewImage } from '@/components/PreviewImage';
import { RealtimeToastCard } from '@/components/RealtimeToast';
import { RestoreActions } from '@/components/RestoreActions';
import { RowLabel } from '@/components/RowLabel';
import { RowMenu } from '@/components/RowMenu';
import { SearchField } from '@/components/SearchField';
import { SelectionBar } from '@/components/SelectionBar';
import { SessionList, type SignedInSession } from '@/components/SessionList';
import { SettingsSection } from '@/components/SettingsSection';
import { SortableHead } from '@/components/SortableHead';
import { StatusDot } from '@/components/StatusDot';
import { AllWell, DiskRow, ProblemList, StatusGroup, StatusRow } from '@/components/StatusRows';
import { UploadButton } from '@/components/UploadButton';
import { type UploadItem, UploadQueue } from '@/components/UploadQueue';
import { UpdateNotice, VersionRow } from '@/components/VersionStatus';
import { Wordmark } from '@/components/Wordmark';
import { Alert } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import {
    Dialog,
    DialogClose,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogTitle,
    DialogTrigger,
} from '@/components/ui/dialog';
import { DropdownMenuItem, DropdownMenuSeparator } from '@/components/ui/dropdown-menu';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Segmented, SegmentedItem } from '@/components/ui/segmented';
import { Select } from '@/components/ui/select';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { type Sorting, sortingBy } from '@/lib/sorting';
import type { VersionsApi } from '@/lib/versions';

function Section({ title, children }: { title: string; children: ReactNode }) {
    return (
        <section className="grid gap-4">
            <h2 className="border-b border-border pb-2">{title}</h2>
            {children}
        </section>
    );
}

// A folder of 400 photos part-way through, for the large queue states.
function sampleFolderUpload(failures: number): UploadItem[] {
    return Array.from({ length: 400 }, (_, i): UploadItem => {
        const name = `Holiday 2026/Day ${(i % 5) + 1}/IMG_${4100 + i}.jpg`;
        const size = 2_400_000 + ((i * 37_000) % 900_000);
        if (i < 120) return { id: String(i), name, size, uploaded: size, status: 'done' };
        if (i < 120 + failures)
            return {
                id: String(i),
                name,
                size,
                uploaded: 0,
                status: 'error',
                error: 'Could not upload this file. Check your connection and try again.',
                retryable: true,
            };
        if (i < 123 + failures)
            return { id: String(i), name, size, uploaded: Math.round(size * 0.3 * (i - 119)), status: 'uploading' };
        return { id: String(i), name, size, uploaded: 0, status: 'waiting' };
    });
}

const swatches = [
    ['Background', 'bg-background'],
    ['Card', 'bg-card'],
    ['Panel', 'bg-panel'],
    ['Muted', 'bg-muted'],
    ['Main action', 'bg-action'],
    ['Primary', 'bg-primary'],
    ['Selected', 'bg-selected'],
    ['Text', 'bg-foreground'],
    ['Synced', 'bg-up'],
    ['Error', 'bg-down'],
    ['Alert', 'bg-alert'],
] as const;

const sampleSessions: SignedInSession[] = [
    {
        id: 'a',
        device: 'Safari on Mac',
        ip_address: '192.168.1.20',
        last_active: new Date().toISOString(),
        current: true,
    },
    {
        id: 'b',
        device: 'Safari on iPhone',
        ip_address: '100.64.0.7',
        last_active: new Date(Date.now() - 3 * 3_600_000).toISOString(),
        current: false,
    },
];

const textExample = `data:text/plain,${encodeURIComponent('# Packing list\n\n- Passports\n- Chargers\n- **Sunscreen**')}`;

/** A moment of silence. */
const audioExample =
    'data:audio/wav;base64,UklGRnQAAABXQVZFZm10IBAAAAABAAEAQB8AAEAfAAABAAgAZGF0YVAAAACAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgA==';

function loadSampleDirectories(_folderId: number, path: string) {
    const names = path === '' ? ['Archive', 'Recipes', 'Trips'] : path === 'Recipes' ? ['Baking', 'Christmas'] : [];

    return Promise.resolve(names.map((name) => ({ name, path: path === '' ? name : `${path}/${name}` })));
}

function SampleFolderPicker() {
    const [path, setPath] = useState('');

    return (
        <FolderPicker
            folder={{ id: 1, name: 'Family' }}
            value={path}
            onChange={setPath}
            unavailable={['Trips']}
            load={loadSampleDirectories}
        />
    );
}

function SampleFileDialog() {
    const [open, setOpen] = useState(false);

    return (
        <>
            <Button variant="outline" className="justify-self-start" onClick={() => setOpen(true)}>
                Open a file
            </Button>
            <FilePreviewDialog
                file={
                    open
                        ? {
                              name: 'Budget 2026.xlsx',
                              path: 'Budget 2026.xlsx',
                              size: 48_000,
                              modified_at: '2026-12-28T10:00:00Z',
                              preview_kind: '',
                          }
                        : null
                }
                href={() => '#'}
                onClose={() => setOpen(false)}
            />
        </>
    );
}

const sampleFile = {
    name: 'Budget 2026.xlsx',
    path: 'Budget 2026.xlsx',
    size: 38_900,
    modified_at: '2026-12-28T14:32:00',
    preview_kind: '',
} as const;

const sampleVersions: VersionsApi = {
    list: () =>
        Promise.resolve([
            { version_path: 'c', size: 37_900, modified_at: '2026-12-27T09:10:00' },
            { version_path: 'b', size: 37_700, modified_at: '2026-12-21T20:45:00' },
            { version_path: 'a', size: 34_800, modified_at: '2026-12-08T18:03:00' },
        ]),
    restore: (_folderId, version) =>
        version === 'a' ? Promise.reject(new Error('sample')) : Promise.resolve('Budget 2026 (restored).xlsx'),
};

function SampleFilePanel() {
    const [open, setOpen] = useState(false);
    const actions = {
        folderId: 1,
        href: () => '#',
        menu: (
            <DropdownMenuItem>
                <PencilIcon aria-hidden="true" />
                Rename
            </DropdownMenuItem>
        ),
        showVersions: true,
        versionsApi: sampleVersions,
        onPreview: () => {},
        onShare: () => {},
        onRestored: () => {},
        onClose: () => setOpen(false),
    };

    return (
        <div className="grid justify-items-start gap-4">
            <FilePanel file={sampleFile} {...actions} />
            <Button variant="outline" onClick={() => setOpen(true)}>
                Open it in a sheet
            </Button>
            <FileSheet file={open ? sampleFile : null} {...actions} />
        </div>
    );
}

function SampleSorting() {
    const [sorting, setSorting] = useState<Sorting>(sortingBy('updated'));

    const [view, setView] = useState<ViewMode>('list');

    return (
        <div className="grid gap-3">
            <div className="justify-self-end">
                <FolderMenu
                    view={view}
                    onViewChange={setView}
                    sorting={sorting}
                    onSortingChange={setSorting}
                    onSelect={() => {}}
                    onNewFolder={() => {}}
                    onShare={() => {}}
                    downloadHref="#"
                    edit={{ onRename: () => {}, onMove: () => {}, onTrash: () => {} }}
                >
                    <Button variant="outline" aria-label="More for Contracts">
                        <EllipsisIcon aria-hidden="true" />
                    </Button>
                </FolderMenu>
            </div>
            <Table>
                <TableHeader>
                    <TableRow>
                        <SortableHead column="name" sorting={sorting} onSortingChange={setSorting}>
                            Name
                        </SortableHead>
                        <SortableHead column="updated" sorting={sorting} onSortingChange={setSorting}>
                            Updated
                        </SortableHead>
                        <SortableHead column="size" sorting={sorting} onSortingChange={setSorting} data-numeric>
                            Size
                        </SortableHead>
                    </TableRow>
                </TableHeader>
            </Table>
        </div>
    );
}

export default function Show() {
    const scheme = new URLSearchParams(window.location.search).get('scheme');

    useEffect(() => {
        if (scheme) {
            document.documentElement.dataset.scheme = scheme;
        }
    }, [scheme]);

    return (
        <main className="mx-auto grid max-w-2xl gap-10 px-4 py-8 md:px-6">
            <div className="grid gap-2">
                <Wordmark />
                <h1>Design system</h1>
                <p className="text-muted-foreground">Every primitive and brand token, in both colour schemes.</p>
            </div>

            <Section title="Colour">
                <ul className="grid grid-cols-2 gap-3 sm:grid-cols-4">
                    {swatches.map(([name, className]) => (
                        <li key={name} className="grid gap-1.5 text-sm">
                            <span className={`h-11 rounded-md shadow-control ${className}`} />
                            {name}
                        </li>
                    ))}
                </ul>
                <p>
                    Body text, <span className="text-muted-foreground">muted text</span>,{' '}
                    <span className="font-semibold text-up-text">synced</span> and{' '}
                    <span className="font-semibold text-down-text">failed</span>.
                </p>
            </Section>

            <Section title="Status">
                <div className="flex flex-wrap gap-6">
                    <StatusDot state="synced" label="Synced · 2 min ago" />
                    <StatusDot state="offline" label="MacBook sleeping" />
                    <StatusDot state="error" label="Could not upload 1 file" />
                </div>
            </Section>

            <Section title="File icons">
                <div className="flex flex-wrap gap-3">
                    <EntryIcon name="Summer 2026" kind="dir" />
                    <EntryIcon name="Passport scan.pdf" kind="file" />
                    <EntryIcon name="Budget.xlsx" kind="file" />
                    <EntryIcon name="Beach.jpg" kind="file" />
                    <EntryIcon name="Birthday.mp4" kind="file" />
                    <EntryIcon name="Voice note.m4a" kind="file" />
                    <EntryIcon name="Old laptop.zip" kind="file" />
                    <EntryIcon name="Packing list.md" kind="file" />
                    <EntryIcon name="Speech.docx" kind="file" />
                    <EntryIcon name="Router settings.json" kind="file" />
                    <EntryIcon name="Passwords.kdbx" kind="file" />
                    <EntryIcon name="unknown" kind="file" />
                </div>
            </Section>

            <Section title="App icon">
                <AppTile className="size-21" />
            </Section>

            <Section title="Preview">
                <div className="grid gap-3 sm:grid-cols-2">
                    <div className="flex min-h-32 items-center justify-center rounded-lg bg-muted p-2">
                        <PreviewImage src="/favicon.svg" alt="A picture that can be shown" className="size-20" />
                    </div>
                    <div className="flex min-h-32 items-center justify-center rounded-lg bg-muted p-2">
                        <PreviewImage src="/design/missing-preview.jpg" alt="A picture that can't be shown" />
                    </div>
                    <div className="flex min-h-32 items-center justify-center rounded-lg bg-muted p-2">
                        <FilePreview kind="text" src={textExample} name="Packing list.md" />
                    </div>
                    <div className="flex min-h-32 items-center justify-center rounded-lg bg-muted p-2">
                        <FilePreview kind="audio" src={audioExample} name="Voice note.wav" />
                    </div>
                </div>
            </Section>

            <Section title="File panel">
                <SampleFilePanel />
            </Section>

            <Section title="Top of a page on a phone">
                <div className="max-w-sm">
                    <PhoneBarButtons back={{ href: '#', label: 'Folders' }}>
                        <Button variant="float" aria-label="More for Documents">
                            <EllipsisIcon aria-hidden="true" />
                        </Button>
                    </PhoneBarButtons>
                </div>
            </Section>

            <Section title="Search">
                <SearchField placeholder="Search" aria-label="Search Documents" className="max-w-sm" />
            </Section>

            <Section title="Menu">
                <RowMenu name="Passport scan.pdf">
                    <DropdownMenuItem>
                        <DownloadIcon aria-hidden="true" />
                        Download
                    </DropdownMenuItem>
                    <DropdownMenuItem>
                        <PencilIcon aria-hidden="true" />
                        Rename
                    </DropdownMenuItem>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem>
                        <Trash2Icon aria-hidden="true" />
                        Move to Trash
                    </DropdownMenuItem>
                </RowMenu>
            </Section>

            <Section title="Folder menu and sorting">
                <SampleSorting />
            </Section>

            <Section title="Buttons">
                <div className="flex flex-wrap items-center gap-3">
                    <Button>
                        <UploadIcon aria-hidden="true" />
                        Upload
                    </Button>
                    <UploadButton forceFolderChoice onPick={() => {}} />
                    <Button variant="outline">Connect a Mac</Button>
                    <Button variant="link">Restore</Button>
                    <Button disabled>Disabled</Button>
                    <Button variant="round" aria-label="New folder">
                        <PlusIcon aria-hidden="true" />
                    </Button>
                    <Segmented defaultValue="list" aria-label="View mode">
                        <SegmentedItem value="list">List</SegmentedItem>
                        <SegmentedItem value="grid">Grid</SegmentedItem>
                    </Segmented>
                </div>
            </Section>

            <Section title="Fields">
                <Field label="Folder name" description="Shown to everyone in your family.">
                    {(control) => <Input defaultValue="Summer 2026" {...control} />}
                </Field>
                <Field label="Password" description="At least 10 characters.">
                    {(control) => <PasswordInput autoComplete="new-password" {...control} />}
                </Field>
                <Field label="Access">
                    {(control) => (
                        <Select defaultValue="viewer" {...control}>
                            <option value="viewer">Viewer</option>
                            <option value="editor">Editor</option>
                        </Select>
                    )}
                </Field>
                <Field label="Pairing code" error="That code expired. Generate a new one on the server.">
                    {(control) => <Input defaultValue="482-910" className="font-mono" {...control} />}
                </Field>
            </Section>

            <Section title="Alerts">
                <Alert>
                    <p>3 files were updated on your Mac while you were away.</p>
                    <Button variant="link">View</Button>
                </Alert>
                <Alert variant="down">
                    <p>Could not reach your home server. Check your connection and try again.</p>
                    <Button variant="alert">Retry</Button>
                </Alert>
            </Section>

            <Section title="Upload queue">
                <UploadQueue
                    items={[
                        {
                            id: '1',
                            name: 'Summer video.mp4',
                            size: 120_000_000,
                            uploaded: 54_000_000,
                            status: 'uploading',
                        },
                        { id: '2', name: 'Passport scan.pdf', size: 1_800_000, uploaded: 1_800_000, status: 'done' },
                        {
                            id: '3',
                            name: 'Receipt.jpg',
                            size: 920_000,
                            uploaded: 200_000,
                            status: 'error',
                            error: 'Connection dropped. Tap retry to resume.',
                        },
                    ]}
                    onCancel={() => {}}
                    onRetry={() => {}}
                    onClearDone={() => {}}
                />
                <p className="text-sm text-muted-foreground">A folder of 400 files, three at a time:</p>
                <UploadQueue
                    items={sampleFolderUpload(0)}
                    onCancel={() => {}}
                    onRetry={() => {}}
                    onClearDone={() => {}}
                    onCancelAll={() => {}}
                    onRetryFailed={() => {}}
                    onDismissFailed={() => {}}
                />
                <p className="text-sm text-muted-foreground">The same folder with some files failed:</p>
                <UploadQueue
                    items={sampleFolderUpload(8)}
                    onCancel={() => {}}
                    onRetry={() => {}}
                    onClearDone={() => {}}
                    onCancelAll={() => {}}
                    onRetryFailed={() => {}}
                    onDismissFailed={() => {}}
                />
            </Section>

            <Section title="Files table">
                <Table>
                    <TableHeader>
                        <TableRow>
                            <TableHead>Name</TableHead>
                            <TableHead>Updated</TableHead>
                            <TableHead data-numeric>Size</TableHead>
                        </TableRow>
                    </TableHeader>
                    <TableBody>
                        <TableRow interactive>
                            <TableCell className="font-medium">
                                <span className="inline-flex items-center gap-3">
                                    <EntryIcon name="Summer 2026" kind="dir" />
                                    Summer 2026
                                </span>
                            </TableCell>
                            <TableCell className="text-sm text-muted-foreground">2 min ago</TableCell>
                            <TableCell data-numeric>412 MB</TableCell>
                        </TableRow>
                        <TableRow interactive data-selected>
                            <TableCell className="font-medium">
                                <span className="inline-flex items-center gap-3">
                                    <EntryIcon name="Passport scan.pdf" kind="file" />
                                    Passport scan.pdf
                                </span>
                            </TableCell>
                            <TableCell className="text-sm text-muted-foreground">Yesterday</TableCell>
                            <TableCell data-numeric>1.8 MB</TableCell>
                        </TableRow>
                    </TableBody>
                </Table>
            </Section>

            <Section title="Checkboxes">
                <div className="flex items-center gap-2">
                    <Checkbox aria-label="Not selected" />
                    <Checkbox aria-label="Selected" defaultChecked />
                    <Checkbox aria-label="Some selected" indeterminate />
                    <Checkbox aria-label="Unavailable" disabled />
                </div>
                <CheckboxField
                    label="Send messages"
                    description="When something needs attention, and when it clears."
                />
            </Section>

            <Section title="Selection bar">
                <p className="text-sm text-muted-foreground">Someone who can edit</p>
                <SelectionBar
                    count={3}
                    total={12}
                    onSelectAll={() => {}}
                    onDownload={() => {}}
                    onMove={() => {}}
                    onTrash={() => {}}
                    onDone={() => {}}
                    className="static mx-0 px-0 md:mx-0 md:px-0 lg:mx-0 lg:px-0"
                />
                <p className="text-sm text-muted-foreground">Someone who can only view</p>
                <SelectionBar
                    count={3}
                    total={12}
                    onSelectAll={() => {}}
                    onDownload={() => {}}
                    onDone={() => {}}
                    className="static mx-0 px-0 md:mx-0 md:px-0 lg:mx-0 lg:px-0"
                />
                <p className="text-sm text-muted-foreground">Just after Download</p>
                <SelectionBar
                    count={3}
                    total={3}
                    downloading
                    onSelectAll={() => {}}
                    onDownload={() => {}}
                    onMove={() => {}}
                    onTrash={() => {}}
                    onDone={() => {}}
                    className="static mx-0 px-0 md:mx-0 md:px-0 lg:mx-0 lg:px-0"
                />
                <p className="text-sm text-muted-foreground">Too many chosen</p>
                <SelectionBar
                    count={640}
                    total={640}
                    limitNote="Choose up to 500 at a time."
                    onSelectAll={() => {}}
                    onDownload={() => {}}
                    onMove={() => {}}
                    onTrash={() => {}}
                    onDone={() => {}}
                    className="static mx-0 px-0 md:mx-0 md:px-0 lg:mx-0 lg:px-0"
                />
            </Section>

            <Section title="Action result">
                <ActionResult
                    message="Moved 12 items to Trash."
                    failed={[]}
                    action={
                        <Button variant="link" asChild>
                            <a href="/trash">Open Trash</a>
                        </Button>
                    }
                    onDismiss={() => {}}
                />
                <ActionResult
                    message="Moved 10 of 12 items to Archive. 2 were not moved."
                    failed={[
                        {
                            path: 'IMG_2041.jpg',
                            name: 'IMG_2041.jpg',
                            reason: 'Something with that name is already there.',
                        },
                        { path: 'Trips', name: 'Trips', reason: "A folder can't be moved into itself." },
                    ]}
                    onDismiss={() => {}}
                />
                <ActionResult
                    message="Nothing was downloaded."
                    failed={[
                        {
                            path: 'Trips/IMG_2041.jpg',
                            name: 'IMG_2041.jpg',
                            reason: 'It is no longer here. It may have been moved or deleted already.',
                        },
                    ]}
                    onDismiss={() => {}}
                />
            </Section>

            <Section title="Page placeholder">
                <PagePlaceholder title="Shares" />
            </Section>

            <Section title="Empty list">
                <EmptyState icon={Trash2Icon} title="Trash is empty">
                    Anything you move to Trash shows up here.
                </EmptyState>
            </Section>

            <Section title="Folder picker">
                <SampleFolderPicker />
            </Section>

            <Section title="File over a list">
                <SampleFileDialog />
            </Section>

            <Section title="Breadcrumbs">
                <Breadcrumbs
                    items={[
                        { label: 'Folders', href: '/' },
                        { label: 'Family', href: '/' },
                    ]}
                />
            </Section>

            <Section title="Something to copy">
                <CopyableCode code="https://files.example.com/auth/oidc/callback" name="the callback address" />
            </Section>

            <Section title="Link shown once">
                <OneTimeLink title="Reset link for Alex" href="/reset/example-token-shown-once">
                    Shown once. Using it signs them out on every other device.
                </OneTimeLink>
            </Section>

            <Section title="Admin header">
                <AdminHeader active="people" action={<Button>Invite</Button>} />
            </Section>

            <Section title="Settings section">
                <div>
                    <SettingsSection title="Single sign-on" state="Pocket ID">
                        <p className="text-sm text-muted-foreground">The fields for this topic.</p>
                    </SettingsSection>
                    <SettingsSection title="Messages" state="ntfy.example.com" defaultOpen>
                        <p className="text-sm text-muted-foreground">Open, with its content below.</p>
                    </SettingsSection>
                </div>
            </Section>

            <Section title="Server status">
                <AllWell checked="Checked 27 Dec, 09:12">Everything is working.</AllWell>
                <ProblemList
                    problems={[
                        {
                            title: 'Disk space is low',
                            detail: 'Less than 20 GB free. Uploads stop when the disk is full.',
                            since: 'Since 27 Dec, 09:12',
                        },
                        { title: "1 folder can't sync", detail: 'It usually clears by itself.' },
                    ]}
                />
                <UpdateNotice
                    version="0.3.8"
                    update={{
                        state: 'available',
                        latest: '0.3.9',
                        url: 'https://github.com/erca-labs/skrin/releases',
                        checked_at: '2026-12-27T09:12:00',
                    }}
                />
                <StatusGroup title="Storage">
                    <DiskRow label="Files" free={644 * 2 ** 30} total={1.8 * 2 ** 40} />
                    <DiskRow label="Database" free={9 * 2 ** 30} total={455 * 2 ** 30} low />
                </StatusGroup>
                <StatusGroup title="Status">
                    <StatusRow label="Sync" detail={<span>Every folder can sync</span>}>
                        <StatusDot state="synced" label="Running" />
                    </StatusRow>
                    <VersionRow
                        version="0.3.9"
                        update={{ state: 'current', latest: '', url: '', checked_at: '2026-12-27T09:12:00' }}
                    />
                </StatusGroup>
                <StatusGroup title="Devices">
                    <StatusRow
                        label="Alex's MacBook"
                        icon={<DeviceIcon />}
                        detail={
                            <>
                                <span>Alex</span>
                                <span>Seen 3 Dec</span>
                            </>
                        }
                    >
                        <StatusDot state="offline" label="Not connected" />
                    </StatusRow>
                </StatusGroup>
            </Section>

            <Section title="Row label">
                <RowLabel
                    icon={<EntryIcon name="Budget 2026.xlsx" kind="file" />}
                    name="Budget 2026.xlsx"
                    tag={<span className="shrink-0 text-sm font-normal text-muted-foreground">New</span>}
                >
                    <span>27 Dec, 09:10</span>
                    <span>Documents</span>
                </RowLabel>
                <RowLabel icon={<DeviceIcon on />} name="MacBook Air">
                    <span>Connected</span>
                </RowLabel>
                <RowLabel icon={<DeviceIcon />} name="Office Mac mini">
                    <span>Sleeping</span>
                </RowLabel>
                <RowLabel icon={<DeviceIcon kind="phone" on />} name="Safari on iPhone">
                    <span>Active now</span>
                </RowLabel>
                <RowLabel icon={<DeviceIcon kind="phone" />} name="Safari on iPhone">
                    <span>Active 3 hours ago</span>
                </RowLabel>
            </Section>

            <Section title="Restore">
                <div className="justify-self-start">
                    <RestoreActions name="Old drafts" onRestore={() => {}} onDelete={() => {}} />
                </div>
            </Section>

            <Section title="Sessions">
                <SessionList sessions={sampleSessions} onSignOut={() => undefined} />
            </Section>

            <Section title="Live updates">
                <div className="grid max-w-80 gap-2">
                    <RealtimeToastCard message="Removed notes.pdf" onDismiss={() => undefined} />
                    <RealtimeToastCard message="3 files changed in Photos" onDismiss={() => undefined} />
                </div>
            </Section>

            <Section title="Dialog">
                <Dialog>
                    <DialogTrigger asChild>
                        <Button variant="outline" className="justify-self-start">
                            Create share link
                        </Button>
                    </DialogTrigger>
                    <DialogContent>
                        <DialogTitle>Share Summer 2026</DialogTitle>
                        <DialogDescription>Anyone with this link can view files until it expires.</DialogDescription>
                        <DialogFooter>
                            <DialogClose asChild>
                                <Button variant="outline">Cancel</Button>
                            </DialogClose>
                            <DialogClose asChild>
                                <Button>Create link</Button>
                            </DialogClose>
                        </DialogFooter>
                    </DialogContent>
                </Dialog>
            </Section>
        </main>
    );
}
