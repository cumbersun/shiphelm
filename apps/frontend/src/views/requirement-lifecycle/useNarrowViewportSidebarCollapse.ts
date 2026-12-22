import { useEffect } from 'react';
import { useAppStore } from '@/store/useAppStore';
import { REQUIREMENT_DETAIL_PREVIEW_FULLSCREEN_BREAKPOINT } from './requirementDetailPreview';

/** 进入首个页面前的侧栏状态；需求详情与执行页之间切换时沿用，离开后才恢复 */
let restoreCollapsed: boolean | null = null;
let pendingRestore: number | undefined;

/**
 * 窄视口下需求详情 / 执行页临时收起侧栏，离开时恢复进入前的状态。
 * 两页互相跳转时同一提交内先卸载后挂载，延后恢复让新页面接手，避免侧栏先展开再收起。
 */
export function useNarrowViewportSidebarCollapse(enabled = true) {
    useEffect(() => {
        if (!enabled || typeof window === 'undefined') return;
        if (window.innerWidth >= REQUIREMENT_DETAIL_PREVIEW_FULLSCREEN_BREAKPOINT) return;

        if (pendingRestore !== undefined) {
            window.clearTimeout(pendingRestore);
            pendingRestore = undefined;
        } else {
            restoreCollapsed = useAppStore.getState().sidebarCollapsed;
        }
        if (!useAppStore.getState().sidebarCollapsed) useAppStore.getState().setSidebarCollapsed(true);

        return () => {
            pendingRestore = window.setTimeout(() => {
                pendingRestore = undefined;
                if (restoreCollapsed === false) useAppStore.getState().setSidebarCollapsed(false);
                restoreCollapsed = null;
            }, 0);
        };
    }, [enabled]);
}
