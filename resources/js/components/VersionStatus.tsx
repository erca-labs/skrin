import { StatusGroup, StatusRow } from '@/components/StatusRows';
import { Button } from '@/components/ui/button';
import { formatDateTime } from '@/lib/format';

export interface UpdateStatus {
    state: 'available' | 'current' | 'unknown' | 'off' | 'unreleased';
    /** The newer release, and where to read about it. */
    latest: string;
    url: string;
    checked_at: string | null;
}

function updateLabel({ state, latest, checked_at }: UpdateStatus) {
    switch (state) {
        case 'available':
            return <span className="font-medium">{latest} is available</span>;
        case 'current':
            return 'Up to date';
        case 'off':
            return <span className="text-muted-foreground">Checks are turned off</span>;
        default:
            return (
                <span className="text-muted-foreground">
                    {checked_at ? "Couldn't check lately" : 'Not checked yet'}
                </span>
            );
    }
}

/** Which version the server runs, and whether there is a newer one. */
export function VersionStatus({ version, update }: { version: string; update: UpdateStatus }) {
    return (
        <StatusGroup title="Skrin">
            <StatusRow label="Version">{version}</StatusRow>
            {update.state !== 'unreleased' && (
                <StatusRow
                    label="Updates"
                    detail={
                        update.checked_at ? (
                            <>
                                {update.state === 'available' && (
                                    // Easier to hit with a finger than its one line of text.
                                    <Button
                                        asChild
                                        variant="link"
                                        className="relative h-auto min-h-0 p-0 text-code after:absolute after:-inset-3 md:text-sm md:after:hidden"
                                    >
                                        <a href={update.url} target="_blank" rel="noreferrer">
                                            See what's new
                                        </a>
                                    </Button>
                                )}
                                <span>Checked {formatDateTime(update.checked_at)}</span>
                            </>
                        ) : undefined
                    }
                >
                    {updateLabel(update)}
                </StatusRow>
            )}
        </StatusGroup>
    );
}
