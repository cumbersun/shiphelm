import type { ReactNode } from 'react';
import './SectionHeaderTitle.css';

/** 折叠三角：展开朝上、折叠朝下（Figma icon_up_fill，16×16） */
export function SectionCollapseChevron({ up }: { up: boolean }) {
    return (
        <svg
            width={16}
            height={16}
            viewBox="0 0 16 16"
            fill="none"
            aria-hidden
            className={`section-header-chevron shrink-0 ${up ? 'rotate-180' : ''}`.trim()}
            xmlns="http://www.w3.org/2000/svg"
        >
            <path
                d="M7.75534 10.5853C7.87896 10.7459 8.12115 10.7459 8.24477 10.5853L11.3617 6.53628C11.518 6.3332 11.3733 6.03906 11.117 6.03906H4.88313C4.62685 6.03906 4.48208 6.3332 4.63841 6.53628L7.75534 10.5853Z"
                fill="currentColor"
            />
        </svg>
    );
}

export interface SectionHeaderTitleProps {
    title: ReactNode;
    /**
     * 传了才渲染折叠三角，并让整个标题区域（蓝条 + 文字 + 三角）成为点击热区。
     * 不传则退化成纯标题。
     */
    collapsed?: boolean;
    onToggleCollapse?: () => void;
    /** 无障碍文案里的板块名，如「描述」；不传时用 aria-expanded 兜底 */
    label?: string;
    className?: string;
    /**
     * 折叠点击热区：`row` 为蓝条 + 标题 + 三角整段可点；`title` 为仅标题文字与三角可点。
     */
    collapseHotZone?: 'row' | 'title';
}

/**
 * 详情页块级标题（需求 / BUG / 任务详情共用）。
 *
 * Figma 3443:393117：胶囊 px 12 / py 4 / radius 999，竖线 3×16（左角 3px、右角 1px），
 * 默认标题 16px 600；详情容器通过共享变量收紧为 14px / 2×12 竖线，保留标题热区。
 * 三角紧跟标题 gap 4。hover 不做底色变化。
 * 需求 / 任务 / BUG 详情竖线使用纵向品牌渐变，其他页面保留原来的纯色。
 *
 * 负 margin 是为了让胶囊的左内边距不把蓝条推离正文左边缘——热区往左扩 12px，
 * 蓝条仍与下方内容对齐。
 */
export function SectionHeaderTitle({
    title,
    collapsed,
    onToggleCollapse,
    label,
    className,
    collapseHotZone = 'row',
}: SectionHeaderTitleProps) {
    const collapsible = typeof collapsed === 'boolean' && Boolean(onToggleCollapse);
    const titleTextClass = 'section-header-text truncate text-[length:var(--section-header-font-size,16px)] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]';
    const brandBar = (
        <span
            className="section-header-marker h-[var(--section-header-marker-height,16px)] w-[var(--section-header-marker-width,3px)] shrink-0 rounded-[1px] bg-[var(--color-text-text-brand,#0068ff)]"
            aria-hidden
        />
    );
    const collapseLabel = label ? (collapsed ? `展开${label}` : `折叠${label}`) : undefined;
    const base = `-ml-3 flex min-h-[29px] min-w-0 items-center gap-[calc(11px-var(--section-header-marker-width,3px))] rounded-full bg-transparent px-3 py-1 ${className ?? ''}`.trim();

    if (!collapsible) {
        return (
            <div className={base}>
                {brandBar}
                <span className={`min-w-0 ${titleTextClass}`}>{title}</span>
            </div>
        );
    }

    if (collapseHotZone === 'title') {
        return (
            <div className={base}>
                {brandBar}
                <button
                    type="button"
                    className="inline-flex min-w-0 cursor-pointer items-center gap-1 border-0 bg-transparent p-0 text-left"
                    aria-expanded={!collapsed}
                    aria-label={collapseLabel}
                    onClick={onToggleCollapse}
                >
                    <span className={titleTextClass}>{title}</span>
                    <SectionCollapseChevron up={!collapsed} />
                </button>
            </div>
        );
    }

    return (
        <button
            type="button"
            className={`${base} cursor-pointer border-0 bg-transparent text-left`}
            aria-expanded={!collapsed}
            aria-label={collapseLabel}
            onClick={onToggleCollapse}
        >
            {brandBar}
            <span className="flex min-w-0 items-center gap-1">
                <span className={titleTextClass}>{title}</span>
                <SectionCollapseChevron up={!collapsed} />
            </span>
        </button>
    );
}
