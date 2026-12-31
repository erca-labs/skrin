import { ChevronRightIcon } from 'lucide-react';
import { type ReactNode, useState } from 'react';

/**
 * One topic on a settings page. Closed, it's a single row with its title and
 * current state, so the page reads as a short list. Opening it shows the rest.
 */
export function SettingsSection({
    title,
    state,
    defaultOpen = false,
    children,
}: {
    title: string;
    /** What it's set to now, in a word or two. */
    state?: string;
    defaultOpen?: boolean;
    children: ReactNode;
}) {
    const [open, setOpen] = useState(defaultOpen);

    return (
        <details
            className="group/section max-md:border-b max-md:border-border max-md:last:border-b-0"
            open={open}
            onToggle={(event) => {
                // A nested <details> has its own toggle, which React passes up here.
                if (event.target === event.currentTarget) {
                    setOpen(event.currentTarget.open);
                }
            }}
        >
            <summary className="-mx-3 flex min-h-14 cursor-pointer list-none items-center gap-3 rounded-md px-3 hover:bg-muted md:min-h-11 [&::-webkit-details-marker]:hidden">
                <h3 className="min-w-0 flex-1 text-field font-medium md:text-base">{title}</h3>
                {state && <span className="max-w-2/3 truncate text-sm text-muted-foreground">{state}</span>}
                <ChevronRightIcon
                    aria-hidden="true"
                    className="size-4 shrink-0 text-muted-foreground transition-transform group-open/section:rotate-90"
                />
            </summary>
            <div className="grid max-w-2xl gap-5 pt-2 pb-8">{children}</div>
        </details>
    );
}
