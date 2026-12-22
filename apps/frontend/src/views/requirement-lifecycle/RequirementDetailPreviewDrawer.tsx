import { DetailPreviewNavigation } from '@/ui/DetailPreviewNavigation';
import { drawerNavigationRight } from '@/ui/useDrawerResize';
import type { AcceptanceCloseGuard } from './acceptance-report/AcceptanceReportView';
import { useCallback, useEffect, useRef, useState } from 'react';
import { usePreviewModalBlocking } from '@/components/GlobalPreviewModal/store';
import type { CSSProperties } from 'react';
import { useSearchParams } from 'react-router-dom';
import { RightDrawer } from '@/ui';
import { WINDOW_TOP_BAR_HEIGHT, isDesktopClient } from '@/components/WindowTopBar';
import type { Requirement } from '@/types/requirementWorkflow';
import { BoardPageV5 } from './BoardPageV5';
import {
    REQUIREMENT_DETAIL_PREVIEW_DRAWER_MIN_WIDTH,
    REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH,
    REQUIREMENT_DETAIL_PREVIEW_NAVIGATION_RIGHT,
    mergeRequirementDrawerShareSearchParams,
    mergeRequirementFullscreenParams,
    readRequirementFullscreen,
} from './requirementDetailPreview';

export { REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH } from './requirementDetailPreview';
export const REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID = '1221:131064';
const DEFAULT_NAVIGATION_RIGHT = `calc(${REQUIREMENT_DETAIL_PREVIEW_NAVIGATION_RIGHT} + 10px)`;

function RequirementPreviewNavigation({ previewIndex, requirementIds, onRequirementIdChange, className, style }: {
    previewIndex: number;
    requirementIds: string[];
    onRequirementIdChange?: (requirementId: string) => void;
    className?: string;
    style?: CSSProperties;
}) {
    return <DetailPreviewNavigation
        previousLabel="上一条需求" nextLabel="下一条需求"
        previousDisabled={previewIndex <= 0}
        nextDisabled={previewIndex < 0 || previewIndex >= requirementIds.length - 1}
        onPrevious={() => onRequirementIdChange?.(requirementIds[previewIndex - 1])}
        onNext={() => onRequirementIdChange?.(requirementIds[previewIndex + 1])}
        className={className}
        style={style ?? { right: DEFAULT_NAVIGATION_RIGHT }}
    />;
}

export interface RequirementDetailPreviewDrawerProps {
    open: boolean;
    requirementId?: string | null;
    onOpenChange: (open: boolean) => void;
    onClosePreview?: () => void;
    requirementIds?: string[];
    onRequirementIdChange?: (requirementId: string) => void;
    /** 仅列表人员入口传入；定位角色，不激活编辑器。 */
    initialParticipantRole?: string;
    /** 打开需求详情时选中指定流程节点，不进入任务执行视图。 */
    initialSelectedCardId?: string;
    /** 在需求任务列表定位并调用原完成确认，不进入任务执行视图。 */
    initialCompleteWorkItemId?: string;
    initialWorkItemId?: string;
    initialCommentId?: string;
    initialParentCommentId?: string;
    /** 直接打开 initialWorkItemId 时，首次退出任务详情关闭整个预览，而不是退回需求详情。 */
    closeInitialWorkItemOnExit?: boolean;
    returnInitialWorkItemToList?: boolean;
    /** 直接打开 initialWorkItemId 时，点击需求名称后同步外层为需求详情状态。 */
    onInitialWorkItemBackToRequirement?: () => void;
    width?: string;
    zIndex?: number;
    showNavigation?: boolean;
    /** 嵌套关联预览使用本地全屏态，避免修改宿主需求的 URL。 */
    syncFullscreenWithUrl?: boolean;
    navigationStyle?: CSSProperties;
    navigationClassName?: string;
    closeOnClickOutside?: boolean;
    withOverlay?: boolean;
    overlayStyle?: CSSProperties;
}

interface LinkedRequirementPreview {
    requirementId: string;
    returnRequirementId: string;
    returnCardId?: string;
}

export function RequirementDetailPreviewDrawer({
    open,
    requirementId,
    onOpenChange,
    onClosePreview,
    requirementIds = [],
    onRequirementIdChange,
    initialParticipantRole,
    initialSelectedCardId,
    initialCompleteWorkItemId,
    initialWorkItemId,
    initialCommentId,
    initialParentCommentId,
    closeInitialWorkItemOnExit = false,
    returnInitialWorkItemToList = false,
    onInitialWorkItemBackToRequirement,
    width = REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH,
    zIndex = 1000,
    showNavigation = true,
    syncFullscreenWithUrl = true,
    navigationStyle,
    navigationClassName,
    closeOnClickOutside = false,
    withOverlay = false,
    overlayStyle,
}: RequirementDetailPreviewDrawerProps) {
    // 全屏态以 URL 为唯一真源：刷新、分享链接都能直接以全屏打开
    const [searchParams, setSearchParams] = useSearchParams();
    const [localFullscreen, setLocalFullscreen] = useState(false);
    const fullscreen = syncFullscreenWithUrl ? readRequirementFullscreen(searchParams) : localFullscreen;
    const topOffset = isDesktopClient() ? WINDOW_TOP_BAR_HEIGHT : 0;
    const [createdRequirementId, setCreatedRequirementId] = useState<string | null>(null);
    const [linkedRequirementHistory, setLinkedRequirementHistory] = useState<LinkedRequirementPreview[]>([]);
    const [restoredSelection, setRestoredSelection] = useState<{ requirementId: string; cardId: string } | null>(null);
    const linkedRequirementId = linkedRequirementHistory[linkedRequirementHistory.length - 1]?.requirementId ?? null;
    const activeRequirementId = createdRequirementId ?? linkedRequirementId ?? requirementId;

    useEffect(() => {
        setCreatedRequirementId((current) => (
            current && current === requirementId ? current : null
        ));
        setLinkedRequirementHistory([]);
        setRestoredSelection(null);
    }, [requirementId]);

    const syncFullscreenQuery = useCallback((next: boolean) => {
        if (!syncFullscreenWithUrl) {
            setLocalFullscreen(next);
            return;
        }
        setSearchParams(
            (current) => mergeRequirementFullscreenParams(current, next),
            { replace: true },
        );
    }, [setSearchParams, syncFullscreenWithUrl]);

    // 抽屉关闭后清掉全屏标记，否则下次打开会意外全屏。
    // 这次写入必须连同 requirementId 一起清：它发生在消费方清 requirementId 的下一批次，
    // 拿到的仍是含 requirementId 的旧快照，只删 fullscreen 会把 requirementId 写回去，
    // 表现为「全屏点 X 后抽屉退回半屏而不是关闭」。
    useEffect(() => {
        if (open || !fullscreen) return;
        if (!syncFullscreenWithUrl) {
            setLocalFullscreen(false);
            return;
        }
        setSearchParams(
            (current) => mergeRequirementDrawerShareSearchParams(current, {
                previewRequirementId: null,
                workItemId: null,
            }),
            { replace: true },
        );
    }, [fullscreen, open, setSearchParams, syncFullscreenWithUrl]);

    const previewIndex = activeRequirementId ? requirementIds.indexOf(activeRequirementId) : -1;
    // 全屏后上下条切换悬浮按钮的定位基准（抽屉左沿）已不存在，直接隐藏
    const canNavigate = open && showNavigation && !fullscreen && previewIndex >= 0 && requirementIds.length > 1;

    const handleCopiedRequirementCreated = (createdRequirement: Requirement) => {
        setCreatedRequirementId(createdRequirement.id);
        onRequirementIdChange?.(createdRequirement.id);
    };

    // 图片/文件预览弹窗是 Portal，关它那一下会被当成「点了抽屉外面」，见 usePreviewModalBlocking
    const previewModalBlocking = usePreviewModalBlocking();

    const acceptanceCloseGuard = useRef<AcceptanceCloseGuard>(null);
    const handleOpenChange = (nextOpen: boolean) => {
        if (!nextOpen) {
            const close = () => {
                setCreatedRequirementId(null);
                setLinkedRequirementHistory([]);
                setRestoredSelection(null);
                onClosePreview?.();
                onOpenChange(false);
            };
            if (acceptanceCloseGuard.current) acceptanceCloseGuard.current(close);
            else close();
            return;
        }
        onOpenChange(nextOpen);
    };

    const handleClosePreview = () => {
        if (linkedRequirementHistory.length > 0) {
            const linkedPreview = linkedRequirementHistory[linkedRequirementHistory.length - 1];
            setRestoredSelection(linkedPreview.returnCardId ? {
                requirementId: linkedPreview.returnRequirementId,
                cardId: linkedPreview.returnCardId,
            } : null);
            setLinkedRequirementHistory((current) => current.slice(0, -1));
            return;
        }
        setCreatedRequirementId(null);
        onClosePreview?.();
        onOpenChange(false);
    };

    const handleOpenLinkedRequirement = (nextRequirementId: string, returnCardId?: string) => {
        const normalizedId = nextRequirementId.trim();
        if (!normalizedId || !activeRequirementId || normalizedId === activeRequirementId) return;
        setCreatedRequirementId(null);
        setRestoredSelection(null);
        setLinkedRequirementHistory((current) => [...current, {
            requirementId: normalizedId,
            returnRequirementId: activeRequirementId,
            returnCardId,
        }]);
    };

    return (
        <>
            <style>{`
                [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] {
                    --detail-drawer-header-height: 48px;
                    background: var(--detail-drawer-bg, var(--color-bg-primary)) !important;
                    border: 0 !important;
                    outline: 0 !important;
                    top: ${topOffset + 10}px !important;
                    right: 10px !important;
                    height: calc(100dvh - ${topOffset + 20}px) !important;
                    max-height: calc(100dvh - ${topOffset + 20}px) !important;
                    border-radius: 16px !important;
                    overflow: hidden;
                    box-shadow: -16px 0 40px var(--app-shadow-pop), -4px 0 12px var(--app-shadow-soft) !important;
                }
                .classic-dark [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] {
                    --detail-drawer-bg: color-mix(in srgb, var(--color-bg-primary) 94%, var(--color-text-text-primary));
                }
                [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-toolbar {
                    gap: 8px;
                }
                [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-header .requirement-detail-actions {
                    height: 28px;
                }
                [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-header .requirement-detail-actions button {
                    width: 32px;
                    min-width: 32px;
                    padding: 0;
                }
                [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-header :is(.requirement-detail-close, .nimbus-applications-link, .requirement-properties-toggle),
                [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .detail-load-state[data-entity='需求'] .detail-load-action {
                    width: 28px;
                    height: 28px;
                    padding: 0;
                }
                [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-header .requirement-detail-toolbar button svg,
                [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .detail-load-state[data-entity='需求'] .detail-load-action svg {
                    width: 14px;
                    height: 14px;
                }
                [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-header .nimbus-applications-link img {
                    width: 14px;
                    height: 14px;
                }
                [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-header .requirement-detail-action-separator {
                    height: 14px;
                }
                [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-actions,
                [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-close {
                    border: 0;
                    background: var(--color-cmpt-button-soft, var(--app-surface-alt));
                }
                [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-actions button {
                    border-radius: 0;
                }
                [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-action-start {
                    padding-right: 12px;
                }
                [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-action-middle {
                    min-width: 48px;
                    padding-inline: 12px;
                }
                [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-action-end {
                    padding-left: 12px;
                }
                [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-action-separator {
                    margin-inline: 0;
                }
                [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-actions button:hover,
                [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-actions button:focus-visible,
                [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-close:hover,
                [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-close:focus-visible {
                    background: var(--color-cmpt-button-soft-active, var(--app-surface-alt));
                }
                [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-header {
                    height: var(--detail-drawer-header-height);
                }
                [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-title,
                [data-node-id="${REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-title input {
                    font-size: 16px !important;
                }
            `}</style>

            <RightDrawer
                open={open}
                onOpenChange={handleOpenChange}
                width={fullscreen ? 'calc(100vw - 20px)' : width}
                minWidth={fullscreen ? '0' : `min(${REQUIREMENT_DETAIL_PREVIEW_DRAWER_MIN_WIDTH}px, calc(100vw - 20px))`}
                animateResize
                resize={{ storageKey: 'requirement-detail', minWidth: REQUIREMENT_DETAIL_PREVIEW_DRAWER_MIN_WIDTH, disabled: fullscreen }}
                navigation={canNavigate ? (drawerWidth) => (
                    <RequirementPreviewNavigation
                        previewIndex={previewIndex}
                        requirementIds={requirementIds}
                        onRequirementIdChange={onRequirementIdChange}
                        className={navigationClassName}
                        style={{ ...navigationStyle, right: drawerNavigationRight(drawerWidth) }}
                    />
                ) : undefined}
                removeScrollLock
                zIndex={zIndex}
                dataNodeId={REQUIREMENT_DETAIL_PREVIEW_DRAWER_NODE_ID}
                closeOnClickOutside={closeOnClickOutside && !previewModalBlocking}
                withOverlay={withOverlay}
                allowAgentCompanion
                overlayStyle={overlayStyle}
            >
                {activeRequirementId ? (
                    <div className="flex h-full min-h-0 min-w-0 flex-col bg-[var(--detail-drawer-bg,var(--color-bg-primary,var(--app-surface)))]">
                        <BoardPageV5
                            acceptanceCloseGuardRef={acceptanceCloseGuard}
                            key={activeRequirementId}
                            requirementId={activeRequirementId}
                            previewOpen={open}
                            embeddedPreview
                            initialParticipantRole={createdRequirementId || linkedRequirementId ? undefined : initialParticipantRole}
                            initialSelectedCardId={restoredSelection?.requirementId === activeRequirementId
                                ? restoredSelection.cardId
                                : createdRequirementId || linkedRequirementId ? undefined : initialSelectedCardId}
                            initialCompleteWorkItemId={createdRequirementId || linkedRequirementId ? undefined : initialCompleteWorkItemId}
                            initialWorkItemId={createdRequirementId || linkedRequirementId ? undefined : initialWorkItemId}
                            initialCommentId={createdRequirementId || linkedRequirementId ? undefined : initialCommentId}
                            initialParentCommentId={createdRequirementId || linkedRequirementId ? undefined : initialParentCommentId}
                            fullscreen={fullscreen}
                            onToggleFullscreen={() => syncFullscreenQuery(!fullscreen)}
                            onClosePreview={handleClosePreview}
                            returnInitialWorkItemToList={returnInitialWorkItemToList}
                            onExitInitialWorkItemPreview={closeInitialWorkItemOnExit ? handleClosePreview : undefined}
                            onBackInitialWorkItemToRequirement={onInitialWorkItemBackToRequirement}
                            onCopiedRequirementCreated={handleCopiedRequirementCreated}
                            onOpenRequirementPreview={handleOpenLinkedRequirement}
                        />
                    </div>
                ) : null}
            </RightDrawer>
        </>
    );
}
