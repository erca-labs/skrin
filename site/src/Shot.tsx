interface Props {
    className: string;
    light: string;
    dark: string;
    /** The size of the picture, so the page doesn't jump while it loads. */
    size: [width: number, height: number];
    alt: string;
    lazy?: boolean;
}

/** A screenshot of the app itself, never a drawing of it. */
export function Shot({ className, light, dark, size, alt, lazy = true }: Props) {
    return (
        <picture className={className}>
            <source media="(prefers-color-scheme: dark)" srcSet={dark} />
            <img src={light} width={size[0]} height={size[1]} alt={alt} loading={lazy ? 'lazy' : undefined} />
        </picture>
    );
}
