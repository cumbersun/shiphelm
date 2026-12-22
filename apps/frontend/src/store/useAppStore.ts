import { create } from 'zustand';
import { readSidebarCollapsePref } from './sidebarCollapsePref';

interface AppState {
    count: number;
    increment: () => void;
    decrement: () => void;
    sidebarCollapsed: boolean;
    setSidebarCollapsed: (v: boolean) => void;
    /** 看板流程图视图下由 BoardPage 置位，Layout 主内容外包用 p-0；离开看板须清除 */
    boardMindmapShellFlush: boolean;
    setBoardMindmapShellFlush: (v: boolean) => void;
    /** 富文本编辑器全屏状态；全屏时隐藏同屏浮层（如需求切换按钮） */
    richEditorFullscreen: boolean;
    setRichEditorFullscreen: (v: boolean) => void;
}

export const useAppStore = create<AppState>((set) => ({
    count: 0,
    increment: () => set((state) => ({ count: state.count + 1 })),
    decrement: () => set((state) => ({ count: state.count - 1 })),
    sidebarCollapsed: readSidebarCollapsePref(),
    setSidebarCollapsed: (v) => set({ sidebarCollapsed: v }),
    boardMindmapShellFlush: false,
    setBoardMindmapShellFlush: (v) => set({ boardMindmapShellFlush: v }),
    richEditorFullscreen: false,
    setRichEditorFullscreen: (v) => set({ richEditorFullscreen: v }),
}));
