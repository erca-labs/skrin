import { Link } from '@inertiajs/react';
import { ChevronRightIcon } from 'lucide-react';

/** The way back, above a page's title. Every step can be opened, and the page itself is left out. */
export function Breadcrumbs({ items }: { items: { label: string; href: string }[] }) {
    return (
        <nav aria-label="Breadcrumb" className="flex flex-wrap items-center gap-1 text-sm text-muted-foreground">
            {items.map((item, index) => (
                <span key={item.href} className="inline-flex items-center gap-1">
                    {index > 0 && <ChevronRightIcon aria-hidden="true" className="size-4" />}
                    <Link href={item.href} className="rounded-sm hover:text-foreground">
                        {item.label}
                    </Link>
                </span>
            ))}
        </nav>
    );
}
