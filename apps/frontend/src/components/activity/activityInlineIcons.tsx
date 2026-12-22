export function ActivityInlineAttachmentIcon({ className }: { className?: string }) {
    return (
        <svg aria-hidden className={className} fill="none" viewBox="0 0 16 16" xmlns="http://www.w3.org/2000/svg">
            <path
                d="M8.60026 0.00406901C8.76732 0.0202175 8.92488 0.0920372 9.04704 0.209147L10.9912 2.07275L12.9362 3.93717C13.0836 4.0786 13.1673 4.27405 13.1673 4.47835V14.917C13.1673 15.3312 12.8312 15.6673 12.417 15.6673H0.750326C0.336112 15.6673 1.34163e-07 15.3312 0 14.917V0.750326C0 0.336112 0.336112 0 0.750326 0H8.52783L8.60026 0.00406901ZM1.50065 14.1667H11.6667V4.79736L9.95361 3.15592L8.22754 1.50065H1.50065V14.1667ZM7.88818 9.91292H3.25033V8.41227H7.88818V9.91292ZM9.74284 6.65202H3.25033V5.15137H9.74284V6.65202Z"
                fill="currentColor"
                transform="translate(2.73346 1.73346) scale(0.8)"
            />
        </svg>
    );
}

export function ActivityInlineLinkIcon({ className }: { className?: string }) {
    return (
        <svg aria-hidden className={className} fill="none" viewBox="0 0 16 16" xmlns="http://www.w3.org/2000/svg">
            <path
                d="M6.24 9.76a2.67 2.67 0 0 0 3.78 0l2.12-2.12a2.67 2.67 0 1 0-3.78-3.78L7.7 4.52"
                stroke="currentColor"
                strokeLinecap="round"
                strokeLinejoin="round"
                strokeWidth="1.3"
            />
            <path
                d="M9.76 6.24a2.67 2.67 0 0 0-3.78 0L3.86 8.36a2.67 2.67 0 1 0 3.78 3.78l.66-.66"
                stroke="currentColor"
                strokeLinecap="round"
                strokeLinejoin="round"
                strokeWidth="1.3"
            />
        </svg>
    );
}
