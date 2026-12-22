import { createContext, useContext, type CSSProperties, type ReactNode, type RefObject } from 'react';
import { Tooltip } from '@gate/gate-ui';
import { DetailPropertiesToggle, useDetailPropertiesPanel } from '@/ui/DetailPropertiesToggle';
import { DetailDrawerSkeleton } from '@/ui/DetailDrawerSkeleton';
import { EmptyState } from '@/ui/EmptyState';
import { useDetailPropertiesResize } from '@/ui/useDetailPropertiesResize';
import './BugDetailSurface.css';

const PropertiesContext = createContext<{
    propertiesRef: RefObject<HTMLElement>;
    id: string;
    open: boolean;
    toggle: () => void;
    close: () => void;
    trigger: RefObject<HTMLButtonElement>;
} | null>(null);

export function useBugProperties() {
    const context = useContext(PropertiesContext);
    if (!context) throw new Error('BUG properties must be inside BugDetailSurface');
    return context;
}

export function BugDetailSurface({ header, children, embeddedPreview = true }: { header: ReactNode; children: ReactNode; embeddedPreview?: boolean }) {
    const panel = useDetailPropertiesPanel();
    const { open, narrow, close } = panel;
    const resize = useDetailPropertiesResize('bug-properties', open, narrow);
    return <PropertiesContext.Provider value={{ ...panel, propertiesRef: resize.propertiesRef }}>
        <div ref={panel.surface} style={{ '--detail-properties-width': resize.width } as CSSProperties} data-properties-open={open} data-properties-narrow={narrow} className="detail-layout bug-detail-surface" data-embedded={embeddedPreview} onKeyDown={event => {
            // Editors and portaled child dialogs own their Escape key.
            if (event.key !== 'Escape' || event.defaultPrevented || !narrow || !open
                || !event.currentTarget.contains(event.target as Node)) return;
            event.preventDefault();
            event.stopPropagation();
            close();
        }}>
            {header}
            <div ref={resize.bodyRef} className="bug-detail-body">
                {children}
                {resize.handle}
                {narrow && open && <button type="button" className="bug-detail-properties-backdrop" aria-label="收起属性" onClick={close} />}
            </div>
        </div>
    </PropertiesContext.Provider>;
}

export function BugPropertiesToggle() {
    return <DetailPropertiesToggle panel={useBugProperties()} className="bug-detail-icon-button bug-detail-properties-toggle" />;
}

export function BugDetailCloseButton({ onClose }: { onClose: () => void }) {
    return <Tooltip label="关闭 BUG 详情" position="bottom">
        <button type="button" className="bug-detail-icon-button bug-detail-close" aria-label="关闭 BUG 详情" onClick={onClose}>
            <svg width="16" height="16" viewBox="0 0 20 20" fill="none" aria-hidden focusable="false">
                <path d="M10.0058 8.94238L15.6593 3.2889L16.7205 4.3501L11.067 10.0036L16.7205 15.6571L15.6593 16.7183L10.0058 11.0648L4.3466 16.724L3.2854 15.6636L8.94458 10.0036L3.2854 4.3444L4.3466 3.2832L10.0058 8.94238Z" fill="currentColor" />
            </svg>
        </button>
    </Tooltip>;
}

export function BugDetailState({ loading = false, notFound = false, retrying = false, onClose, onRetry }: {
    loading?: boolean; notFound?: boolean; retrying?: boolean; onClose: () => void; onRetry: () => void;
}) {
    return <BugDetailSurface header={<div data-detail-header="" className="bug-detail-header">
        <span className="min-w-0 flex-1 truncate text-[14px] font-semibold">BUG 详情</span>
        <BugDetailCloseButton onClose={onClose} />
    </div>}>
        {loading ? <div className="bug-detail-loading" role="status" aria-label="正在加载 BUG 详情" aria-busy="true">
            <DetailDrawerSkeleton withHeader={false} />
        </div> : <div className="bug-detail-error" role="status">
            <EmptyState label={notFound ? 'BUG 不存在或已删除' : 'BUG 详情加载失败，请重试'} />
            {!notFound && <button type="button" className="bug-detail-retry" disabled={retrying} onClick={onRetry}>
                {retrying ? '重试中…' : '重试'}
            </button>}
        </div>}
    </BugDetailSurface>;
}
