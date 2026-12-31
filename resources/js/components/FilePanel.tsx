import { DownloadIcon, EllipsisIcon, EyeIcon, LinkIcon, XIcon } from 'lucide-react';
import { type ReactNode, useEffect, useRef } from 'react';

import { EntryIcon } from '@/components/EntryIcon';
import { fileKindLabel } from '@/components/FileGlyph';
import type { PreviewKind } from '@/components/FilePreview';
import { FileVersions } from '@/components/FileVersions';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/components/ui/dialog';
import { DropdownMenu, DropdownMenuContent, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import { formatBytes } from '@/lib/format';
import type { VersionsApi } from '@/lib/versions';

export interface PanelFile {
    name: string;
    path: string;
    size: number;
    modified_at: string;
    preview_kind: PreviewKind;
}

interface Props {
    folderId: number;
    file: PanelFile;
    href: (action: 'download' | 'thumb', path: string) => string;
    /** Everything else that can be done with the file, as DropdownMenuItem. Left out when there is nothing. */
    menu?: ReactNode;
    /** Only for people who may change the file. */
    showVersions: boolean;
    versionsApi?: VersionsApi;
    onPreview: () => void;
    onShare: () => void;
    onRestored: () => void;
    onClose: () => void;
}

/** As tall for every file, and as wide as the icon or the picture is. */
const largeIcon = 'h-16 w-auto md:h-16 md:w-auto [&_img]:size-16 [&_svg]:h-full';

function describe(file: PanelFile): string {
    return `${fileKindLabel(file.name)}, ${formatBytes(file.size)}`;
}

function thumbnailOf({ file, href }: Props): string | undefined {
    return file.preview_kind === 'image' ? href('thumb', file.path) : undefined;
}

function Versions({ folderId, file, showVersions, versionsApi, onRestored }: Props) {
    return (
        showVersions && (
            <div className="border-t border-border pt-5 max-lg:border-t-0 max-lg:pt-2">
                <FileVersions
                    key={file.path}
                    folderId={folderId}
                    file={file}
                    api={versionsApi}
                    onRestored={onRestored}
                />
            </div>
        )
    );
}

function More({ name, menu, children }: { name: string; menu: ReactNode; children: ReactNode }) {
    return (
        <DropdownMenu>
            <DropdownMenuTrigger asChild aria-label={`More for ${name}`}>
                {children}
            </DropdownMenuTrigger>
            <DropdownMenuContent>{menu}</DropdownMenuContent>
        </DropdownMenu>
    );
}

/** The open file, beside the list that it's in. It fills the right end of the page's sheet. */
export function FilePanel({ takeFocus = false, ...props }: Props & { takeFocus?: boolean }) {
    const { file, href, menu, onPreview, onShare, onClose } = props;
    const panelRef = useRef<HTMLElement>(null);

    // Someone on the keyboard goes on from here, instead of past every row that's left.
    useEffect(() => {
        if (takeFocus) {
            panelRef.current?.focus({ preventScroll: true });
        }
    }, [takeFocus, file.path]);

    return (
        <aside
            ref={panelRef}
            data-file-panel
            tabIndex={-1}
            aria-label={file.name}
            className="w-78 shrink-0 rounded-r-xl border-l border-border bg-panel outline-none"
        >
            <div className="sticky top-0 grid max-h-dvh grid-cols-1 gap-5 overflow-y-auto px-5.5 py-6 [scrollbar-width:thin]">
                <div className="grid grid-cols-1 gap-4">
                    <div className="flex items-start justify-between">
                        <EntryIcon
                            key={file.path}
                            name={file.name}
                            kind="file"
                            thumbnail={thumbnailOf(props)}
                            className={largeIcon}
                        />
                        <Button
                            variant="icon"
                            aria-label="Close"
                            className="-mt-1.5 -mr-2.5 text-muted-foreground hover:text-foreground"
                            onClick={onClose}
                        >
                            <XIcon aria-hidden="true" />
                        </Button>
                    </div>
                    <div className="grid gap-0.5">
                        <h2 className="text-title wrap-anywhere">{file.name}</h2>
                        <p className="text-sm text-muted-foreground">{describe(file)}</p>
                    </div>
                    <div className="flex gap-1.5 *:flex-auto *:px-2">
                        {file.preview_kind && (
                            <Button variant="outline" onClick={onPreview}>
                                Preview
                            </Button>
                        )}
                        <Button asChild variant="outline">
                            <a href={href('download', file.path)}>Download</a>
                        </Button>
                        <Button variant="outline" onClick={onShare}>
                            Share
                        </Button>
                        {menu && (
                            <More name={file.name} menu={menu}>
                                <Button variant="outline" className="max-w-(--control-height)">
                                    <EllipsisIcon aria-hidden="true" />
                                </Button>
                            </More>
                        )}
                    </div>
                </div>
                <Versions {...props} />
            </div>
        </aside>
    );
}

/** The same in a sheet over the list, where there is no room beside it. */
export function FileSheet({ file: open, ...rest }: Omit<Props, 'file'> & { file: PanelFile | null }) {
    return (
        <Dialog open={open !== null} onOpenChange={(next) => !next && rest.onClose()}>
            <DialogContent>{open && <SheetBody {...rest} file={open} />}</DialogContent>
        </Dialog>
    );
}

function SheetBody(props: Props) {
    const { file, href, menu, onPreview, onShare } = props;

    return (
        <>
            <div className="flex items-center gap-4 pr-10">
                <EntryIcon name={file.name} kind="file" thumbnail={thumbnailOf(props)} className={largeIcon} />
                <div className="grid min-w-0 gap-0.5">
                    <DialogTitle className="pr-0 wrap-anywhere">{file.name}</DialogTitle>
                    <DialogDescription className="mt-0">{describe(file)}</DialogDescription>
                </div>
            </div>
            <div className="grid auto-cols-fr grid-flow-col gap-2.5">
                {file.preview_kind && (
                    <Button variant="tile" onClick={onPreview}>
                        <EyeIcon aria-hidden="true" />
                        Preview
                    </Button>
                )}
                <Button asChild variant="tile">
                    <a href={href('download', file.path)}>
                        <DownloadIcon aria-hidden="true" />
                        Download
                    </a>
                </Button>
                <Button variant="tile" onClick={onShare}>
                    <LinkIcon aria-hidden="true" />
                    Share
                </Button>
                {menu && (
                    <More name={file.name} menu={menu}>
                        <Button variant="tile">
                            <EllipsisIcon aria-hidden="true" />
                            More
                        </Button>
                    </More>
                )}
            </div>
            <Versions {...props} />
        </>
    );
}
