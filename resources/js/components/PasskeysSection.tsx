import { router } from '@inertiajs/react';
import { PasskeyError, Passkeys, ServerError, UserCancelledError } from '@laravel/passkeys';
import { FingerprintIcon } from 'lucide-react';
import { type FormEvent, useState } from 'react';

import { PasswordInput } from '@/components/PasswordInput';
import { RowLabel } from '@/components/RowLabel';
import { SettingsSection } from '@/components/SettingsSection';
import { Alert } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { csrfToken } from '@/lib/csrf';
import { formatDate } from '@/lib/format';

export interface PasskeyItem {
    id: number;
    name: string;
    authenticator: string | null;
    last_used_at: string | null;
    created_at: string;
}

const confirmRoutes = { options: '/passkeys/confirm/options', submit: '/passkeys/confirm' };

/** The passkeys someone signs in with, and adding or removing one. */
export function PasskeysSection({
    passkeys: items,
    hasPassword,
    confirmed,
}: {
    passkeys: PasskeyItem[];
    hasPassword: boolean;
    /** Whether the user confirmed who they are in the last few minutes. */
    confirmed: boolean;
}) {
    const supported = typeof window !== 'undefined' && Passkeys.isSupported();

    const [name, setName] = useState('');
    const [password, setPassword] = useState('');
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const [passwordError, setPasswordError] = useState<string | null>(null);
    const [needsConfirmation, setNeedsConfirmation] = useState(false);

    async function run(action: () => Promise<void>) {
        setBusy(true);
        setError(null);
        try {
            await action();
            router.reload({ only: ['passkeys', 'confirmed'] });
        } catch (caught) {
            if (caught instanceof ServerError && caught.status === 423) {
                setNeedsConfirmation(true);
                if (!hasPassword) {
                    // The page asks for it at the top once it knows.
                    router.reload({ only: ['confirmed'] });
                }
            } else if (!(caught instanceof UserCancelledError)) {
                setError(
                    caught instanceof PasskeyError ? caught.message : 'Your passkeys were not changed. Try again.',
                );
            }
        } finally {
            setBusy(false);
        }
    }

    function add(event: FormEvent) {
        event.preventDefault();
        void run(async () => {
            await Passkeys.register({ name: name.trim() || 'Passkey' });
            setName('');
        });
    }

    const remove = (item: PasskeyItem) =>
        run(async () => {
            const response = await fetch(`/user/passkeys/${item.id}`, {
                method: 'DELETE',
                headers: {
                    Accept: 'application/json',
                    'X-CSRF-TOKEN': csrfToken(),
                },
            });
            if (!response.ok) {
                throw new ServerError('Could not delete the passkey.', response.status);
            }
        });

    const confirmWithPasskey = () =>
        run(async () => {
            await Passkeys.verify({ routes: confirmRoutes });
            setNeedsConfirmation(false);
            setPasswordError(null);
        });

    async function confirmWithPassword(event: FormEvent) {
        event.preventDefault();
        setBusy(true);
        setPasswordError(null);
        setError(null);
        try {
            const response = await fetch('/user/confirm-password', {
                method: 'POST',
                headers: {
                    Accept: 'application/json',
                    'Content-Type': 'application/json',
                    'X-CSRF-TOKEN': csrfToken(),
                },
                body: JSON.stringify({ password }),
            });
            if (!response.ok) {
                const payload = (await response.json().catch(() => null)) as {
                    errors?: { password?: string[] };
                    message?: string;
                } | null;
                setPasswordError(payload?.errors?.password?.[0] ?? payload?.message ?? 'Could not confirm password.');
                return;
            }
            setPassword('');
            setNeedsConfirmation(false);
        } finally {
            setBusy(false);
        }
    }

    return (
        <SettingsSection
            title="Passkeys"
            state={items.length === 0 ? 'None' : items.length === 1 ? '1 passkey' : `${items.length} passkeys`}
        >
            <p className="text-sm text-muted-foreground">
                {hasPassword
                    ? 'Sign in with Touch ID, Face ID, or your device PIN. Your password keeps working as a fallback.'
                    : 'Sign in with Touch ID, Face ID, or your device PIN.'}
            </p>

            {!supported && (
                <Alert>
                    <p className="text-sm text-muted-foreground">This browser does not support passkeys.</p>
                </Alert>
            )}

            {error && (
                <Alert variant="down" role="alert">
                    <p className="text-sm">{error}</p>
                </Alert>
            )}

            {needsConfirmation && !hasPassword && !confirmed && (
                <Alert role="alert">
                    <p className="text-sm">Confirm it is you at the top of this page, then try again.</p>
                </Alert>
            )}

            {needsConfirmation && hasPassword && (
                <section className="grid gap-4">
                    <div className="grid gap-1">
                        <h3 className="text-sm font-semibold">Confirm it is you</h3>
                        <p className="text-sm text-muted-foreground">
                            Confirm your identity before adding or removing passkeys.
                        </p>
                    </div>
                    {items.length > 0 && supported && (
                        <div>
                            <Button type="button" onClick={() => void confirmWithPasskey()} disabled={busy}>
                                <FingerprintIcon aria-hidden="true" />
                                Confirm with a passkey
                            </Button>
                        </div>
                    )}
                    <form
                        onSubmit={(event) => void confirmWithPassword(event)}
                        className="flex flex-col gap-3 sm:flex-row sm:items-start"
                    >
                        <div className="flex-1">
                            <Field label="Current password" error={passwordError ?? undefined}>
                                {(control) => (
                                    <PasswordInput
                                        name="password"
                                        autoComplete="current-password"
                                        value={password}
                                        onChange={(event) => setPassword(event.target.value)}
                                        required
                                        {...control}
                                    />
                                )}
                            </Field>
                        </div>
                        <Button type="submit" variant="outline" disabled={busy} className="self-start sm:mt-6.5">
                            Confirm password
                        </Button>
                    </form>
                </section>
            )}

            {items.length > 0 && (
                <ul className="grid">
                    {items.map((item) => (
                        <li
                            key={item.id}
                            className="flex min-h-14 items-center justify-between gap-3 py-2 max-md:border-b max-md:border-border max-md:last:border-b-0 md:min-h-13 md:py-1"
                        >
                            <RowLabel name={item.name}>
                                <span>
                                    {item.last_used_at ? `Last used ${formatDate(item.last_used_at)}` : 'Never used'}
                                </span>
                                <span>
                                    Added {formatDate(item.created_at)}
                                    {item.authenticator && ` with ${item.authenticator}`}
                                </span>
                            </RowLabel>
                            <Button
                                type="button"
                                variant="link"
                                className="shrink-0"
                                aria-label={`Remove ${item.name}`}
                                disabled={busy}
                                onClick={() => void remove(item)}
                            >
                                Remove
                            </Button>
                        </li>
                    ))}
                </ul>
            )}

            <form onSubmit={add} className="flex flex-col gap-3 sm:flex-row sm:items-start">
                <div className="flex-1">
                    <Field label="Name for a new passkey">
                        {(control) => (
                            <Input
                                name="name"
                                placeholder="MacBook Air"
                                autoComplete="off"
                                value={name}
                                onChange={(event) => setName(event.target.value)}
                                required
                                maxLength={255}
                                {...control}
                            />
                        )}
                    </Field>
                </div>
                <Button type="submit" variant="outline" disabled={busy || !supported} className="self-start sm:mt-6.5">
                    <FingerprintIcon aria-hidden="true" />
                    Add passkey
                </Button>
            </form>
        </SettingsSection>
    );
}
