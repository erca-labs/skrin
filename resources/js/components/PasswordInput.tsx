import { EyeIcon, EyeOffIcon } from 'lucide-react';
import { type ComponentProps, useState } from 'react';

import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { cn } from '@/lib/utils';

type Props = Omit<ComponentProps<typeof Input>, 'type' | 'autoComplete'> & {
    autoComplete: 'current-password' | 'new-password';
};

/** Toggle visibility so nobody has to retype a new password twice. */
export function PasswordInput({ className, ...props }: Props) {
    const [shown, setShown] = useState(false);
    const label = shown ? 'Hide password' : 'Show password';

    return (
        <div className="relative">
            <Input
                {...props}
                type={shown ? 'text' : 'password'}
                spellCheck={false}
                autoCapitalize="none"
                className={cn('pr-(--control-height)', className)}
            />
            <Button
                variant="icon"
                aria-pressed={shown}
                aria-label={label}
                title={label}
                className="absolute inset-y-0 right-0 text-muted-foreground hover:text-foreground"
                onClick={() => setShown(!shown)}
            >
                {shown ? <EyeOffIcon aria-hidden="true" /> : <EyeIcon aria-hidden="true" />}
            </Button>
        </div>
    );
}
