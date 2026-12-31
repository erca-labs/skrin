import { DownloadIcon } from 'lucide-react';

import { FilePreview, type PreviewKind } from '@/components/FilePreview';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogTitle } from '@/components/ui/dialog';
import { formatBytes, formatDate } from '@/lib/format';
import { useCloseOnBack } from '@/lib/navigation';

interface PreviewedFile {
    name: string;
    path: string;
    size: number;
    modified_at: string;
    preview_kind: PreviewKind;
}

interface Props {
    /** The file to show, or null when the dialog is closed. */
    file: PreviewedFile | null;
    /** Where the file is, to look at or to download. */
    href: (action: 'preview' | 'download', path: string) => string;
    onClose: () => void;
    /** Off where the page itself decides what going back closes. */
    closeOnBack?: boolean;
}

/** A file from a list, shown over it. Going back closes it. */
export function FilePreviewDialog({ file, href, onClose, closeOnBack = true }: Props) {
    useCloseOnBack(closeOnBack && file !== null, onClose);

    return (
        <Dialog open={file !== null} onOpenChange={(open) => !open && onClose()}>
            <DialogContent className="sm:max-w-3xl">
                {file && (
                    <>
                        <DialogTitle>{file.name}</DialogTitle>
                        <DialogDescription>
                            {formatBytes(file.size)}, updated {formatDate(file.modified_at)}
                        </DialogDescription>
                        <div className="flex max-h-[65dvh] min-h-32 items-center justify-center overflow-auto rounded-lg bg-muted p-2">
                            <FilePreview kind={file.preview_kind} src={href('preview', file.path)} name={file.name} />
                        </div>
                        <DialogFooter>
                            <Button asChild>
                                <a href={href('download', file.path)}>
                                    <DownloadIcon aria-hidden="true" />
                                    Download
                                </a>
                            </Button>
                        </DialogFooter>
                    </>
                )}
            </DialogContent>
        </Dialog>
    );
}
