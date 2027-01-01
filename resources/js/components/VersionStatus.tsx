import { AppTile } from '@/components/AppTile';
import { Button } from '@/components/ui/button';
import { formatDateTime } from '@/lib/format';

export interface UpdateStatus {
    state: 'available' | 'current' | 'unknown' | 'off' | 'unreleased';
    /** The newer release, and where to read about it. */
    latest: string;
    url: string;
    checked_at: string | null;
}

/** Says that there is a newer version. Takes no space otherwise. */
export function UpdateNotice({ version, update }: { version: string; update: UpdateStatus }) {
    if (update.state !== 'available') {
        return null;
    }

    return (
        <section aria-labelledby="update-title" className="mb-3 flex items-center gap-3.5">
            <AppTile className="size-12" />
            <div className="min-w-0 flex-1">
                <h2 id="update-title">Skrin {update.latest} is available</h2>
                <p className="text-sm text-muted-foreground">This server runs {version}</p>
            </div>
            <Button asChild variant="outline">
                <a href={update.url} target="_blank" rel="noreferrer">
                    What's new
                </a>
            </Button>
        </section>
    );
}

function updateLine({ state, checked_at }: UpdateStatus) {
    switch (state) {
        case 'current':
            return 'Up to date';
        case 'off':
            return 'Update checks are off';
        case 'unknown':
            return checked_at
                ? `Last checked for updates ${formatDateTime(checked_at)}`
                : "Hasn't checked for updates yet";
        default:
            return undefined;
    }
}

/** Which version is running, in one quiet line at the end of the page. */
export function VersionLine({ version, update }: { version: string; update: UpdateStatus }) {
    const line = updateLine(update);

    return (
        <p className="flex flex-wrap gap-x-3.5 text-sm text-muted-foreground">
            <span>Version {version}</span>
            {line && <span>{line}</span>}
        </p>
    );
}
