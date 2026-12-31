import { useState } from 'react';

interface Props {
    src: string;
    alt: string;
    className?: string;
}

/** A picture in a preview, or a calm line when it can't be shown. */
export function PreviewImage({ src, alt, className }: Props) {
    const [failed, setFailed] = useState(false);

    if (failed) {
        return <p className="text-sm text-muted-foreground">No preview for this file. Download it to open it.</p>;
    }

    return <img src={src} alt={alt} className={className} onError={() => setFailed(true)} />;
}
