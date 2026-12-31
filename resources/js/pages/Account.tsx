import { Form, router } from '@inertiajs/react';
import { PasskeyError, Passkeys, UserCancelledError } from '@laravel/passkeys';
import { FingerprintIcon, KeyRoundIcon } from 'lucide-react';
import { useState } from 'react';

import { type PasskeyItem, PasskeysSection } from '@/components/PasskeysSection';
import { PasswordInput } from '@/components/PasswordInput';
import { SessionList, type SignedInSession } from '@/components/SessionList';
import { SettingsSection } from '@/components/SettingsSection';
import { Alert } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { appLayout } from '@/layouts/AppLayout';

interface Props {
    user: { name: string; role: string };
    email: string;
    hasPassword: boolean;
    passkeys: PasskeyItem[];
    /** Whether the user confirmed who they are in the last few minutes. */
    confirmed: boolean;
    oidc?: { name: string } | null;
    minPassword: number;
    sessions: SignedInSession[];
    notice?: string;
}

const confirmRoutes = { options: '/passkeys/confirm/options', submit: '/passkeys/confirm' };

export default function Account({
    user,
    email,
    hasPassword,
    passkeys,
    confirmed,
    oidc = null,
    minPassword,
    sessions,
    notice,
}: Props) {
    const [busy, setBusy] = useState(false);
    const [confirmError, setConfirmError] = useState<string | null>(null);
    const passkeysSupported = typeof window !== 'undefined' && Passkeys.isSupported();
    const locked = !hasPassword && !confirmed;
    const others = sessions.filter((session) => !session.current);

    async function confirmWithPasskey() {
        setBusy(true);
        setConfirmError(null);
        try {
            await Passkeys.verify({ routes: confirmRoutes });
            router.reload();
        } catch (caught) {
            if (!(caught instanceof UserCancelledError)) {
                setConfirmError(
                    caught instanceof PasskeyError ? caught.message : 'Could not confirm with a passkey. Try again.',
                );
            }
        } finally {
            setBusy(false);
        }
    }

    function signOut(session: SignedInSession) {
        router.delete(`/account/sessions/${session.id}`, {
            preserveScroll: true,
            onStart: () => setBusy(true),
            onFinish: () => setBusy(false),
        });
    }

    function signOutOthers() {
        router.delete('/account/sessions', {
            preserveScroll: true,
            onStart: () => setBusy(true),
            onFinish: () => setBusy(false),
        });
    }

    return (
        <>
            <h1>Account</h1>

            {notice && (
                <Alert role="status">
                    <p className="text-sm">{notice}</p>
                </Alert>
            )}

            {locked && (
                <section className="grid max-w-2xl gap-4">
                    <div className="grid gap-1">
                        <h2>Confirm it is you</h2>
                        <p className="text-sm text-muted-foreground">
                            Your account has no password. Confirm who you are before you change your email or set a
                            password.
                        </p>
                    </div>
                    {confirmError && (
                        <Alert variant="down" role="alert">
                            <p className="text-sm">{confirmError}</p>
                        </Alert>
                    )}
                    <div className="flex flex-wrap gap-2">
                        {passkeys.length > 0 && passkeysSupported && (
                            <Button variant="outline" disabled={busy} onClick={() => void confirmWithPasskey()}>
                                <FingerprintIcon aria-hidden="true" />
                                Confirm with a passkey
                            </Button>
                        )}
                        {oidc && (
                            <Button variant="outline" asChild>
                                <a href="/account/confirm/oidc">
                                    <KeyRoundIcon aria-hidden="true" />
                                    Confirm with {oidc.name}
                                </a>
                            </Button>
                        )}
                    </div>
                    {!(passkeys.length > 0 && passkeysSupported) && !oidc && (
                        <p className="text-sm text-muted-foreground">
                            Add a passkey on this device first, or ask the server owner for a reset link.
                        </p>
                    )}
                </section>
            )}

            <section className="grid">
                <h2 className="sr-only">How you sign in</h2>
                <SettingsSection title="Email" state={email}>
                    <Form
                        key={email}
                        action="/account/email"
                        method="put"
                        options={{ preserveScroll: true }}
                        resetOnSuccess={['current_password']}
                        className="grid gap-4"
                    >
                        {({ errors, processing }) => (
                            <>
                                <Field label="Email" error={errors.email}>
                                    {(control) => (
                                        <Input
                                            name="email"
                                            type="email"
                                            autoComplete="email"
                                            defaultValue={email}
                                            required
                                            disabled={locked}
                                            {...control}
                                        />
                                    )}
                                </Field>
                                {hasPassword && (
                                    <Field label="Current password" error={errors.current_password}>
                                        {(control) => (
                                            <PasswordInput
                                                name="current_password"
                                                autoComplete="current-password"
                                                required
                                                {...control}
                                            />
                                        )}
                                    </Field>
                                )}
                                {errors.confirm && (
                                    <p className="text-sm font-semibold text-down-text">{errors.confirm}</p>
                                )}
                                <div>
                                    <Button type="submit" disabled={processing || locked}>
                                        {processing ? 'Saving…' : 'Save email'}
                                    </Button>
                                </div>
                            </>
                        )}
                    </Form>
                </SettingsSection>

                <SettingsSection title="Password" state={hasPassword ? undefined : 'Not set'}>
                    <p className="text-sm text-muted-foreground">
                        {hasPassword
                            ? 'Changing your password signs you out on every other device.'
                            : 'A password lets you sign in when your passkey or single sign-on is not at hand. Setting one signs you out on every other device.'}
                    </p>
                    <Form
                        action="/account/password"
                        method="put"
                        options={{ preserveScroll: true }}
                        resetOnSuccess
                        className="grid gap-4"
                    >
                        {({ errors, processing }) => (
                            <>
                                {hasPassword && (
                                    <Field label="Current password" error={errors.current_password}>
                                        {(control) => (
                                            <PasswordInput
                                                name="current_password"
                                                autoComplete="current-password"
                                                required
                                                {...control}
                                            />
                                        )}
                                    </Field>
                                )}
                                <Field
                                    label="New password"
                                    description={`At least ${minPassword} characters.`}
                                    error={errors.password}
                                >
                                    {(control) => (
                                        <PasswordInput
                                            name="password"
                                            autoComplete="new-password"
                                            required
                                            minLength={minPassword}
                                            disabled={locked}
                                            {...control}
                                        />
                                    )}
                                </Field>
                                {errors.confirm && (
                                    <p className="text-sm font-semibold text-down-text">{errors.confirm}</p>
                                )}
                                <div>
                                    <Button type="submit" disabled={processing || locked}>
                                        {processing ? 'Saving…' : hasPassword ? 'Change password' : 'Set password'}
                                    </Button>
                                </div>
                            </>
                        )}
                    </Form>
                    {user.role === 'owner' && (
                        <p className="text-sm text-muted-foreground">
                            If you&apos;re ever locked out, run{' '}
                            <code className="text-code whitespace-nowrap">./app owner:reset</code> where Skrin runs for
                            a link that works for an hour.
                        </p>
                    )}
                </SettingsSection>

                <PasskeysSection passkeys={passkeys} hasPassword={hasPassword} confirmed={confirmed} />
            </section>

            <section className="mt-3 grid gap-3">
                <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2">
                    <div className="grid gap-0.5">
                        <h2>Where you are signed in</h2>
                        <p className="text-sm text-muted-foreground">
                            Sign out of a browser you no longer use. Paired Macs are under Devices.
                        </p>
                    </div>
                    {others.length > 0 && (
                        <Button variant="outline" disabled={busy} onClick={signOutOthers}>
                            Sign out everywhere else
                        </Button>
                    )}
                </div>
                <SessionList sessions={sessions} busy={busy} onSignOut={signOut} />
            </section>
        </>
    );
}

Account.layout = appLayout('account');
