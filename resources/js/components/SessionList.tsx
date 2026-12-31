import { DeviceIcon } from '@/components/DeviceIcon';
import { RowLabel } from '@/components/RowLabel';
import { Button } from '@/components/ui/button';
import { formatLastActive } from '@/lib/format';

export interface SignedInSession {
    id: string;
    device: string;
    ip_address: string;
    last_active: string;
    current: boolean;
}

interface Props {
    sessions: SignedInSession[];
    busy?: boolean;
    onSignOut: (session: SignedInSession) => void;
}

const phones = /iPhone|iPad|Android/;

/** Where someone is signed in, with this device first and a way to sign out of the others. */
export function SessionList({ sessions, busy = false, onSignOut }: Props) {
    return (
        <ul className="grid">
            {sessions.map((session) => {
                return (
                    <li
                        key={session.id}
                        className="relative flex min-h-16 items-center justify-between gap-3 py-2 max-md:not-last:after:absolute max-md:not-last:after:right-0 max-md:not-last:after:bottom-0 max-md:not-last:after:left-12 max-md:not-last:after:h-px max-md:not-last:after:bg-border md:min-h-13 md:py-1"
                    >
                        <RowLabel
                            icon={
                                <DeviceIcon
                                    kind={phones.test(session.device) ? 'phone' : 'laptop'}
                                    on={session.current}
                                />
                            }
                            name={session.device}
                            tag={
                                session.current && (
                                    <span className="shrink-0 text-sm font-normal text-muted-foreground">
                                        This device
                                    </span>
                                )
                            }
                        >
                            <span>{session.current ? 'Active now' : formatLastActive(session.last_active)}</span>
                            {session.ip_address && <span>{session.ip_address}</span>}
                        </RowLabel>
                        {!session.current && (
                            <Button
                                variant="link"
                                className="shrink-0"
                                disabled={busy}
                                aria-label={`Sign out of ${session.device}`}
                                onClick={() => onSignOut(session)}
                            >
                                Sign out
                            </Button>
                        )}
                    </li>
                );
            })}
        </ul>
    );
}
