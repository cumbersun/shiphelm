/**
 * @file src/views/project-space/project-manage/detail/sidebar/projectSidebarLayout.tsx
 * @module project-space/project-manage
 * @description 项目新建/详情右侧属性栏共享布局与样式常量。
 * @owner miquel-fe
 */
import type { ReactNode } from 'react';
import { InlineLoading } from '@/ui';
import { PROPERTY_OPTION_CLASS, PROPERTY_SEARCH_CLASS, propertyMenuProps } from '@/ui/propertyPresentation';
import {
    SIDEBAR_FIELD_LEADING_CLASS,
    SIDEBAR_MIRROR_SELECT_ROOT_CLASS,
    SIDEBAR_MIRROR_SELECT_WRAPPER_CLASS,
    SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS,
} from '@/views/requirement-lifecycle/requirementDetailSidebarRowLayout';

export const PROJECT_SIDEBAR_DROPDOWN_Z_INDEX = 1300;

export const PROJECT_SIDEBAR_TYPE_SELECT_POPOVER_WIDTH = propertyMenuProps('standard').popoverWidth;

/** 与需求详情属性栏一致：保存提示固定在属性区右上角 */
export function ProjectSidebarPropertySaveStatus({
    saving,
    error,
    errorMessage = '保存失败，修改已保留，请重试',
}: {
    saving?: boolean;
    error?: boolean;
    errorMessage?: string;
}) {
    if (error) {
        return (
            <span
                role="alert"
                className="absolute right-0 top-0 z-[1] max-w-[200px] text-right text-[11px] leading-[1.3] text-[var(--app-danger)]"
            >
                {errorMessage}
            </span>
        );
    }
    if (!saving) return null;
    return (
        <span
            role="status"
            className="absolute right-0 top-0 z-[1] flex items-center gap-1 text-[11px] text-[var(--color-text-text-secondary,#84888c)]"
        >
            <InlineLoading />
            正在保存
        </span>
    );
}

export const PROJECT_SIDEBAR_FORM_ITEM_CLASS =
    '!mb-0 w-full [&_.ant-form-item-row]:!w-full [&_.ant-form-item-control]:!w-full [&_.ant-form-item-control-input]:!w-full [&_.ant-form-item-control-input-content]:!w-full [&_.ant-form-item-label]:!hidden';

export const PROJECT_SIDEBAR_DATE_FORM_ITEM_CLASS =
    `${PROJECT_SIDEBAR_FORM_ITEM_CLASS} [&_.ant-form-item-row]:!h-6 [&_.ant-form-item-control]:!h-6 [&_.ant-form-item-control-input]:!h-6 [&_.ant-form-item-control-input]:!min-h-6 [&_.ant-form-item-control-input-content]:!h-6`;

export const PROJECT_SIDEBAR_DATE_EDITOR_CLASS =
    "h-full w-full min-w-0 [&_[class*='gui_']]:[--gui-date-bg:transparent] [&_[class*='gui_']]:[--gui-date-hover-bg:transparent] [&_[class*='gui_']]:[--gui-date-active-bg:transparent] [&_[class*='gui_']]:[--gui-date-border-c:transparent] [&_[class*='gui_']]:[--gui-date-hover-border-c:transparent] [&_[class*='gui_']]:[--gui-date-active-border-c:transparent] [&_[class*='gui_']]:[--gui-date-border-w:0px] [&_[class*='gui_']]:[--gui-date-fz:12px] [&_[class*='gui_']]:[--gui-date-h:24px] [&_[class*='gui_']]:[--gui-date-px:4px] [&_[class*='gui_']]:[--gui-date-r:999px] [&_[class*='gui_']]:!bg-transparent [&_[class*='gui_']]:!shadow-none [&_button>div>div]:!shadow-none [&_input]:!border-0 [&_input]:!outline-none [&_input]:!shadow-none [&_input]:!text-transparent [&_input]:!caret-transparent [&_input]:placeholder:!text-transparent focus-within:[&_button>div>div]:!shadow-none focus-within:[&_input]:!border-0 focus-within:[&_input]:!outline-none focus-within:[&_input]:!shadow-none";

export const PROJECT_SIDEBAR_TRANSPARENT_SELECT_CLASS_NAMES = {
    wrapper: SIDEBAR_MIRROR_SELECT_WRAPPER_CLASS,
    input: SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS,
    section: '!hidden',
    option: PROPERTY_OPTION_CLASS,
    dropdown: PROPERTY_SEARCH_CLASS,
};

export const PROJECT_SIDEBAR_MIRROR_SELECT_ROOT_CLASS = SIDEBAR_MIRROR_SELECT_ROOT_CLASS;

/** 字段行与分组标题左缘对齐，不使用 pl-3 额外缩进 */
export const PROJECT_SIDEBAR_FIELD_ROW_CLASS =
    'project-sidebar-field-row grid h-[28px] w-full grid-cols-[72px_minmax(0,1fr)] items-center gap-0 px-0';

export const PROJECT_SIDEBAR_FIELD_LABEL_CLASS =
    'project-sidebar-field-label w-[72px] shrink-0 whitespace-nowrap property-label';

/** 查看/编辑态统一 leading：无图标时不占位，避免进入编辑时文案位移 */
export function projectSidebarMirrorLeading(icon?: ReactNode) {
    if (!icon) return null;
    return <span className={SIDEBAR_FIELD_LEADING_CLASS}>{icon}</span>;
}

export function ProjectSidebarGroup({
    title,
    children,
    variant = 'detail',
}: {
    title: string;
    children: ReactNode;
    variant?: 'detail' | 'create';
}) {
    const titleClassName = variant === 'create'
        ? 'text-[13px] font-medium text-[var(--color-text-text-primary,var(--app-text))]'
        : 'text-[13px] font-medium text-[var(--app-text)]';

    return (
        <section className={`flex w-full flex-col ${variant === 'create' ? 'max-w-full items-stretch gap-2' : 'gap-2'}`}>
            <div className={titleClassName}>{title}</div>
            <div className={variant === 'create' ? 'flex w-full flex-col items-stretch gap-1' : 'flex flex-col gap-1'}>
                {children}
            </div>
        </section>
    );
}

export function ProjectSidebarFieldRow({
    label,
    children,
    multiline = false,
}: {
    label: string;
    children: ReactNode;
    multiline?: boolean;
}) {
    return (
        <div className={`${PROJECT_SIDEBAR_FIELD_ROW_CLASS} ${multiline ? '!h-auto min-h-[28px] !items-start' : ''}`}>
            <span className={`${PROJECT_SIDEBAR_FIELD_LABEL_CLASS} ${multiline ? 'flex h-[28px] items-center' : ''}`}>{label}</span>
            {children}
        </div>
    );
}
