import { Form } from '@inertiajs/react';
import { KeyRoundIcon } from 'lucide-react';
import type { ReactNode } from 'react';

import { PasswordInput } from '@/components/PasswordInput';
import { Alert } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { PlainLayout } from '@/layouts/PlainLayout';

interface Props {
    minPassword: number;
    oidc?: { name: string } | null;
    authError?: string;
}

export default function Setup({ minPassword, oidc = null, authError }: Props) {
    return (
        <>
            <div className="grid gap-1">
                <h1>Set up Skrin</h1>
                <p className="text-sm text-muted-foreground">
                    Create your account first. You can invite the rest of the family afterwards.
                </p>
            </div>

            {authError && (
                <Alert variant="down" role="alert">
                    <p className="text-sm">{authError}</p>
                </Alert>
            )}

            {oidc && (
                <div className="grid gap-3">
                    <Button asChild>
                        <a href="/auth/oidc/redirect">
                            <KeyRoundIcon aria-hidden="true" />
                            Continue with {oidc.name}
                        </a>
                    </Button>
                    <div className="flex items-center gap-3 text-sm text-muted-foreground">
                        <span className="h-px flex-1 bg-border" aria-hidden="true" />
                        <span>or</span>
                        <span className="h-px flex-1 bg-border" aria-hidden="true" />
                    </div>
                </div>
            )}

            <Form action="/setup" method="post" disableWhileProcessing className="grid gap-4">
                {({ errors, processing }) => (
                    <>
                        <Field label="Your name" error={errors.name}>
                            {(control) => <Input name="name" autoComplete="name" required {...control} />}
                        </Field>
                        <Field label="Email" error={errors.email}>
                            {(control) => (
                                <Input name="email" type="email" autoComplete="email" required {...control} />
                            )}
                        </Field>
                        <Field
                            label="Password"
                            description={`At least ${minPassword} characters.`}
                            error={errors.password}
                        >
                            {(control) => (
                                <PasswordInput name="password" autoComplete="new-password" required {...control} />
                            )}
                        </Field>
                        <Button
                            type="submit"
                            variant={oidc ? 'outline' : 'default'}
                            disabled={processing}
                            className="mt-2"
                        >
                            Create account
                        </Button>
                    </>
                )}
            </Form>
        </>
    );
}

Setup.layout = (page: ReactNode) => <PlainLayout>{page}</PlainLayout>;
