import type { ReactNode } from 'react';

import { SectionHeaderTitle } from '@/ui/SectionHeaderTitle';
import { RequirementDetailV5Layout } from '@/views/requirement-lifecycle/RequirementDetailV5Layout';

export function TaskDetailLayout({
    header,
    children,
    sidebar,
    error,
    composer,
    composerRef,
}: {
    header: ReactNode;
    children: ReactNode;
    sidebar: ReactNode;
    error?: ReactNode;
    composer?: ReactNode;
    composerRef?: (node: HTMLDivElement | null) => void;
}) {
    return <RequirementDetailV5Layout
        propertiesStorageKey="task-properties"
        header={<><div data-detail-header="" className="mission-detail-header requirement-detail-header">{header}</div><div className="mission-detail-divider" aria-hidden />{error}</>}
        flow={null}
        details={<div className="mission-detail-sections">{children}</div>}
        sidebar={sidebar}
        sidebarLabel="任务属性"
        composerDock={<div className="detail-layout-composer mission-detail-composer" data-activity-composer-dock ref={composerRef}>{composer}</div>}
    />;
}

export function TaskDetailSection({
    title,
    actions,
    children,
    collapsed,
    onToggleCollapse,
}: {
    title: ReactNode;
    actions?: ReactNode;
    children?: ReactNode;
    collapsed?: boolean;
    onToggleCollapse?: () => void;
}) {
    return (
        <section className="mission-detail-section">
            <div className="mission-detail-section-header">
                <SectionHeaderTitle
                    title={title}
                    collapsed={collapsed}
                    onToggleCollapse={onToggleCollapse}
                />
                {actions ? <div className="mission-detail-section-actions">{actions}</div> : null}
            </div>
            {children}
        </section>
    );
}
