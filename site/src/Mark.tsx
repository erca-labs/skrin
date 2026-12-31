import { useId } from 'react';

interface Props {
    className?: string;
    /** In the colour of the text around it, as the icons in a menu bar are. */
    plain?: boolean;
}

/** The mark from resources/images/brand/mark.svg. */
export function Mark({ className, plain }: Props) {
    const blue = useId();

    return (
        <svg viewBox="3 3.75 18 16.5" aria-hidden="true" className={className}>
            {!plain && (
                <linearGradient id={blue} x1="0" y1="0" x2="0" y2="1">
                    <stop stopColor="#6fb2ff" />
                    <stop offset="1" stopColor="#1c62d6" />
                </linearGradient>
            )}
            <path
                fill={plain ? 'currentColor' : `url(#${blue})`}
                d="M3.57 8.40A5 5 0 0 1 8.5 4.25h7A5 5 0 0 1 20.5 9.25v.96Q12 15.98 3.57 8.40ZM3.5 10.79Q12 17.47 20.5 12.39v2.36A5 5 0 0 1 15.5 19.75h-7a5 5 0 0 1-5-5Z"
            />
        </svg>
    );
}
