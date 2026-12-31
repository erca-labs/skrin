import { CheckIcon, MinusIcon } from 'lucide-react';
import { type ComponentProps, useEffect, useRef } from 'react';

import { cn } from '@/lib/utils';

type Props = Omit<ComponentProps<'input'>, 'type'> & {
    /** Shows a dash for "some of these", as a select-all box does when only part of a list is picked. */
    indeterminate?: boolean;
};

/** A real checkbox, drawn to match the brand. The box around it, as tall as a button, keeps it easy to tap. */
export function Checkbox({ className, indeterminate = false, ...props }: Props) {
    const ref = useRef<HTMLInputElement>(null);

    useEffect(() => {
        if (ref.current) {
            ref.current.indeterminate = indeterminate;
        }
    }, [indeterminate]);

    return (
        <span
            className={cn(
                'relative inline-flex size-(--control-height) shrink-0 items-center justify-center',
                className,
            )}
        >
            <input
                ref={ref}
                type="checkbox"
                className="peer absolute inset-0 m-0 cursor-pointer appearance-none rounded-md disabled:cursor-default"
                {...props}
            />
            <span
                aria-hidden="true"
                className="pointer-events-none flex size-5 items-center justify-center rounded-sm border border-input bg-card text-primary-foreground peer-checked:border-primary peer-checked:bg-primary peer-indeterminate:border-primary peer-indeterminate:bg-primary peer-disabled:opacity-40 [&_svg]:size-3.5 [&_svg]:stroke-3"
            >
                {indeterminate ? <MinusIcon /> : <CheckIcon className="invisible [.peer:checked~*_&]:visible" />}
            </span>
        </span>
    );
}
