import { createContext, useContext, type CSSProperties, type ReactNode, type RefObject } from 'react';
import { DetailPropertiesToggle, useDetailPropertiesPanel } from '@/ui/DetailPropertiesToggle';
import { useDetailPropertiesResize } from '@/ui/useDetailPropertiesResize';
import { SectionHeaderTitle } from '@/ui/SectionHeaderTitle';
import './RequirementDetailV5Layout.css';

const PropertiesContext = createContext<{
    id: string; open: boolean; reveal: () => void; toggle: () => void; trigger: RefObject<HTMLButtonElement>;
} | null>(null);

// Used only by explicit navigation targets; ordinary detail entry keeps its current behavior.
export function useRevealRequirementProperties() {
    return useContext(PropertiesContext)?.reveal;
}

export function RequirementPropertiesToggle() {
    const state = useContext(PropertiesContext);
    if (!state) return null;
    return <DetailPropertiesToggle panel={state} className="requirement-properties-toggle" />;
}

interface RequirementDetailV5LayoutProps {
    header: ReactNode;
    flow: ReactNode;
    taskPanel?: ReactNode;
    details?: ReactNode;
    sidebar: ReactNode;
    sidebarLabel?: string;
    propertiesStorageKey?: string;
    /** Pinned below the scrolling main column; does not cover the right sidebar. */
    composerDock?: ReactNode;
}

export function RequirementDetailV5Layout({
    header,
    flow,
    taskPanel,
    details,
    sidebar,
    sidebarLabel = '需求属性',
    propertiesStorageKey = 'requirement-properties',
    composerDock,
}: RequirementDetailV5LayoutProps) {
    const panel = useDetailPropertiesPanel();
    const { id, open: propertiesOpen, narrow, close: closeProperties } = panel;
    const resize = useDetailPropertiesResize(propertiesStorageKey, propertiesOpen, narrow);
    const { bodyRef, propertiesRef } = resize;

    return (
        <PropertiesContext.Provider value={panel}>
        <div ref={panel.surface} style={{ '--requirement-properties-width': resize.width } as CSSProperties} data-properties-open={propertiesOpen} data-properties-narrow={narrow} className="detail-layout requirement-detail-surface relative flex min-h-0 min-w-0 flex-1 flex-col bg-[var(--detail-drawer-bg,var(--color-bg-primary,var(--app-surface)))]" onKeyDown={event => {
            if (event.key !== 'Escape' || event.defaultPrevented || !narrow || !propertiesOpen
                || !event.currentTarget.contains(event.target as Node)) return;
            event.preventDefault();
            event.stopPropagation();
            closeProperties();
        }}>
            <div className="flex min-h-0 min-w-0 flex-1 flex-col">
                <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden bg-[var(--detail-drawer-bg,var(--color-bg-primary,var(--app-surface)))]">
                    {header}
                    <div ref={bodyRef} className="requirement-detail-body relative flex min-h-0 min-w-0 flex-1 overflow-hidden">
                        <div className="flex min-h-0 min-w-0 flex-1 flex-col">
                            <main className="detail-layout-main min-h-0 min-w-0 flex-1 overflow-x-hidden overflow-y-auto [scrollbar-gutter:stable]">
                                <div className="flex w-full min-w-0 flex-col gap-6 pb-6">
                                    {flow}
                                    {/* 左侧主体的横向内边距由 main 统一提供，左右保持一致 */}
                                    {taskPanel ? <div>{taskPanel}</div> : null}
                                    {details ? <div>{details}</div> : null}
                                </div>
                            </main>
                            {composerDock}
                        </div>
                        <aside ref={propertiesRef} id={id} data-open={propertiesOpen} aria-label={sidebarLabel}
                            className={`requirement-detail-properties box-border min-h-0 overflow-x-hidden overflow-y-auto border-y-0 border-r-0 border-l border-solid border-[var(--color-line-border-subtle,var(--app-border))] px-4 py-4 [scrollbar-gutter:stable] shrink-0`}
                        >
                            {sidebar}
                        </aside>
                        {resize.handle}
                        {narrow && propertiesOpen && <button type="button" className="requirement-properties-backdrop" aria-label="收起属性" onClick={closeProperties} />}
                    </div>
                </div>
            </div>
        </div>
        </PropertiesContext.Provider>
    );
}

interface RequirementDetailV5SectionProps {
    title: ReactNode;
    actions?: ReactNode;
    children?: ReactNode;
    dataNodeId?: string;
    contentGapClassName?: string;
    /** 传了才渲染折叠三角，点击热区是整个标题区域（不再是右侧独立按钮） */
    collapsed?: boolean;
    onToggleCollapse?: () => void;
    /** 无障碍文案里的板块名，如「描述」 */
    collapseLabel?: string;
}

export function RequirementDetailV5Section({
    title,
    actions,
    children,
    dataNodeId,
    contentGapClassName = 'gap-4',
    collapsed,
    onToggleCollapse,
    collapseLabel,
}: RequirementDetailV5SectionProps) {
    return (
        <section className={`flex w-full flex-col ${typeof collapsed === 'boolean' ? 'requirement-collapsible-section' : contentGapClassName}`} data-node-id={dataNodeId}>
            <div className="requirement-section-header flex h-8 items-center justify-between gap-4">
                <SectionHeaderTitle
                    title={title}
                    collapsed={collapsed}
                    onToggleCollapse={onToggleCollapse}
                    label={collapseLabel}
                />
                {actions ? <div className="flex shrink-0 items-center gap-2">{actions}</div> : null}
            </div>
            {children}
        </section>
    );
}
