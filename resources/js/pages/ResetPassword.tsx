import { Form, Link } from '@inertiajs/react';
import type { ReactNode } from 'react';

import { PasswordInput } from '@/components/PasswordInput';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { PlainLayout } from '@/layouts/PlainLayout';

type Props =
    | { valid: true; token: string; name: string; email: string; minPassword: number }
    | { valid: false; token?: never; name?: never; email?: never; minPassword?: never };

export default function ResetPassword(props: Props) {
    if (!props.valid) {
        return (
            <>
                <div className="grid gap-1">
                    <h1>This reset link no longer works</h1>
                    <p className="text-sm text-muted-foreground">
                        It has expired, was already used, or was replaced by a newer link. Ask the server owner for a
                        new one.
                    </p>
                </div>
                <Button variant="outline" asChild>
                    <Link href="/login">Go to sign in</Link>
                </Button>
            </>
        );
    }

    const { token, name, email, minPassword } = props;

    return (
        <>
            <div className="grid gap-1">
                <h1>Choose a new password</h1>
                <p className="text-sm text-muted-foreground">
                    For {name}, <span className="font-semibold text-foreground">{email}</span>. This link works once.
                    Setting a password signs you out on every other device.
                </p>
            </div>

            <Form action={`/reset/${token}`} method="post" disableWhileProcessing className="grid gap-4">
                {({ errors, processing }) => (
                    <>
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
                                    {...control}
                                />
                            )}
                        </Field>
                        <Button type="submit" disabled={processing} className="mt-2">
                            {processing ? 'Saving…' : 'Set password and sign in'}
                        </Button>
                    </>
                )}
            </Form>
        </>
    );
}

ResetPassword.layout = (page: ReactNode) => <PlainLayout>{page}</PlainLayout>;
