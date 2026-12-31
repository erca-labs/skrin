import { ChevronDownIcon, FileIcon, FolderIcon, UploadIcon } from 'lucide-react';
import { type ReactElement, useRef, useState } from 'react';

import { PhoneAction } from '@/components/PhoneAction';
import { Button } from '@/components/ui/button';
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { canPickDirectories, type PickedFile, pickedFromInput } from '@/lib/pickedFiles';

interface Props {
    onPick: (files: PickedFile[]) => void;
    /** Shows the folder choice even where the browser can't pick one, for /design. */
    forceFolderChoice?: boolean;
}

/**
 * The folder page's Upload button. Where the browser can choose a whole folder it opens
 * a short menu: Files or Folder. Elsewhere (phones) it opens the file picker straight away.
 */
export function UploadButton({ onPick, forceFolderChoice = false }: Props) {
    const filesRef = useRef<HTMLInputElement>(null);
    const folderRef = useRef<HTMLInputElement>(null);
    const [folders] = useState(() => forceFolderChoice || canPickDirectories());

    const inputs = (
        <>
            <input
                ref={filesRef}
                type="file"
                multiple
                className="sr-only"
                tabIndex={-1}
                aria-label="Choose files to upload"
                onChange={(event) => {
                    onPick(pickedFromInput(event.target.files));
                    event.target.value = '';
                }}
            />
            {folders && (
                <input
                    ref={folderRef}
                    type="file"
                    className="sr-only"
                    tabIndex={-1}
                    aria-label="Choose a folder to upload"
                    {...{ webkitdirectory: '' }}
                    onChange={(event) => {
                        onPick(pickedFromInput(event.target.files));
                        event.target.value = '';
                    }}
                />
            )}
        </>
    );

    const chooseFiles = () => filesRef.current?.click();
    const withMenu = (button: ReactElement) => (
        <DropdownMenu>
            <DropdownMenuTrigger asChild>{button}</DropdownMenuTrigger>
            <DropdownMenuContent className="min-w-40">
                <DropdownMenuItem onSelect={chooseFiles}>
                    <FileIcon aria-hidden="true" />
                    Files
                </DropdownMenuItem>
                <DropdownMenuItem onSelect={() => folderRef.current?.click()}>
                    <FolderIcon aria-hidden="true" />
                    Folder
                </DropdownMenuItem>
            </DropdownMenuContent>
        </DropdownMenu>
    );
    const button = (
        <Button className="max-md:hidden" onClick={folders ? undefined : chooseFiles}>
            <UploadIcon aria-hidden="true" />
            Upload
            {folders && <ChevronDownIcon aria-hidden="true" className="-mr-1" />}
        </Button>
    );
    const phoneButton = (
        <Button variant="round" aria-label="Upload" onClick={folders ? undefined : chooseFiles}>
            <UploadIcon aria-hidden="true" />
        </Button>
    );

    return (
        <>
            {inputs}
            {folders ? withMenu(button) : button}
            <PhoneAction>{folders ? withMenu(phoneButton) : phoneButton}</PhoneAction>
        </>
    );
}
