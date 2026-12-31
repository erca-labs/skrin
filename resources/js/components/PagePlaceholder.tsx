const rowWidths = ['w-2/5', 'w-3/5', 'w-1/3', 'w-1/2'] as const;

/** Stands in for a page that takes a moment to open. */
export function PagePlaceholder({ title }: { title?: string }) {
    return (
        <div role="status" className="grid gap-6">
            <span className="sr-only">Loading…</span>
            {title ? (
                <p
                    aria-hidden="true"
                    className="text-title-xl font-semibold tracking-[-0.04em] md:text-title-lg md:tracking-[-0.035em]"
                >
                    {title}
                </p>
            ) : (
                <span aria-hidden="true" className="my-1 h-7 w-44 md:h-6 md:w-40 rounded-md bg-muted" />
            )}
            <div aria-hidden="true">
                {rowWidths.map((width) => (
                    <div
                        key={width}
                        className="flex min-h-16 items-center gap-3 border-b border-border last:border-b-0 md:min-h-11 md:border-b-0"
                    >
                        <span className="size-9 shrink-0 rounded-md bg-muted md:size-7" />
                        <span className={`h-3.5 rounded-sm bg-muted ${width}`} />
                    </div>
                ))}
            </div>
        </div>
    );
}
