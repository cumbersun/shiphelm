import { DetailPreviewNavigation } from '@/ui/DetailPreviewNavigation';
import { drawerNavigationRight } from '@/ui/useDrawerResize';
import { useCallback, useContext, useEffect, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import type { CSSProperties } from 'react';
import { BugPreviewScope } from './BugPreviewScope';
import { usePreviewModalBlocking } from '@/components/GlobalPreviewModal/store';
import { RightDrawer } from '@/ui';
import { WINDOW_TOP_BAR_HEIGHT, isDesktopClient } from '@/components/WindowTopBar';
import { ProjectSpaceBugDetailPage } from './ProjectSpaceBugDetailPage';
import {
    BUG_DETAIL_DRAWER_WIDTH,
    mergeBugDetailFullscreenParams,
    mergeBugDrawerCloseSearchParams,
    readBugDetailFullscreen,
} from './bugDetailPreview';

const BUG_DETAIL_PREVIEW_DRAWER_NODE_ID = 'bug-detail-preview-drawer';
const BUG_DETAIL_NAVIGATION_RIGHT = 'min(max(976px, calc(65vw + 16px)), calc(100vw - 32px))';

function BugDetailNavigation({ bugId, bugIds, onBugIdChange, className, style }: {
    bugId: string;
    bugIds: string[];
    onBugIdChange?: (bugId: string) => void;
    className?: string;
    style?: CSSProperties;
}) {
    const currentIndex = bugIds.indexOf(bugId);
    return <DetailPreviewNavigation
        previousLabel="上一条BUG" nextLabel="下一条BUG"
        previousDisabled={currentIndex <= 0}
        nextDisabled={currentIndex < 0 || currentIndex >= bugIds.length - 1}
        onPrevious={() => onBugIdChange?.(bugIds[currentIndex - 1])}
        onNext={() => onBugIdChange?.(bugIds[currentIndex + 1])}
        className={className}
        style={{ right: BUG_DETAIL_NAVIGATION_RIGHT, ...style }}
    />;
}

export interface BugDetailPreviewDrawerProps {
    open: boolean;
    bugId?: string | null;
    initialCommentId?: string;
    initialParentCommentId?: string;
    spaceId?: string;
    onOpenChange: (open: boolean) => void;
    onOpenFullPage?: () => void;
    bugIds?: string[];
    onBugIdChange?: (bugId: string) => void;
    showNavigation?: boolean;
    navigationStyle?: CSSProperties;
    navigationClassName?: string;
    width?: string;
    zIndex?: number;
    withOverlay?: boolean;
    overlayStyle?: CSSProperties;
    closeOnClickOutside?: boolean;
    removeScrollLock?: boolean;
}

export function BugDetailPreviewDrawer({
    open,
    bugId,
    initialCommentId,
    initialParentCommentId,
    spaceId,
    onOpenChange,
    onOpenFullPage,
    bugIds = [],
    onBugIdChange,
    showNavigation = true,
    navigationStyle,
    navigationClassName,
    width = BUG_DETAIL_DRAWER_WIDTH,
    zIndex: providedZIndex,
    withOverlay = false,
    overlayStyle,
    closeOnClickOutside = false,
    removeScrollLock = false,
}: BugDetailPreviewDrawerProps) {
    // 全屏态以 URL 为唯一真源：刷新、分享链接都能直接以全屏打开
    const [searchParams, setSearchParams] = useSearchParams();
    const scope = useContext(BugPreviewScope);
    const zIndex = providedZIndex ?? (scope === null ? 1002 : scope + 2);
    const [localFullscreen, setLocalFullscreen] = useState(false);
    const fullscreen = scope === null ? readBugDetailFullscreen(searchParams) : localFullscreen;
    const topOffset = isDesktopClient() ? WINDOW_TOP_BAR_HEIGHT : 0;
    const previewModalBlocking = usePreviewModalBlocking();

    const syncFullscreenQuery = useCallback((next: boolean) => {
        if (scope !== null) {
            setLocalFullscreen(next);
            return;
        }
        setSearchParams(
            (current) => mergeBugDetailFullscreenParams(current, next),
            { replace: true },
        );
    }, [scope, setSearchParams]);

    // 抽屉关闭后清掉全屏标记，否则下次打开会意外全屏；
    // 同一次写入连带清掉 bugId，避免旧快照把它写回去导致抽屉退回半屏。
    useEffect(() => {
        if (open || !fullscreen) return;
        if (scope !== null) {
            setLocalFullscreen(false);
            return;
        }
        setSearchParams(mergeBugDrawerCloseSearchParams, { replace: true });
    }, [fullscreen, open, scope, setSearchParams]);

    // 全屏后上下条切换悬浮按钮的定位基准（抽屉左沿）已不存在，直接隐藏
    const canNavigate = open && showNavigation && !fullscreen && Boolean(bugId) && bugIds.length > 1;
    return (
        <>
            <style>{`
                [data-node-id="${BUG_DETAIL_PREVIEW_DRAWER_NODE_ID}"] {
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
                .classic-dark [data-node-id="${BUG_DETAIL_PREVIEW_DRAWER_NODE_ID}"] {
                    --detail-drawer-bg: color-mix(in srgb, var(--color-bg-primary) 94%, var(--color-text-text-primary));
                }
                [data-node-id="${BUG_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .bug-detail-header {
                    height: var(--detail-drawer-header-height);
                }
                [data-node-id="${BUG_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-actions,
                [data-node-id="${BUG_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-close {
                    border: 0;
                    background: var(--color-cmpt-button-soft, var(--app-surface-alt));
                }
                [data-node-id="${BUG_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-actions button {
                    border-radius: 0;
                }
                [data-node-id="${BUG_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-actions button:hover,
                [data-node-id="${BUG_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-actions button:focus-visible,
                [data-node-id="${BUG_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-close:hover,
                [data-node-id="${BUG_DETAIL_PREVIEW_DRAWER_NODE_ID}"] .requirement-detail-close:focus-visible {
                    background: var(--color-cmpt-button-soft-active, var(--app-surface-alt));
                }
            `}</style>
            <RightDrawer
                dataNodeId={BUG_DETAIL_PREVIEW_DRAWER_NODE_ID}
                open={open}
                onOpenChange={onOpenChange}
                width={fullscreen ? 'calc(100vw - 20px)' : width}
                animateResize
                resize={{ storageKey: 'bug-detail', minWidth: 960, disabled: fullscreen }}
                navigation={canNavigate && bugId ? (drawerWidth) => (
                    <BugDetailNavigation
                        bugId={bugId}
                        bugIds={bugIds}
                        onBugIdChange={onBugIdChange}
                        className={navigationClassName}
                        style={{ top: topOffset + 76, zIndex: zIndex + 1, ...navigationStyle, right: drawerNavigationRight(drawerWidth) }}
                    />
                ) : undefined}
                zIndex={zIndex}
                withOverlay={withOverlay}
                allowAgentCompanion
                overlayStyle={overlayStyle}
                closeOnClickOutside={closeOnClickOutside && !previewModalBlocking}
                closeOnEscape={!previewModalBlocking}
                removeScrollLock={removeScrollLock}
            >
                {({ close }) => bugId ? (
                    <ProjectSpaceBugDetailPage
                        key={bugId}
                        bugId={bugId}
                        initialCommentId={initialCommentId}
                        initialParentCommentId={initialParentCommentId}
                        embeddedPreview
                        previewZIndex={zIndex}
                        spaceId={spaceId}
                        onOpenFullPage={onOpenFullPage}
                        fullscreen={fullscreen}
                        onToggleFullscreen={() => syncFullscreenQuery(!fullscreen)}
                        onClosePreview={close}
                    />
                ) : null}
            </RightDrawer>
        </>
    );
}
