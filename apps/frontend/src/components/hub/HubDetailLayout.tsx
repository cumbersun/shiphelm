import type { ReactNode } from 'react';
import { Avatar } from '@gate/gate-ui';
import { SectionHeaderTitle } from '@/ui';
import { DetailHeaderActions, type DetailHeaderActionsProps } from '@/ui/DetailHeaderActions';
import { ManagementTabs, type ManagementTabItem } from '@/components/advanced-entity/ManagementTabs';
import { PROPERTY_VALUE_TEXT_CLASS } from '@/ui/propertyPresentation';
import { SidebarSection } from '@/views/project-space/detail-sidebar';
import './hubDetail.css';

/**
 * AgentHub / SkillHub 详情外壳，对齐需求详情：40px Header + 通用操作、
 * 正文按 detailLayout 基线留白、板块标题 2×12 竖线、右侧 284px 属性栏。
 * 字段、操作权限与保存逻辑仍由各 Hub 页面负责。
 */
export function HubDetailFrame({ children, nodeId }: { children: ReactNode; nodeId?: string }) {
    return <div className="hub-detail detail-layout" data-node-id={nodeId}>{children}</div>;
}

export function HubDetailHeader({ title, meta, tools, actions }: {
    title: string;
    /** 标题右侧的版本、分类、级别等标签。 */
    meta?: ReactNode;
    /** 通用操作左侧的业务操作，如「在任务中使用」、收藏。 */
    tools?: ReactNode;
    actions: DetailHeaderActionsProps;
}) {
    return (
        <div data-detail-header="" className="hub-detail-header">
            <div className="flex min-w-0 flex-1 items-center gap-[6px]">
                <h2 className="detail-header-title hub-detail-title" title={title}>{title}</h2>
                {meta}
            </div>
            {tools ? <div className="detail-header-toolbar flex shrink-0 items-center">{tools}</div> : null}
            <DetailHeaderActions {...actions} />
        </div>
    );
}

export function HubDetailColumns({ tabs, children, properties, propertiesLabel }: {
    tabs?: { items: ManagementTabItem[]; value: string; onChange: (value: string) => void };
    children: ReactNode;
    properties: ReactNode;
    propertiesLabel: string;
}) {
    return (
        <div className="hub-detail-columns">
            {/* Tab 放在滚动区外：正文滚动时不会从 Tab 上方的留白里透出来。 */}
            <div className="hub-detail-main-column">
                {tabs ? (
                    <div className="detail-layout-main hub-detail-tabs">
                        <ManagementTabs items={tabs.items} value={tabs.value} onChange={tabs.onChange} />
                    </div>
                ) : null}
                <main className="detail-layout-main hub-detail-main">
                    <div className="hub-detail-content" role={tabs ? 'tabpanel' : undefined} aria-label={tabs?.items.find((item) => item.value === tabs.value)?.label}>
                        {children}
                    </div>
                </main>
            </div>
            <aside aria-label={propertiesLabel} className="hub-detail-properties">{properties}</aside>
        </div>
    );
}

/** 正文板块：标题与需求详情板块一致，正文缩进到标题文字基线。 */
export function HubDetailSection({ title, action, children }: { title: string; action?: ReactNode; children: ReactNode }) {
    return (
        <section className="requirement-collapsible-section flex min-w-0 flex-col">
            <div className="requirement-section-header flex h-8 items-center justify-between gap-4">
                <SectionHeaderTitle title={title} />
                {action}
            </div>
            <div className="pt-3">{children}</div>
        </section>
    );
}

export { SidebarSection as HubDetailPropertyGroup };

export type HubDetailMenuItem = NonNullable<DetailHeaderActionsProps['more']>['items'][number];

/** 属性行：72px 标签列 + 28px 行高，与需求详情属性栏一致。 */
export function HubDetailPropertyRow({ label, children }: { label: string; children: ReactNode }) {
    return (
        <div className="flex min-h-[28px] min-w-0 items-center">
            <span className="w-[72px] shrink-0 property-label">{label}</span>
            <div className={`flex min-w-0 flex-1 items-center px-2 ${PROPERTY_VALUE_TEXT_CLASS}`}>{children}</div>
        </div>
    );
}

export function HubDetailPerson({ name, avatarUrl }: { name?: string; avatarUrl?: string | null }) {
    const display = name?.trim() || '';
    if (!display) return <span className="text-[var(--color-text-text-tertiary)]">未设置</span>;
    return (
        <span className="flex min-w-0 items-center gap-1" title={display}>
            <Avatar size={16} src={avatarUrl || null} name={display} className="shrink-0 !text-[8px]" />
            <span className="min-w-0 truncate">{display}</span>
        </span>
    );
}

/** 顶部「在任务中使用」等文字工具按钮：24px 高胶囊，与 Header 其他操作按钮同高。 */
export const HUB_DETAIL_TOOL_BUTTON_CLASS = 'hub-detail-tool-button';
