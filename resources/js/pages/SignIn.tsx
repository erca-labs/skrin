import { Form } from '@inertiajs/react';
import { PasskeyError, Passkeys, UserCancelledError } from '@laravel/passkeys';
import { FingerprintIcon, KeyRoundIcon } from 'lucide-react';
import { type ReactNode, useState } from 'react';

import { PasswordInput } from '@/components/PasswordInput';
import { Alert } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { PlainLayout } from '@/layouts/PlainLayout';

interface OIDCProps {
    name: string;
    allowSignup?: boolean;
}

interface Props {
    oidc?: OIDCProps | null;
    authError?: string;
}

export default function SignIn({ oidc = null, authError }: Props) {
    const [passkeyError, setPasskeyError] = useState<string | null>(null);
    const [verifying, setVerifying] = useState(false);

    const supported = typeof window !== 'undefined' && Passkeys.isSupported();
    const hasQuickAction = Boolean(oidc) || supported;

    async function signInWithPasskey() {
        setVerifying(true);
        setPasskeyError(null);
        try {
            const { redirect } = await Passkeys.verify({ remember: true });
            window.location.href = redirect ?? '/';
        } catch (caught) {
            if (!(caught instanceof UserCancelledError)) {
                setPasskeyError(
                    caught instanceof PasskeyError
                        ? caught.message
                        : 'Your passkey did not sign you in. Try again or use your password below.',
                );
            }
            setVerifying(false);
        }
    }

    return (
        <>
            <div className="grid gap-1">
                <h1>Sign in to Skrin</h1>
                {oidc?.allowSignup && (
                    <p className="text-sm text-muted-foreground">
                        New here? Continue with {oidc.name} to create an account.
                    </p>
                )}
            </div>

            {authError && (
                <Alert variant="down" role="alert">
                    <p className="text-sm">{authError}</p>
                </Alert>
            )}

            {hasQuickAction && (
                <div className="grid gap-3">
                    {oidc && (
                        <Button asChild>
                            <a href="/auth/oidc/redirect">
                                <KeyRoundIcon aria-hidden="true" />
                                Continue with {oidc.name}
                            </a>
                        </Button>
                    )}
                    {supported && (
                        <Button
                            type="button"
                            variant={oidc ? 'outline' : 'default'}
                            onClick={() => void signInWithPasskey()}
                            disabled={verifying}
                        >
                            <FingerprintIcon aria-hidden="true" />
                            Sign in with passkey
                        </Button>
                    )}
                    {passkeyError && (
                        <Alert variant="down" role="alert">
                            <p className="text-sm">{passkeyError}</p>
                        </Alert>
                    )}
                    <div className="flex items-center gap-3 text-sm text-muted-foreground">
                        <span className="h-px flex-1 bg-border" aria-hidden="true" />
                        <span>or</span>
                        <span className="h-px flex-1 bg-border" aria-hidden="true" />
                    </div>
                </div>
            )}

            <Form action="/login" method="post" disableWhileProcessing className="grid gap-4">
                {({ errors, processing }) => (
                    <>
                        <Field label="Email" error={errors.email}>
                            {(control) => (
                                <Input name="email" type="email" autoComplete="email" required {...control} />
                            )}
                        </Field>
                        <Field label="Password" error={errors.password}>
                            {(control) => (
                                <PasswordInput name="password" autoComplete="current-password" required {...control} />
                            )}
                        </Field>
                        <Button
                            type="submit"
                            variant={hasQuickAction ? 'outline' : 'default'}
                            disabled={processing}
                            className="mt-2"
                        >
                            Sign in
                        </Button>
                    </>
                )}
            </Form>
        </>
    );
}

SignIn.layout = (page: ReactNode) => <PlainLayout>{page}</PlainLayout>;
