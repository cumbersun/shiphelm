import type { CSSProperties } from 'react';

export const MANAGEMENT_LIST_SECTION_CLASS_NAME =
    'flex min-h-0 min-w-0 flex-1 flex-col gap-2 overflow-hidden rounded-[12px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] px-4 pb-4 pt-2';

export const MANAGEMENT_PRIMARY_LIST_SECTION_CLASS_NAME =
    'flex min-h-0 min-w-0 flex-1 flex-col gap-3 overflow-hidden rounded-[12px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] px-4 pb-4 pt-2';

export const MANAGEMENT_ANT_TABLE_CLASS_NAME =
    'flex min-h-0 flex-1 flex-col [&.ant-table-wrapper]:!rounded-none [&_.ant-spin-nested-loading]:!min-h-0 [&_.ant-spin-nested-loading]:!flex-1 [&_.ant-spin-container]:!min-h-0 [&_.ant-table]:!bg-transparent [&_.ant-table]:!rounded-none [&_.ant-table-container]:!rounded-none [&_.ant-table-header]:!rounded-none [&_.ant-table-content]:!rounded-none [&_table]:!rounded-none [&_.ant-table-thead>tr>th]:!h-[32px] [&_.ant-table-thead>tr>th]:!border-b-0 [&_.ant-table-thead>tr>th::before]:!hidden [&_.ant-table-thead>tr>th]:!bg-[var(--color-bg-secondary,var(--app-surface-alt))] [&_.ant-table-thead>tr>th]:!px-2 [&_.ant-table-thead>tr>th]:!py-0 [&_.ant-table-thead>tr>th]:!text-[12px] [&_.ant-table-thead>tr>th]:!font-normal [&_.ant-table-thead>tr>th]:!text-[var(--color-text-text-secondary,var(--app-text-secondary))] [&_.ant-table-thead>tr>th:first-child]:!rounded-l-[99px] [&_.ant-table-thead>tr>th:last-child]:!rounded-r-[99px] [&_.ant-table-tbody>tr.ant-table-row>td]:!h-[44px] [&_.ant-table-tbody>tr.ant-table-row>td]:!border-b-0 [&_.ant-table-tbody>tr.ant-table-row>td]:!px-2 [&_.ant-table-tbody>tr.ant-table-row>td]:!py-0 [&_.ant-table-tbody>tr.ant-table-row>td]:!text-[13px] [&_.ant-table-tbody>tr.ant-table-row>td]:!font-normal [&_.ant-table-row:hover>td]:!bg-[var(--color-bg-secondary,var(--app-accent-soft))] [&_.ant-table-container::before]:!hidden [&_.ant-table-container::after]:!hidden';

export const MANAGEMENT_DATA_TABLE_CLASS_NAME =
    'border-separate border-spacing-0 [&_thead_tr]:!h-[32px] [&_thead_th]:!h-[32px] [&_thead_th]:!bg-[var(--color-bg-secondary,var(--app-surface-alt))] [&_thead_th]:!px-2 [&_thead_th]:!py-0 [&_thead_th]:!text-[12px] [&_thead_th]:!font-normal [&_thead_th]:!text-[var(--color-text-text-secondary,var(--app-text-secondary))] [&_tbody_tr]:!h-auto [&_tbody_td]:!h-[44px] [&_tbody_td]:!px-2 [&_tbody_td]:!py-0 [&_tbody_td]:!text-[13px] [&_tbody_td]:!font-normal';

export const MANAGEMENT_COMPACT_TOOLBAR_CLASS_NAME =
    'advanced-entity-list-toolbar mt-3 flex flex-wrap items-center gap-1';

export const MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME =
    'advanced-entity-list-search w-[200px] shrink-0';

export const MANAGEMENT_LIST_SEARCH_INPUT_STYLES = {
    wrapper: {
        '--gui-input-px': '12px',
    } as CSSProperties,
};

/** Gate primary Tabs `sm` size maps to `--gui-tabs-primary-sm-h: 40px`. */
export const MANAGEMENT_PRIMARY_TAB_SIZE = 'sm' as const;

export const MANAGEMENT_COMPACT_PRIMARY_TAB_CLASS_NAMES = {
    list: 'gap-4',
    tab: '!px-0 !font-medium !text-[14px]',
} as const;

export const VIEW_MANAGEMENT_PRIMARY_TAB_CLASS_NAMES = {
    list: 'gap-3',
    tab: '!px-0 !font-medium !text-[14px]',
} as const;

export const VIEW_MANAGEMENT_DATA_TABLE_CLASS_NAME =
    'border-separate border-spacing-0 [&_thead_th:last-child]:!pr-3 [&_tbody_tr]:!h-[44px] [&_tbody_td]:!h-[44px] [&_tbody_td]:!px-3 [&_tbody_td]:!py-0 [&_tbody_td:last-child]:!pr-3';

/** Sticky-right action columns keep DataTable default 16px right inset (resource calendar uses px-4). */
export const MANAGEMENT_STICKY_ACTION_COLUMN_PADDING_CLASS_NAME = '!pr-4';

export const MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME =
    '!gap-2 !text-[13px] !leading-[20px] !font-normal !rounded-[99px] !bg-transparent !text-[var(--color-text-text-secondary,var(--app-text-secondary))] [&[data-with-left-section=true]]:!px-2 [&_.tabler-icon]:[stroke-width:1.5] enabled:hover:!bg-[var(--gui-button-secondary-bg)] enabled:hover:!text-[var(--color-text-text-primary,var(--app-text))]';

/** List filters with a leading semantic icon; reserve both icon and chevron space. */
/**
 * 管理列表筛选的提示色，与 SearchInput 管理列表的 placeholder、放大镜图标同色（SearchInput.css `--management-search-hint-color`）。
 * Tailwind 只识别字面量类名，以下各常量均完整写出，不做字符串拼接。
 */
export const MANAGEMENT_FILTER_HINT_TEXT_CLASS_NAME = 'text-[12px] font-normal text-[color-mix(in_srgb,var(--color-text-text-secondary)_75%,var(--color-text-text-primary))]';
/** 未筛选时 Select 的文字：与搜索框 placeholder 同字号、字重、颜色。 */
export const MANAGEMENT_FILTER_SELECT_IDLE_TEXT_CLASS_NAME = '!text-[12px] !font-normal !text-[color-mix(in_srgb,var(--color-text-text-secondary)_75%,var(--color-text-text-primary))]';
/** Select 左侧图标与搜索框左侧图标同色，作为 Mantine `section` className 使用（右侧箭头不受影响）。 */
export const MANAGEMENT_FILTER_SELECT_ICON_CLASS_NAME = '[&[data-position=left]]:!text-[color-mix(in_srgb,var(--color-text-text-secondary)_75%,var(--color-text-text-primary))]';

/** 已选具体值的管理列表筛选 Select；真正的 placeholder 也按搜索框提示文案展示。 */
export const MANAGEMENT_FILTER_SELECT_CLASS_NAMES = {
    wrapper: '!h-8 management-filter-control',
    input: '!h-8 !w-full !rounded-full !border-0 !pl-8 !pr-8 !text-[14px] !font-normal !text-[var(--color-text-text-primary)] placeholder:!text-[12px] placeholder:!font-normal placeholder:!text-[color-mix(in_srgb,var(--color-text-text-secondary)_75%,var(--color-text-text-primary))]',
    section: MANAGEMENT_FILTER_SELECT_ICON_CLASS_NAME,
} as const;

/** 未筛选（值为「全部 / 所有…」）时按占位文案展示：字号、字重、颜色与左侧搜索框 placeholder 一致。 */
export const MANAGEMENT_FILTER_SELECT_IDLE_CLASS_NAMES = {
    wrapper: '!h-8 management-filter-control',
    input: '!h-8 !w-full !rounded-full !border-0 !pl-8 !pr-8 !text-[12px] !font-normal !text-[color-mix(in_srgb,var(--color-text-text-secondary)_75%,var(--color-text-text-primary))]',
    section: MANAGEMENT_FILTER_SELECT_ICON_CLASS_NAME,
} as const;

export function managementFilterSelectClassNames(active: boolean) {
    return active ? MANAGEMENT_FILTER_SELECT_CLASS_NAMES : MANAGEMENT_FILTER_SELECT_IDLE_CLASS_NAMES;
}

/** 管理列表 DataTable 单元格：44px 行高、透明背景，与需求管理列表一致。 */
export const MANAGEMENT_LIST_CELL_CLASS_NAME = '!h-[44px] !border-b-0 !bg-[var(--project-space-content-bg,var(--color-bg-primary))] !py-0';
/** 人员、多值标签、操作等需要浮层或悬停外溢的单元格。 */
export const MANAGEMENT_LIST_OVERFLOW_CELL_CLASS_NAME = `${MANAGEMENT_LIST_CELL_CLASS_NAME} !overflow-visible`;
