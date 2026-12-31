import { CircleAlertIcon } from 'lucide-react';
import { type ReactNode, useId } from 'react';

import { Label } from '@/components/ui/label';

interface ControlProps {
    id: string;
    'aria-describedby': string | undefined;
    'aria-invalid': true | undefined;
}

interface Props {
    label: string;
    description?: ReactNode;
    error?: string;
    children: (control: ControlProps) => ReactNode;
}

/** What's wrong with a field, or with something chosen without one. */
export function FieldError({ id, children }: { id?: string; children: ReactNode }) {
    return (
        <p id={id} role="alert" className="flex gap-1.5 text-sm font-semibold text-down-text">
            <CircleAlertIcon aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
            {children}
        </p>
    );
}

export function Field({ label, description, error, children }: Props) {
    const id = useId();
    const describedBy = [description && `${id}-description`, error && `${id}-error`].filter(Boolean).join(' ');

    return (
        <div className="grid gap-1.5">
            <Label htmlFor={id}>{label}</Label>
            {children({
                id,
                'aria-describedby': describedBy || undefined,
                'aria-invalid': error ? true : undefined,
            })}
            {description && (
                <p id={`${id}-description`} className="text-sm text-muted-foreground">
                    {description}
                </p>
            )}
            {error && <FieldError id={`${id}-error`}>{error}</FieldError>}
        </div>
    );
}
