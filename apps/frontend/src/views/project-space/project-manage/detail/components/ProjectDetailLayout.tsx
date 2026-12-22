import { createContext, useContext, type CSSProperties, type ReactNode, type RefObject } from 'react';
import { DetailPropertiesToggle, useDetailPropertiesPanel } from '@/ui/DetailPropertiesToggle';
import { useDetailPropertiesResize } from '@/ui/useDetailPropertiesResize';
import '../ProjectDetailDrawer.css';

type DetailDismissEvent = { type: string; target: EventTarget | null; defaultPrevented: boolean };

/** Antd listens on window: a dismissed portal can be detached before that listener runs. */
export function shouldDismissProjectDetail(event?: DetailDismissEvent) {
    return !event || event.type !== 'keydown' || (!event.defaultPrevented
        && event.target instanceof Element && Boolean(event.target.closest('.project-detail-drawer')));
}

const PropertiesContext = createContext<{
    id: string; open: boolean; toggle: () => void; trigger: RefObject<HTMLButtonElement>;
} | null>(null);

export function ProjectPropertiesToggle() {
    const state = useContext(PropertiesContext);
    if (!state) return null;
    return <DetailPropertiesToggle panel={state} className="project-properties-toggle" />;
}

/** Keep the active tab mounted while the narrow-layout property panel opens. */
export function ProjectDetailLayout({ header, navigation, children, sidebar, activity = false }: {
    header: ReactNode; navigation: ReactNode; children: ReactNode; sidebar: ReactNode; activity?: boolean;
}) {
    const panel = useDetailPropertiesPanel();
    const { id, open, narrow, close } = panel;
    const resize = useDetailPropertiesResize('project-properties', open, narrow);
    return <PropertiesContext.Provider value={panel}>
        <div ref={panel.surface} style={{ '--detail-properties-width': resize.width } as CSSProperties} data-properties-open={open} data-properties-narrow={narrow} className="detail-layout project-detail-surface relative flex min-h-0 min-w-0 flex-1 flex-col" onKeyDown={event => {
            if (event.key !== 'Escape' || event.defaultPrevented || !narrow || !open
                || !event.currentTarget.contains(event.target as Node)) return;
            event.preventDefault();
            event.stopPropagation();
            close();
        }}>
            {header}
            <div ref={resize.bodyRef} className="project-detail-body relative flex min-h-0 min-w-0 flex-1 overflow-hidden">
                <main className="flex min-h-0 min-w-0 flex-1 flex-col">
                    <nav className="project-detail-navigation flex h-[42px] shrink-0 items-end px-10" aria-label="项目详情导航">{navigation}</nav>
                    <div className={`detail-layout-main project-detail-main min-h-0 min-w-0 flex-1 overflow-x-hidden px-10 py-6 [scrollbar-gutter:stable] ${activity ? 'overflow-y-hidden' : 'overflow-y-auto'}`}>
                        {children}
                    </div>
                </main>
                <aside ref={resize.propertiesRef} id={id} data-open={open} data-project-detail-sidebar
                    className="project-detail-properties box-border h-full min-h-0 w-[284px] shrink-0 overflow-x-hidden overflow-y-auto border-y-0 border-r-0 border-l border-solid border-[var(--color-line-border-subtle,var(--app-border))] px-4 py-4 [scrollbar-gutter:stable]">
                    {sidebar}
                </aside>
                {resize.handle}
                {narrow && open && <button type="button" className="project-properties-backdrop" aria-label="收起属性" onClick={close} />}
            </div>
        </div>
    </PropertiesContext.Provider>;
}
