import { conversationPanelWidths, useConversationPanelLayout } from '@/components/execution-workspace/PanelLayout';
export { PanelResizeHandle } from '@/components/execution-workspace/PanelLayout';

export function executionWidths(available: number, historyOpen: boolean, resourcesOpen: boolean, historyPreference?: number, resourcesPreference?: number) {
    const layout = conversationPanelWidths(available, historyOpen, resourcesOpen, historyPreference, resourcesPreference);
    return { leftVisible: layout.leftVisible, compact: layout.compact, history: layout.left, historyMin: layout.leftMin, historyMax: layout.leftMax, resources: layout.right, resourcesMin: layout.rightMin, resourcesMax: layout.rightMax };
}

export function useExecutionLayout(historyOpen: boolean, resourcesOpen: boolean) {
    const layout = useConversationPanelLayout(historyOpen, resourcesOpen);
    return { ...layout, ref: layout.ref, compact: layout.compact, history: layout.left, historyMin: layout.leftMin, historyMax: layout.leftMax, resources: layout.right, resourcesMin: layout.rightMin, resourcesMax: layout.rightMax, setHistory: layout.setLeft, setResources: layout.setRight };
}
