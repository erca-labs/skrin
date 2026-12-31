import type { ComponentProps, ReactNode } from 'react';

import { Checkbox } from '@/components/ui/checkbox';

type Props = Omit<ComponentProps<typeof Checkbox>, 'className'> & {
    label: string;
    description?: ReactNode;
};

/** A checkbox with its words beside it, for a setting that is on or off. All of it can be tapped. */
export function CheckboxField({ label, description, ...props }: Props) {
    return (
        <label className="flex cursor-pointer items-start gap-2.5 text-sm">
            {/* The box is 20px and its tap area 40px: this lines the box up with the fields' left edge. */}
            <Checkbox className="-m-2.5" {...props} />
            <span className="grid gap-0.5">
                <span className="font-semibold">{label}</span>
                {description && <span className="text-muted-foreground">{description}</span>}
            </span>
        </label>
    );
}
