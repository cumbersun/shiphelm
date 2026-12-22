import type { CSSProperties, ReactNode } from 'react';
import { PanelResizeHandle, usePanelLayout } from '@/components/execution-workspace/PanelLayout';

/** Use the execution workspace's width budget and resize interactions. */
export function WorkflowEditorLayout({ children, loading = false }: { children: ReactNode; loading?: boolean }) {
    const layout = usePanelLayout(true, true, { compactAt: 900, leftDefault: 248, leftMin: 200, rightMin: 320, rightRatio: 0.32 });
    return <section ref={layout.ref} className="workflow-editor-body" data-compact={layout.compact || undefined}
        role={loading ? 'status' : undefined} aria-label={loading ? '正在加载 Workflow 配置' : '配置面板'} aria-busy={loading || undefined}
        style={{ '--workflow-palette-width': `${layout.left}px`, '--workflow-inspector-width': `${layout.right}px` } as CSSProperties}>
        {children}
        {!loading && !layout.compact && <>
            <div className="workflow-editor-resize workflow-editor-resize-left">
                <PanelResizeHandle label="调整节点面板宽度" edge="end" width={layout.left} min={layout.leftMin} max={layout.leftMax} onChange={layout.setLeft} />
            </div>
            <div className="workflow-editor-resize workflow-editor-resize-right">
                <PanelResizeHandle label="调整配置面板宽度" edge="start" width={layout.right} min={layout.rightMin} max={layout.rightMax} onChange={layout.setRight} />
            </div>
        </>}
    </section>;
}
