const REQ_BADGE_BG = 'rgb(0, 98, 214)';

/** 项目空间「需求」四宫格线稿（配合彩色底时使用 currentColor / text-white） */
export function RequirementNavIcon({ className }: { className?: string }) {
    return (
        <svg
            viewBox="0 0 16 16"
            fill="none"
            xmlns="http://www.w3.org/2000/svg"
            className={className}
            width="1em"
            height="1em"
            aria-hidden
            focusable={false}
        >
            <path
                fillRule="evenodd"
                clipRule="evenodd"
                d="M7.33325 2.66665L2.66659 2.66665V4.66665H7.33325V2.66665ZM2.66659 1.33331C1.93021 1.33331 1.33325 1.93027 1.33325 2.66665V4.66665C1.33325 5.40303 1.93021 5.99998 2.66659 5.99998H7.33325C8.06963 5.99998 8.66659 5.40303 8.66659 4.66665V2.66665C8.66659 1.93027 8.06963 1.33331 7.33325 1.33331H2.66659Z"
                fill="currentColor"
            />
            <path
                fillRule="evenodd"
                clipRule="evenodd"
                d="M13.3333 11.3333H8.66659V13.3333H13.3333V11.3333ZM8.66659 9.99998C7.93021 9.99998 7.33325 10.5969 7.33325 11.3333V13.3333C7.33325 14.0697 7.93021 14.6666 8.66659 14.6666H13.3333C14.0696 14.6666 14.6666 14.0697 14.6666 13.3333V11.3333C14.6666 10.5969 14.0696 9.99998 13.3333 9.99998H8.66659Z"
                fill="currentColor"
            />
            <path
                fillRule="evenodd"
                clipRule="evenodd"
                d="M13.3333 7.33331V2.66665L11.3333 2.66665V7.33331H13.3333ZM14.6666 2.66665C14.6666 1.93027 14.0696 1.33331 13.3333 1.33331L11.3333 1.33331C10.5969 1.33331 9.99992 1.93027 9.99992 2.66665V7.33331C9.99992 8.06969 10.5969 8.66665 11.3333 8.66665H13.3333C14.0696 8.66665 14.6666 8.06969 14.6666 7.33331V2.66665Z"
                fill="currentColor"
            />
            <path
                fillRule="evenodd"
                clipRule="evenodd"
                d="M4.66659 13.3333V8.66665L2.66659 8.66665L2.66658 13.3333H4.66659ZM5.99992 8.66665C5.99992 7.93027 5.40297 7.33331 4.66659 7.33331H2.66659C1.93021 7.33331 1.33325 7.93027 1.33325 8.66665L1.33325 13.3333C1.33325 14.0697 1.93021 14.6666 2.66658 14.6666H4.66658C5.40296 14.6666 5.99992 14.0697 5.99992 13.3333V8.66665Z"
                fill="currentColor"
            />
        </svg>
    );
}

export type RequirementNavBadgePlacement = 'sidebar' | 'title';

/** 蓝色底 + 白色图形，与侧栏选中态解耦（背景与 glyph 不变色） */
export function RequirementNavIconWithBadge({
    className,
    placement = 'sidebar',
}: {
    className?: string;
    placement?: RequirementNavBadgePlacement;
}) {
    const box = placement === 'title' ? 'h-7 w-7 rounded-md' : 'h-5 w-5 rounded-[5px]';
    const glyph = placement === 'title' ? 'h-4 w-4' : 'h-[11px] w-[11px]';

    return (
        <span
            className={`project-space-nav-badge inline-flex shrink-0 items-center justify-center !text-white ${box} ${className ?? ''}`}
            style={{ backgroundColor: REQ_BADGE_BG }}
            aria-hidden
        >
            <RequirementNavIcon className={`${glyph} shrink-0 !text-white`} />
        </span>
    );
}
