import { cva } from 'class-variance-authority';

const tableCellHorizontalPadding = 'pl-2 pr-2';

export const tableShellVariants = cva(
    'overflow-hidden rounded-lg',
    {
        variants: {
            withToolbar: {
                true: '',
                false: '',
            },
            bordered: {
                true: 'border border-solid border-[var(--color-border-subtle,var(--app-border,#e5e7eb))]',
                false: '',
            },
            surface: {
                true: 'bg-[var(--color-bg-card,var(--app-surface,#fff))]',
                false: '',
            },
        },
        defaultVariants: {
            withToolbar: false,
            bordered: true,
            surface: true,
        },
    },
);

export const tableScrollVariants = cva('w-full overflow-auto', {
    variants: {
        stickyHeader: {
            true: '',
            false: '',
        },
    },
    defaultVariants: {
        stickyHeader: false,
    },
});

export const tableRootVariants = cva('management-data-table w-full border-separate border-spacing-0 text-left text-[13px] [&_thead>tr>th:first-child]:rounded-l-[99px] [&_thead>tr>th:last-child]:rounded-r-[99px]', {
    variants: {
        layout: {
            fixed: 'table-fixed',
            auto: 'table-auto',
        },
    },
    defaultVariants: {
        layout: 'fixed',
    },
});

export const tableHeaderCellVariants = cva(
    [
        `h-[32px] min-h-[32px] ${tableCellHorizontalPadding} py-0 bg-[var(--color-bg-secondary,#FAFAFA)] text-[12px] font-normal`,
        'text-[var(--color-text-text-secondary,var(--app-text-secondary,#84888c))]',
    ].join(' '),
    {
        variants: {
            align: {
                left: 'text-left',
                center: 'text-center',
                right: 'text-right',
            },
            stickyHeader: {
                true: 'sticky top-0 z-[2]',
                false: '',
            },
            stickySide: {
                left: 'sticky z-[3] overflow-visible',
                right: 'sticky z-[3] overflow-visible',
                none: '',
            },
            bordered: {
                true: 'border-b [border-bottom-style:solid] border-[var(--color-border-subtle,var(--app-border,#e5e7eb))]',
                false: '',
            },
            withColumnBorders: {
                true: 'border-r [border-right-style:solid] border-[var(--color-border-subtle,var(--app-border,#e5e7eb))] last:border-r-0',
                false: '',
            },
            surface: {
                true: '',
                false: '',
            },
        },
        defaultVariants: {
            align: 'left',
            stickyHeader: false,
            stickySide: 'none',
            bordered: true,
            withColumnBorders: false,
            surface: true,
        },
        compoundVariants: [
            {
                stickyHeader: true,
                stickySide: 'left',
                class: '!z-[4]',
            },
            {
                stickyHeader: true,
                stickySide: 'right',
                class: '!z-[4]',
            },
        ],
    },
);

export const tableBodyCellVariants = cva(
    [
        `${tableCellHorizontalPadding} h-[40px] min-h-[40px] py-0 text-[13px] font-normal transition-colors`,
        // 底色跟页面背景一致（--color-bg-primary），不再用卡片底色，避免与外层卡片有色差
        'bg-[var(--color-bg-primary,var(--app-surface,#fff))] text-[var(--color-text-text-primary,var(--app-text,#111827))]',
    ].join(' '),
    {
        variants: {
            align: {
                left: 'text-left',
                center: 'text-center',
                right: 'text-right',
            },
            ellipsis: {
                true: 'truncate max-w-0',
                false: '',
            },
            nowrap: {
                true: 'whitespace-nowrap',
                false: '',
            },
            stickySide: {
                left: 'sticky z-[1] overflow-visible',
                right: 'sticky z-[1] overflow-visible',
                none: '',
            },
            bordered: {
                true: 'border-b [border-bottom-style:solid] border-[var(--color-border-subtle,var(--app-border,#e5e7eb))]',
                false: '',
            },
            withColumnBorders: {
                true: 'border-r [border-right-style:solid] border-[var(--color-border-subtle,var(--app-border,#e5e7eb))] last:border-r-0',
                false: '',
            },
            hoverable: {
                true: 'group-hover:!bg-[var(--color-bg-secondary,var(--app-accent-soft,#f3f4f6))]',
                false: '',
            },
            surface: {
                true: '',
                false: 'bg-[var(--color-bg-primary,var(--app-surface,#fff))]',
            },
        },
        defaultVariants: {
            align: 'left',
            ellipsis: false,
            nowrap: false,
            stickySide: 'none',
            bordered: true,
            withColumnBorders: false,
            hoverable: true,
            surface: true,
        },
    },
);

export const tableRowVariants = cva('group rounded-[99px] transition-colors', {
    variants: {
        clickable: {
            true: 'cursor-pointer',
            false: '',
        },
        expanded: {
            true: '',
            false: '',
        },
        hoverable: {
            true: 'hover:rounded-[99px] hover:[&>td]:!bg-[var(--color-bg-secondary,var(--app-accent-soft,#f3f4f6))]',
            false: '',
        },
    },
    defaultVariants: {
        clickable: false,
        expanded: false,
        hoverable: true,
    },
});

export const toolbarVariants = cva(
    'flex flex-col gap-3 border-b [border-bottom-style:solid] border-[var(--color-border-subtle,var(--app-border,#e5e7eb))] px-4 py-4 sm:flex-row sm:items-center sm:justify-between',
);

export const toolbarTitleVariants = cva(
    'text-[16px] font-semibold text-[var(--color-text-primary,var(--app-text,#111827))]',
);

export const toolbarDescriptionVariants = cva(
    'mt-1 text-[12px] text-[var(--color-text-secondary,var(--app-text-secondary,#6b7280))]',
);

export const paginationShellVariants = cva(
    'flex flex-col gap-3 px-4 py-3 sm:flex-row sm:items-center sm:justify-end',
    {
        variants: {
            bordered: {
                true: 'border-t [border-top-style:solid] border-[var(--color-border-subtle,var(--app-border,#e5e7eb))]',
                false: '',
            },
        },
        defaultVariants: {
            bordered: true,
        },
    },
);

export const stickyEdgeShadowLeft =
    'after:pointer-events-none after:absolute after:bottom-[-4px] after:right-[-20px] after:top-1 after:w-[20px] after:bg-gradient-to-r after:from-[#0D1F4212] after:to-transparent after:opacity-30 after:content-[""]';

export const stickyEdgeShadowRight =
    'before:pointer-events-none before:absolute before:bottom-[-4px] before:left-[-20px] before:top-1 before:w-[20px] before:bg-gradient-to-l before:from-[#0D1F4212] before:to-transparent before:opacity-30 before:content-[""]';

export const loadingOverlayVariants = cva(
    'py-12 text-[13px] text-[var(--color-text-secondary,var(--app-text-secondary,#6b7280))]',
);

export const emptyStateVariants = cva(
    'py-12 text-[13px] text-[var(--color-text-secondary,var(--app-text-secondary,#6b7280))]',
);

export const expandedRowCellVariants = cva(
    `${tableCellHorizontalPadding} py-3`,
    {
        variants: {
            bordered: {
                true: 'border-b [border-bottom-style:solid] border-[var(--color-border-subtle,var(--app-border,#e5e7eb))]',
                false: '',
            },
            surface: {
                true: 'bg-[var(--color-bg-secondary,var(--app-surface-alt,#f9fafb))]',
                false: '',
            },
        },
        defaultVariants: {
            bordered: true,
            surface: true,
        },
    },
);
