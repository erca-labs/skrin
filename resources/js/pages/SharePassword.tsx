import { Form } from '@inertiajs/react';
import type { ReactNode } from 'react';

import { PasswordInput } from '@/components/PasswordInput';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { PlainLayout } from '@/layouts/PlainLayout';

interface Props {
    slug: string;
    name: string;
    mode: 'view' | 'drop';
}

export default function SharePassword({ slug, name, mode }: Props) {
    return (
        <>
            <div className="grid gap-1">
                <h1 className="wrap-anywhere">{name}</h1>
                <p className="text-sm text-muted-foreground">
                    {mode === 'drop' ? 'Enter the password to send files here.' : 'Enter the password to open this.'}
                </p>
            </div>
            <Form action={`/s/${slug}/unlock`} method="post" disableWhileProcessing className="grid gap-4">
                {({ errors, processing }) => (
                    <>
                        <Field label="Password" error={errors.password}>
                            {(control) => (
                                <PasswordInput name="password" autoComplete="current-password" required {...control} />
                            )}
                        </Field>
                        <Button type="submit" disabled={processing}>
                            Unlock
                        </Button>
                    </>
                )}
            </Form>
        </>
    );
}

SharePassword.layout = (page: ReactNode) => <PlainLayout>{page}</PlainLayout>;
