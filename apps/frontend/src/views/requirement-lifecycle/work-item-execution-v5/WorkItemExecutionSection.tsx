import type { ReactNode } from 'react';
import { SectionHeaderTitle } from '@/ui';
import { CollapsibleSectionBody } from '@/ui/CollapsibleSectionBody';

/** 执行页板块标题区（与需求详情共用 SectionHeaderTitle，保证块级标题一处改处处生效） */
export function WorkItemExecutionSection({
    title,
    actions,
    children,
    collapsed,
    onToggleCollapse,
    collapseLabel,
    contentGapClassName = 'gap-4',
}: {
    title: ReactNode;
    actions?: ReactNode;
    children?: ReactNode;
    /** 传了才渲染折叠三角，点击热区是整个标题区域（不再是右侧独立按钮） */
    collapsed?: boolean;
    onToggleCollapse?: () => void;
    /** 无障碍文案里的板块名，如「描述」 */
    collapseLabel?: string;
    /** 标题行与内容之间的间距，与需求详情的 RequirementDetailV5Section 同名同默认 */
    contentGapClassName?: string;
}) {
    return (
        <section className={`flex w-full flex-col ${typeof collapsed === 'boolean' ? 'requirement-collapsible-section' : contentGapClassName}`}>
            <div className="requirement-section-header flex h-8 items-center justify-between gap-4">
                <SectionHeaderTitle
                    title={title}
                    collapsed={collapsed}
                    onToggleCollapse={onToggleCollapse}
                    label={collapseLabel}
                />
                {actions ? <div className="flex shrink-0 items-center gap-2">{actions}</div> : null}
            </div>
            {typeof collapsed === 'boolean' ? (
                <CollapsibleSectionBody collapsed={collapsed} gapClassName={contentGapClassName === 'gap-2' ? 'pt-2' : 'pt-4'}>{children}</CollapsibleSectionBody>
            ) : children}
        </section>
    );
}
