import { useEffect, useState } from 'react';
import { create } from 'zustand';
import { getPreviewFileNameFromUrl, type PreviewKind } from './util';

export interface PreviewModalItem {
    /** 资源地址（图片 / 视频 / 文本文件） */
    url: string;
    /** 展示用文件名；不传时从 url 末段派生 */
    fileName?: string;
    /** 显式指定类型；不传时按 mimeType / 后缀推断 */
    kind?: PreviewKind;
    mimeType?: string;
    /** 不传时用预览层默认层级。Abee 悬浮层是 2000，附件预览需要更高才能盖住它。 */
    zIndex?: number;
}

interface PreviewModalState {
    open: boolean;
    item: PreviewModalItem | null;
    openPreview: (item: PreviewModalItem) => void;
    closePreview: () => void;
}

/**
 * 全局预览弹窗状态：任意组件可直接
 * `usePreviewModalStore.getState().openPreview({ url })` 拉起，
 * 调用方不需要自己维护 open 状态。
 */
export const usePreviewModalStore = create<PreviewModalState>((set) => ({
    open: false,
    item: null,
    openPreview: (item) =>
        set({
            open: true,
            item: { ...item, fileName: item.fileName?.trim() || getPreviewFileNameFromUrl(item.url) },
        }),
    // 保留 item 供关闭动画期间继续渲染，下次 open 时整体替换
    closePreview: () => set({ open: false }),
}));

/** 非 React 上下文（事件回调、工具函数）中的快捷入口。 */
export function openPreviewModal(item: PreviewModalItem) {
    usePreviewModalStore.getState().openPreview(item);
}

export function closePreviewModal() {
    usePreviewModalStore.getState().closePreview();
}

/**
 * 预览弹窗是否正在遮挡「点击外部关闭」的抽屉。
 *
 * 预览弹窗 Portal 到 body，点它的关闭按钮时 DOM 不在抽屉内，开了
 * closeOnClickOutside 的抽屉会把这一下当成「点了抽屉外面」而一起关掉
 * （实测：工作台提及页关闭图片预览，需求抽屉跟着没了）。
 * 关闭瞬间 open 就已经变 false，而 outside 判定和它在同一轮事件里，
 * 所以关闭后还要再挡一小会儿。
 */
export function usePreviewModalBlocking(): boolean {
    const open = usePreviewModalStore((state) => state.open);
    const [blocking, setBlocking] = useState(open);

    useEffect(() => {
        if (open) {
            setBlocking(true);
            return;
        }
        const timer = window.setTimeout(() => setBlocking(false), PREVIEW_MODAL_CLOSE_GUARD_MS);
        return () => window.clearTimeout(timer);
    }, [open]);

    return blocking;
}

/** 关闭后继续拦截 outside click 的时长，够盖住同一轮事件即可 */
const PREVIEW_MODAL_CLOSE_GUARD_MS = 300;
