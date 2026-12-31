import { EllipsisIcon } from 'lucide-react';
import type { ReactNode } from 'react';

import { Button } from '@/components/ui/button';
import { DropdownMenu, DropdownMenuContent, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import { cn } from '@/lib/utils';

/** The "···" menu at the end of a list row. Pass DropdownMenuItem children. */
export function RowMenu({ name, className, children }: { name: string; className?: string; children: ReactNode }) {
    return (
        <DropdownMenu>
            <DropdownMenuTrigger asChild>
                <Button
                    variant="icon"
                    aria-label={`Actions for ${name}`}
                    className={cn(
                        'text-muted-foreground hover:text-foreground data-[state=open]:bg-muted data-[state=open]:text-foreground',
                        className,
                    )}
                >
                    <EllipsisIcon aria-hidden="true" />
                </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent>{children}</DropdownMenuContent>
        </DropdownMenu>
    );
}
