import type { LucideIcon } from 'lucide-react';
import type { ReactNode } from 'react';

import { cn } from '@/lib/utils';

interface Props {
    icon: LucideIcon;
    title: string;
    iconClassName?: string;
    children: ReactNode;
}

/** Says why a list is empty and what to do next. Flat on purpose: the page is already a panel. */
export function EmptyState({ icon: Icon, title, iconClassName, children }: Props) {
    return (
        <div className="grid justify-items-center gap-2 px-6 py-14 text-center">
            <Icon aria-hidden="true" className={cn('size-7 text-muted-foreground', iconClassName)} />
            <p className="font-semibold">{title}</p>
            <p className="text-sm text-muted-foreground">{children}</p>
        </div>
    );
}
