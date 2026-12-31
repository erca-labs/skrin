import { RotateCcwIcon, Trash2Icon } from 'lucide-react';

import { RowMenu } from '@/components/RowMenu';
import { Button } from '@/components/ui/button';
import { DropdownMenuItem, DropdownMenuSeparator } from '@/components/ui/dropdown-menu';

interface Props {
    name: string;
    /** For screen readers, when more than one row has the same name. */
    label?: string;
    onRestore: () => void;
    /** Left out for what can't be deleted by hand. */
    onDelete?: () => void;
}

/** The end of a row for something that can be brought back. Restore has room beside the menu only on a wide screen. */
export function RestoreActions({ name, label = name, onRestore, onDelete }: Props) {
    return (
        <span className="flex items-center justify-end gap-3">
            <Button variant="link" className="max-md:hidden" aria-label={`Restore ${label}`} onClick={onRestore}>
                Restore
            </Button>
            <RowMenu name={label} className={onDelete ? 'max-md:-mr-3' : '-mr-3 md:hidden'}>
                <DropdownMenuItem className="md:hidden" onSelect={onRestore}>
                    <RotateCcwIcon aria-hidden="true" />
                    Restore
                </DropdownMenuItem>
                {onDelete && (
                    <>
                        <DropdownMenuSeparator className="md:hidden" />
                        <DropdownMenuItem onSelect={onDelete}>
                            <Trash2Icon aria-hidden="true" />
                            Delete permanently
                        </DropdownMenuItem>
                    </>
                )}
            </RowMenu>
        </span>
    );
}
