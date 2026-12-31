import { useState } from 'react';

import { FileGlyph } from '@/components/FileGlyph';
import { FolderGlyph } from '@/components/FolderGlyph';
import { cn } from '@/lib/utils';

interface Props {
    name: string;
    kind: 'file' | 'dir';
    /** Shown instead of the icon when the file is a picture. */
    thumbnail?: string;
    className?: string;
}

/** The icon of a file or folder in a list. The drawings fill the box in proportion, so it works in any size. */
export function EntryIcon({ name, kind, thumbnail, className }: Props) {
    const [failed, setFailed] = useState(false);

    return (
        <span
            aria-hidden="true"
            className={cn('flex size-9 shrink-0 items-center justify-center md:size-7', className)}
        >
            {kind === 'dir' ? (
                <FolderGlyph className="w-[94%]" />
            ) : thumbnail && !failed ? (
                <img
                    src={thumbnail}
                    alt=""
                    loading="lazy"
                    className="size-full rounded-sm object-cover shadow-control"
                    onError={() => setFailed(true)}
                />
            ) : (
                <FileGlyph name={name} className="h-[92%]" />
            )}
        </span>
    );
}
