import { useState, type MouseEvent as ReactMouseEvent } from 'react';
import { useParams, useSearchParams } from 'react-router-dom';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { CreateButton, PageHeader, RightDrawer } from '@/ui';
import managementStyles from '../RequirementManagementPage.module.css';
import { FeedbackList } from './FeedbackList';
import { FeedbackDetailPanel } from './FeedbackDetailPanel';
import { FeedbackCreatePanel } from './FeedbackCreatePanel';
import { REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH, REQUIREMENT_DETAIL_PREVIEW_DRAWER_MIN_WIDTH } from '@/views/requirement-lifecycle/requirementDetailPreview';
import styles from './FeedbackDetail.module.css';
import { isBlankAreaClick } from '@/utils/blankAreaClick';

export function FeedbackCenterPage() {
    const user = useCurrentUserStore((state) => state.user);
    const [params, setParams] = useSearchParams();
    const { id } = useParams();
    const [refreshKey, setRefreshKey] = useState(0);
    const [creating, setCreating] = useState(false);
    const selected = id ?? params.get('feedbackId');
    const fullscreen = params.get('feedbackFullscreen') === '1';
    const close = () => setParams((current) => { const next = new URLSearchParams(current); next.delete('feedbackId'); next.delete('feedbackFullscreen'); return next; });
    const toggleFullscreen = () => setParams((current) => { const next = new URLSearchParams(current); if (next.get('feedbackFullscreen') === '1') next.delete('feedbackFullscreen'); else next.set('feedbackFullscreen', '1'); return next; }, { replace: true });
    const handlePageClick = (event: ReactMouseEvent<HTMLDivElement>) => {
        if (!selected || creating || !isBlankAreaClick(event)) return;
        // DataTable 行与表头继续执行原来的切换/排序，不作为关闭热区。
        if ((event.target as Element).closest('[data-row-id], thead')) return;
        close();
    };
    if (id && user?.userId) return <FeedbackDetailPanel id={id} currentUserId={user.userId} />;
    return <div className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${managementStyles.page}`} onClick={handlePageClick}>
        <div className={managementStyles.surface}>
            <PageHeader title="反馈中心" variant="management" showIcon={false} className={managementStyles.header} />
            <div className={`flex min-h-0 min-w-0 flex-1 ${managementStyles.body} [--project-space-content-bg:var(--requirement-content-bg)]`}>
                <FeedbackList
                    spaceId={params.get('spaceId')}
                    currentUserId={user?.userId}
                    currentUserName={user?.username}
                    refreshKey={refreshKey}
                    primaryAction={(
                        <CreateButton className="self-center shrink-0" iconSize={14} size="xs" h={32} px={12} radius={99} disabled={!user?.userId} onClick={() => setCreating(true)}>
                            新建反馈
                        </CreateButton>
                    )}
                    onOpen={(feedbackId) => { const next = new URLSearchParams(params); next.set('feedbackId', feedbackId); setParams(next); }}
                />
            </div>
        </div>
        <RightDrawer
            open={Boolean(selected && user?.userId)}
            onOpenChange={(open) => { if (!open) close(); }}
            width={fullscreen ? 'calc(100vw - 20px)' : REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH}
            minWidth={fullscreen ? '0' : `min(${REQUIREMENT_DETAIL_PREVIEW_DRAWER_MIN_WIDTH}px, calc(100vw - 20px))`}
            animateResize
            resize={{ storageKey: 'feedback-detail', minWidth: REQUIREMENT_DETAIL_PREVIEW_DRAWER_MIN_WIDTH, disabled: fullscreen }}
            className={styles.drawer}
            dataNodeId="feedback-detail-drawer"
            withOverlay={false}
            closeOnClickOutside={false}
            removeScrollLock
        >
            {selected && user?.userId ? <FeedbackDetailPanel key={`${user.userId}:${selected}`} id={selected} currentUserId={user.userId} onClose={close} fullscreen={fullscreen} onToggleFullscreen={toggleFullscreen} onChanged={() => setRefreshKey((value) => value + 1)} /> : null}
        </RightDrawer>
        <RightDrawer open={creating} onOpenChange={setCreating} width="min(1248px, calc(100vw - 48px))" closeOnClickOutside={false} dataNodeId="feedback-create-drawer">{creating && user?.userId ? <FeedbackCreatePanel spaceId={params.get('spaceId')} currentUserId={user.userId} onClose={() => setCreating(false)} onCreated={(detail) => { setCreating(false); const next = new URLSearchParams(params); next.set('feedbackId', detail.id); next.set('spaceId', detail.spaceId); setParams(next); setRefreshKey((value) => value + 1); }} /> : null}</RightDrawer>
    </div>;
}
