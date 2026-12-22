import { create } from 'zustand';
import {
    anchorFloatingAgentPosition,
    getDefaultFloatingAgentPosition,
    getFloatingAgentStorageKey,
    parseFloatingAgentAnchoredPosition,
    resolveFloatingAgentAnchoredPosition,
    serializeFloatingAgentAnchoredPosition,
    type FloatingAgentAnchoredPosition,
    type FloatingAgentPosition,
    type FloatingAgentSize,
} from '../floatingAgentPosition';

function readStoredAnchoredPosition(
    userId: string,
    viewport: FloatingAgentSize,
    ballSize?: FloatingAgentSize,
): FloatingAgentAnchoredPosition | null {
    if (typeof localStorage === 'undefined') return null;
    try {
        return parseFloatingAgentAnchoredPosition(
            localStorage.getItem(getFloatingAgentStorageKey(userId)),
            viewport,
            ballSize,
        );
    } catch {
        return null;
    }
}

function writeStoredAnchoredPosition(
    userId: string,
    anchored: FloatingAgentAnchoredPosition,
): void {
    if (typeof localStorage === 'undefined') return;
    try {
        localStorage.setItem(
            getFloatingAgentStorageKey(userId),
            serializeFloatingAgentAnchoredPosition(anchored),
        );
    } catch {
        /* private mode / quota: keep the in-memory position */
    }
}

function samePosition(
    left: FloatingAgentPosition | null,
    right: FloatingAgentPosition,
): boolean {
    return left !== null && left.x === right.x && left.y === right.y;
}

interface AgentFloatingButtonState {
    position: FloatingAgentPosition | null;
    /**
     * 位置的相对边距表示（离最近的水平/垂直边多远），resize 时用它重新算出
     * position——不随 viewport 变化，两个方向都能原生跟随。null 时组件走 CSS
     * 的 right/bottom 锚点（同样天然双向跟随），跟 anchored 是等价的两条路径。
     */
    anchored: FloatingAgentAnchoredPosition | null;
    userId: string | null;
    bindUser: (
        userId: string | null,
        viewport: FloatingAgentSize,
        ballSize?: FloatingAgentSize,
    ) => void;
    setPosition: (position: FloatingAgentPosition) => void;
    persistPosition: (
        position: FloatingAgentPosition,
        viewport: FloatingAgentSize,
        ballSize?: FloatingAgentSize,
    ) => void;
    resetPosition: (
        viewport: FloatingAgentSize,
        ballSize?: FloatingAgentSize,
    ) => void;
    clampToViewport: (
        viewport: FloatingAgentSize,
        ballSize?: FloatingAgentSize,
    ) => void;
}

export const useAgentFloatingButtonStore =
    create<AgentFloatingButtonState>((set, get) => ({
        position: null,
        anchored: null,
        userId: null,
        bindUser: (userId, viewport, ballSize) => {
            if (!userId) {
                // 没有已登录用户：保持 position/anchored 为 null，交给组件退回
                // CSS 的 right/bottom 定位——那也是天然双向跟随的一条路径。
                set({ userId: null, position: null, anchored: null });
                return;
            }

            const stored = readStoredAnchoredPosition(
                userId,
                viewport,
                ballSize,
            );
            if (!stored) {
                // 用户从未拖动过、没有可用缓存时，同样不提前落地坐标。
                set({ userId, position: null, anchored: null });
                return;
            }

            const position = resolveFloatingAgentAnchoredPosition(
                stored,
                viewport,
                ballSize,
            );
            set({ userId, anchored: stored, position });
            // stored 可能是从 v1 绝对坐标一次性迁移来的锚点，或者 clamp 后
            // distX/distY 变了（极端小 viewport），统一按当前值重新写回。
            writeStoredAnchoredPosition(userId, stored);
        },
        setPosition: (position) => set({ position }),
        persistPosition: (position, viewport, ballSize) => {
            const { userId } = get();
            const anchored = anchorFloatingAgentPosition(
                position,
                viewport,
                ballSize,
            );
            set({ position, anchored });
            if (userId) writeStoredAnchoredPosition(userId, anchored);
        },
        resetPosition: (viewport, ballSize) => {
            const { userId } = get();
            const position = getDefaultFloatingAgentPosition(
                viewport,
                ballSize,
            );
            const anchored = anchorFloatingAgentPosition(
                position,
                viewport,
                ballSize,
            );
            set({ position, anchored });
            if (userId) writeStoredAnchoredPosition(userId, anchored);
        },
        clampToViewport: (viewport, ballSize) => {
            const { anchored, position } = get();
            if (!anchored) return;

            const next = resolveFloatingAgentAnchoredPosition(
                anchored,
                viewport,
                ballSize,
            );
            if (samePosition(position, next)) return;

            // anchored（相对关系）本身不随 viewport 变化，不需要重新持久化，
            // 只更新用于渲染的绝对坐标。
            set({ position: next });
        },
    }));
