import {
    CircleCheckIcon,
    DownloadIcon,
    FolderInputIcon,
    FolderPlusIcon,
    LayoutGridIcon,
    LinkIcon,
    ListIcon,
    PencilIcon,
    Trash2Icon,
} from 'lucide-react';
import type { ReactElement } from 'react';

import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuLabel,
    DropdownMenuRadioGroup,
    DropdownMenuRadioItem,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { sortColumns, sortDirections, type SortColumn, type Sorting, toggleSorting } from '@/lib/sorting';

export type ViewMode = 'list' | 'grid';

interface Props {
    /** The button that opens the menu. */
    children: ReactElement;
    view: ViewMode;
    onViewChange: (view: ViewMode) => void;
    /** Left out where column headings sort. */
    sorting?: Sorting;
    onSortingChange: (sorting: Sorting) => void;
    /** Left out when there is nothing to select. */
    onSelect?: () => void;
    /** Left out where the page has a button for it, and for people who may only view. */
    onNewFolder?: () => void;
    onShare: () => void;
    /** Where the open directory downloads from. The folder it's all in can't be downloaded whole. */
    downloadHref?: string;
    /** What can be done with the open directory itself, for its editors. */
    edit?: { onRename: () => void; onMove: () => void; onTrash: () => void };
}

/** Everything that can be done with the open folder, and how its files are shown. */
export function FolderMenu({
    children,
    view,
    onViewChange,
    sorting,
    onSortingChange,
    onSelect,
    onNewFolder,
    onShare,
    downloadHref,
    edit,
}: Props) {
    return (
        <DropdownMenu>
            <DropdownMenuTrigger asChild>{children}</DropdownMenuTrigger>
            <DropdownMenuContent>
                {onSelect && (
                    <DropdownMenuItem onSelect={onSelect}>
                        <CircleCheckIcon aria-hidden="true" />
                        Select
                    </DropdownMenuItem>
                )}
                {onNewFolder && (
                    <DropdownMenuItem onSelect={onNewFolder}>
                        <FolderPlusIcon aria-hidden="true" />
                        New folder
                    </DropdownMenuItem>
                )}
                <DropdownMenuItem onSelect={onShare}>
                    <LinkIcon aria-hidden="true" />
                    Share link
                </DropdownMenuItem>
                {downloadHref && (
                    <DropdownMenuItem asChild>
                        <a href={downloadHref}>
                            <DownloadIcon aria-hidden="true" />
                            Download
                            <ZipHint />
                        </a>
                    </DropdownMenuItem>
                )}
                {edit && (
                    <>
                        <DropdownMenuItem onSelect={edit.onRename}>
                            <PencilIcon aria-hidden="true" />
                            Rename
                        </DropdownMenuItem>
                        <DropdownMenuItem onSelect={edit.onMove}>
                            <FolderInputIcon aria-hidden="true" />
                            Move
                        </DropdownMenuItem>
                        <DropdownMenuItem onSelect={edit.onTrash}>
                            <Trash2Icon aria-hidden="true" />
                            Move to Trash
                        </DropdownMenuItem>
                    </>
                )}
                <DropdownMenuSeparator />
                <DropdownMenuRadioGroup
                    aria-label="View"
                    value={view}
                    onValueChange={(next) => onViewChange(next === 'grid' ? 'grid' : 'list')}
                >
                    <DropdownMenuRadioItem value="list">
                        <ListIcon aria-hidden="true" />
                        List
                    </DropdownMenuRadioItem>
                    <DropdownMenuRadioItem value="grid">
                        <LayoutGridIcon aria-hidden="true" />
                        Grid
                    </DropdownMenuRadioItem>
                </DropdownMenuRadioGroup>
                {sorting && <SortItems sorting={sorting} onSortingChange={onSortingChange} />}
            </DropdownMenuContent>
        </DropdownMenu>
    );
}

/** Choosing the order that's already used turns it around, as clicking a column heading does. */
function SortItems({ sorting, onSortingChange }: { sorting: Sorting; onSortingChange: (sorting: Sorting) => void }) {
    const direction = sortDirections[sorting.column].find((option) => option.direction === sorting.direction);
    const choose = (column: SortColumn) => onSortingChange(toggleSorting(sorting, column));

    return (
        <>
            <DropdownMenuSeparator />
            <DropdownMenuLabel className="pb-1 text-code">Sort by</DropdownMenuLabel>
            <DropdownMenuRadioGroup aria-label="Sort by" value={sorting.column}>
                {sortColumns.map(({ column, label }) => (
                    <DropdownMenuRadioItem key={column} value={column} onSelect={() => choose(column)}>
                        <span className="flex-1">{label}</span>{' '}
                        {column === sorting.column && (
                            <span className="pl-4 text-code text-muted-foreground">{direction?.label}</span>
                        )}
                    </DropdownMenuRadioItem>
                ))}
            </DropdownMenuRadioGroup>
        </>
    );
}

/** Says quietly that a directory downloads as one ZIP. */
export function ZipHint() {
    return <span className="ml-auto pl-4 text-code font-normal text-muted-foreground">ZIP</span>;
}
