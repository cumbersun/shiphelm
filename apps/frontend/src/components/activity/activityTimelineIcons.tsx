import type { ReactNode } from 'react';

// SVG paths from the approved activity-timeline.html prototype (20 × 20 viewBox).
const paths = {
    comment: <><path d="M16.8 9.6a6.8 6.8 0 0 1-9.8 6.1L3.2 17l1.1-3.8A6.8 6.8 0 1 1 16.8 9.6Z" /><path d="M7 8.5h6M7 11.5h4" /></>,
    check: <path d="m5 10 3.3 3.3L15 6.7" />,
    flow: <path d="M3 6h13m-4-3 4 3-4 3M17 14H4m4-3-4 3 4 3" />,
    calendar: <><rect x="3" y="4.5" width="14" height="12.5" rx="2" /><path d="M6.5 2.5v4m7-4v4M3 8.5h14M6.5 12h3" /></>,
    user: <><circle cx="10" cy="6.2" r="3" /><path d="M3.8 16.5c.6-3.4 2.7-5.1 6.2-5.1s5.6 1.7 6.2 5.1Z" /></>,
    file: <><path d="M11.5 2.5H5a1.5 1.5 0 0 0-1.5 1.5v12A1.5 1.5 0 0 0 5 17.5h10a1.5 1.5 0 0 0 1.5-1.5V7.5Z" /><path d="M11 2.5v5h5.5M7 11h6m-6 3h4" /></>,
    priority: <path d="M5 16v-4m5 4V8m5 8V4" strokeWidth="2.2" />,
    plus: <path d="M10 4v12M4 10h12" />,
    edit: <path d="m12.5 3.5 4 4M3.5 16.5l1-4L13 4a2.1 2.1 0 0 1 3 3l-8.5 8.5Z" />,
    chevron: <path d="m7 4 6 6-6 6" />,
    reply: <path d="m7.5 5-4 4 4 4M4 9h7c3.5 0 5.5 2 5.5 5.5" />,
    close: <path d="m5 5 10 10M5 15 15 5" />,
} satisfies Record<string, ReactNode>;

export type ActivityTimelineIconName = keyof typeof paths;

export function ActivityTimelineIcon({ name, className }: { name: ActivityTimelineIconName; className?: string }) {
    return (
        <svg aria-hidden="true" className={['activity-timeline__icon', className].filter(Boolean).join(' ')} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round">
            {paths[name]}
        </svg>
    );
}
