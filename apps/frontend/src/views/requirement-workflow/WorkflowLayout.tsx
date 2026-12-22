import { createContext, useContext, useRef, type CSSProperties, type ReactNode, type RefObject } from 'react';
import { PanelFrame, PanelLayoutControls, PanelResizeHandle, conversationPanelWidths, useConversationPanelLayout } from '@/components/execution-workspace/PanelLayout';

const options = { leftDefault: 230, leftMin: 180, rightMin: 300, rightRatio: 0.36 };
export function workflowWidths(available: number, leftPreference?: number, rightPreference?: number) {
    return conversationPanelWidths(available, true, true, leftPreference, rightPreference, options);
}
type Layout = ReturnType<typeof useConversationPanelLayout> & {
    leftOpen: boolean; rightOpen: boolean; toggleLeft: () => void; toggleRight: () => void; closeRight: () => void;
    rightToggle: RefObject<HTMLButtonElement>;
};
const LayoutContext = createContext<Layout | null>(null);

export function WorkflowLayout({ children, controlsTarget }: { children: ReactNode; controlsTarget?: HTMLElement | null }) {
    const rightToggle = useRef<HTMLButtonElement>(null);
    const sizing = useConversationPanelLayout(true, true, options);
    const { leftOpen, rightOpen, setLeftOpen, setRightOpen } = sizing;
    const layout = { ...sizing, leftOpen, rightOpen, rightToggle, toggleLeft: () => setLeftOpen(!leftOpen), toggleRight: () => setRightOpen(!rightOpen), closeRight: () => setRightOpen(false) };
    return <LayoutContext.Provider value={layout}>
        <PanelFrame ref={sizing.ref} compact={layout.compact} bottom={layout.bottom} className="wf-workspace wf-manual-workspace"
            style={{ '--wf-sidebar-width': `${layout.left}px`, '--wf-result-width': `${layout.right}px` } as CSSProperties}>
            <PanelLayoutControls target={controlsTarget} left={{ label: 'Workflow 步骤', open: leftOpen, onToggle: layout.toggleLeft }}
                right={{ label: 'Workflow 产物面板', open: rightOpen, onToggle: layout.toggleRight, buttonRef: rightToggle }} />
            {children}
        </PanelFrame>
    </LayoutContext.Provider>;
}

export function WorkflowSidebar({ children }: { children: ReactNode }) {
    const layout = useContext(LayoutContext);
    return <aside className="wf-sidebar wf-runtime-sidebar" hidden={layout ? !layout.leftOpen : undefined} data-bottom-panel={layout?.bottom === 'left' || undefined} aria-label="Workflow 步骤面板">
        <WorkflowResizeHandle side="left" />{children}
    </aside>;
}

export function WorkflowResultPanel({ children, label }: { children: ReactNode; label: string }) {
    const layout = useContext(LayoutContext);
    const panelRef = useRef<HTMLElement>(null);
    return <section ref={panelRef} className="wf-result wf-manual-form" hidden={layout ? !layout.rightOpen : undefined}
        data-bottom-panel={layout?.bottom === 'right' || undefined} aria-label={label} onKeyDown={event => {
            if (layout?.bottom === 'right' && event.key === 'Escape' && !event.defaultPrevented) { event.stopPropagation(); layout.closeRight(); layout.rightToggle.current?.focus(); }
        }}>
        <WorkflowResizeHandle side="right" />
        {children}
    </section>;
}

export function WorkflowResizeHandle({ side }: { side: 'left' | 'right' }) {
    const layout = useContext(LayoutContext);
    if (!layout || layout.bottom === side) return null;
    return side === 'left'
        ? <PanelResizeHandle label="调整 Workflow 步骤宽度" edge="end" width={layout.left} min={layout.leftMin} max={layout.leftMax} onChange={layout.setLeft} />
        : <PanelResizeHandle label="调整 Workflow 产物面板宽度" edge="start" width={layout.right} min={layout.rightMin} max={layout.rightMax} onChange={layout.setRight} />;
}
