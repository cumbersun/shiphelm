export interface FloatingAgentPosition {
    x: number;
    y: number;
}

export type FloatingAgentHorizontalAnchor = 'left' | 'right';
export type FloatingAgentVerticalAnchor = 'top' | 'bottom';

/**
 * 悬浮球位置的"相对边距"表示——记录离最近的水平/垂直边多远，而不是绝对像素
 * 坐标。这是 T60 之后（真实拖动过的位置放大浏览器仍卡住不跟随）的根治方案：
 * 绝对坐标只能靠 clampFloatingAgentPosition 做单向收紧（防止溢出），永远无法
 * 在窗口变大后把球推回原来贴的那条边；而"离哪条边多远"这个相对关系不随
 * viewport 变化，每次 resize 都能重新算出正确贴边的绝对坐标，两个方向都原生
 * 跟随——无论用户是否手动拖动过。
 */
export interface FloatingAgentAnchoredPosition {
    horizontalAnchor: FloatingAgentHorizontalAnchor;
    verticalAnchor: FloatingAgentVerticalAnchor;
    distX: number;
    distY: number;
}

export interface FloatingAgentSize {
    width: number;
    height: number;
}

export interface FloatingAgentLayoutElement {
    readonly offsetWidth: number;
    readonly offsetHeight: number;
}

export interface FloatingAgentTooltipPosition extends FloatingAgentPosition {
    placement: 'top' | 'bottom';
}

export interface FloatingAgentOverlayPosition extends FloatingAgentPosition {
    horizontal: 'left' | 'right';
    vertical: 'top' | 'bottom';
    origin: FloatingAgentPosition;
}

export const FLOATING_AGENT_DEFAULT_SIZE: FloatingAgentSize = {
    width: 48,
    height: 48,
};
export const FLOATING_AGENT_DEFAULT_OVERLAY_SIZE: FloatingAgentSize = {
    width: 420,
    height: 640,
};
export const FLOATING_AGENT_DEFAULT_EDGE_GAP = 24;
export const FLOATING_AGENT_SAFETY_MARGIN = 12;
/** v1 = 绝对坐标（已知会导致放大后卡住不跟随的 bug，仅保留读取兼容）；v2 = 相对边距锚点。 */
export const FLOATING_AGENT_POSITION_LEGACY_VERSION = 1;
export const FLOATING_AGENT_POSITION_VERSION = 2;

function finiteOr(value: number, fallback: number): number {
    return Number.isFinite(value) ? value : fallback;
}

export function measureFloatingAgentLayoutSize(
    element: FloatingAgentLayoutElement | null,
    fallback: FloatingAgentSize = FLOATING_AGENT_DEFAULT_OVERLAY_SIZE,
): FloatingAgentSize {
    const width = element?.offsetWidth ?? 0;
    const height = element?.offsetHeight ?? 0;
    return {
        width: width > 0 ? width : fallback.width,
        height: height > 0 ? height : fallback.height,
    };
}

export function getFloatingAgentStorageKey(userId: string): string {
    return `codrive.agent.fab.position.${userId}`;
}

export function clampFloatingAgentPosition(
    position: FloatingAgentPosition,
    viewport: FloatingAgentSize,
    ballSize: FloatingAgentSize = FLOATING_AGENT_DEFAULT_SIZE,
    margin = FLOATING_AGENT_SAFETY_MARGIN,
): FloatingAgentPosition {
    const maxX = Math.max(0, viewport.width - ballSize.width - margin);
    const maxY = Math.max(0, viewport.height - ballSize.height - margin);
    const minX = Math.min(margin, maxX);
    const minY = Math.min(margin, maxY);

    return {
        x: Math.min(maxX, Math.max(minX, finiteOr(position.x, minX))),
        y: Math.min(maxY, Math.max(minY, finiteOr(position.y, minY))),
    };
}

export function getDefaultFloatingAgentPosition(
    viewport: FloatingAgentSize,
    ballSize: FloatingAgentSize = FLOATING_AGENT_DEFAULT_SIZE,
): FloatingAgentPosition {
    return clampFloatingAgentPosition(
        {
            x:
                viewport.width -
                ballSize.width -
                FLOATING_AGENT_DEFAULT_EDGE_GAP,
            y:
                viewport.height -
                ballSize.height -
                FLOATING_AGENT_DEFAULT_EDGE_GAP,
        },
        viewport,
        ballSize,
    );
}

/**
 * 把一个绝对坐标转换成"离最近的水平/垂直边多远"的相对表示——球中心点落在
 * viewport 的哪个半边（左/右、上/下）决定锚点，用离那条边的距离记录位置。
 */
export function anchorFloatingAgentPosition(
    position: FloatingAgentPosition,
    viewport: FloatingAgentSize,
    ballSize: FloatingAgentSize = FLOATING_AGENT_DEFAULT_SIZE,
): FloatingAgentAnchoredPosition {
    const centerX = position.x + ballSize.width / 2;
    const centerY = position.y + ballSize.height / 2;
    const horizontalAnchor: FloatingAgentHorizontalAnchor =
        centerX < viewport.width / 2 ? 'left' : 'right';
    const verticalAnchor: FloatingAgentVerticalAnchor =
        centerY < viewport.height / 2 ? 'top' : 'bottom';

    return {
        horizontalAnchor,
        verticalAnchor,
        distX:
            horizontalAnchor === 'left'
                ? position.x
                : viewport.width - ballSize.width - position.x,
        distY:
            verticalAnchor === 'top'
                ? position.y
                : viewport.height - ballSize.height - position.y,
    };
}

/**
 * 把相对边距锚点还原成当前 viewport 下的绝对坐标——每次都是重新计算，不是
 * 在旧坐标基础上收紧，所以窗口变大变小都能正确贴回原来那条边（同时仍然过一遍
 * clampFloatingAgentPosition 防止极端小视口下溢出屏幕）。
 */
export function resolveFloatingAgentAnchoredPosition(
    anchored: FloatingAgentAnchoredPosition,
    viewport: FloatingAgentSize,
    ballSize: FloatingAgentSize = FLOATING_AGENT_DEFAULT_SIZE,
    margin = FLOATING_AGENT_SAFETY_MARGIN,
): FloatingAgentPosition {
    const x =
        anchored.horizontalAnchor === 'left'
            ? anchored.distX
            : viewport.width - ballSize.width - anchored.distX;
    const y =
        anchored.verticalAnchor === 'top'
            ? anchored.distY
            : viewport.height - ballSize.height - anchored.distY;

    return clampFloatingAgentPosition({ x, y }, viewport, ballSize, margin);
}

/**
 * 读取持久化的位置并转换成锚点表示。兼容 v1（绝对坐标，已知会卡住不跟随）——
 * 读到 v1 数据时用当前 viewport 一次性推断出锚点，调用方应该立刻用新格式重新
 * 写回（见 store 里的 bindUser），下次读取就是 v2 了。
 */
export function parseFloatingAgentAnchoredPosition(
    raw: string | null,
    viewport: FloatingAgentSize,
    ballSize: FloatingAgentSize = FLOATING_AGENT_DEFAULT_SIZE,
): FloatingAgentAnchoredPosition | null {
    if (!raw) return null;

    try {
        const value = JSON.parse(raw) as Record<string, unknown>;

        if (value.version === FLOATING_AGENT_POSITION_VERSION) {
            const { horizontalAnchor, verticalAnchor, distX, distY } = value;
            if (
                (horizontalAnchor === 'left' || horizontalAnchor === 'right') &&
                (verticalAnchor === 'top' || verticalAnchor === 'bottom') &&
                typeof distX === 'number' &&
                Number.isFinite(distX) &&
                typeof distY === 'number' &&
                Number.isFinite(distY)
            ) {
                return { horizontalAnchor, verticalAnchor, distX, distY };
            }
            return null;
        }

        if (value.version === FLOATING_AGENT_POSITION_LEGACY_VERSION) {
            const { x, y } = value;
            if (
                typeof x === 'number' &&
                Number.isFinite(x) &&
                typeof y === 'number' &&
                Number.isFinite(y)
            ) {
                return anchorFloatingAgentPosition(
                    { x, y },
                    viewport,
                    ballSize,
                );
            }
        }

        return null;
    } catch {
        return null;
    }
}

export function serializeFloatingAgentAnchoredPosition(
    anchored: FloatingAgentAnchoredPosition,
): string {
    return JSON.stringify({
        version: FLOATING_AGENT_POSITION_VERSION,
        ...anchored,
    });
}

export function resolveFloatingAgentTooltipPosition(
    ballPosition: FloatingAgentPosition,
    viewport: FloatingAgentSize,
    tooltipSize: FloatingAgentSize,
    ballSize: FloatingAgentSize = FLOATING_AGENT_DEFAULT_SIZE,
    gap = 12,
): FloatingAgentTooltipPosition {
    const centeredX =
        ballPosition.x + ballSize.width / 2 - tooltipSize.width / 2;
    const maxX = Math.max(
        FLOATING_AGENT_SAFETY_MARGIN,
        viewport.width -
            tooltipSize.width -
            FLOATING_AGENT_SAFETY_MARGIN,
    );
    const x = Math.min(
        maxX,
        Math.max(FLOATING_AGENT_SAFETY_MARGIN, centeredX),
    );
    const topY = ballPosition.y - tooltipSize.height - gap;

    if (topY >= FLOATING_AGENT_SAFETY_MARGIN) {
        return { x, y: topY, placement: 'top' };
    }

    const maxY = Math.max(
        FLOATING_AGENT_SAFETY_MARGIN,
        viewport.height -
            tooltipSize.height -
            FLOATING_AGENT_SAFETY_MARGIN,
    );
    return {
        x,
        y: Math.min(
            maxY,
            ballPosition.y + ballSize.height + gap,
        ),
        placement: 'bottom',
    };
}

export function resolveFloatingAgentOverlayPosition(
    ballPosition: FloatingAgentPosition,
    viewport: FloatingAgentSize,
    overlaySize: FloatingAgentSize,
    ballSize: FloatingAgentSize = FLOATING_AGENT_DEFAULT_SIZE,
): FloatingAgentOverlayPosition {
    const anchor = {
        x: ballPosition.x + ballSize.width / 2,
        y: ballPosition.y + ballSize.height / 2,
    };
    const horizontal =
        anchor.x >= viewport.width / 2
            ? 'left'
            : 'right';
    const vertical =
        anchor.y >= viewport.height / 2
            ? 'top'
            : 'bottom';
    const preferredX =
        horizontal === 'left'
            ? anchor.x - overlaySize.width
            : anchor.x;
    const preferredY =
        vertical === 'top'
            ? anchor.y - overlaySize.height
            : anchor.y;
    const maxX = Math.max(
        FLOATING_AGENT_SAFETY_MARGIN,
        viewport.width -
            overlaySize.width -
            FLOATING_AGENT_SAFETY_MARGIN,
    );
    const maxY = Math.max(
        FLOATING_AGENT_SAFETY_MARGIN,
        viewport.height -
            overlaySize.height -
            FLOATING_AGENT_SAFETY_MARGIN,
    );

    const x = Math.min(
        maxX,
        Math.max(FLOATING_AGENT_SAFETY_MARGIN, preferredX),
    );
    const y = Math.min(
        maxY,
        Math.max(FLOATING_AGENT_SAFETY_MARGIN, preferredY),
    );

    return {
        x,
        y,
        horizontal,
        vertical,
        origin: {
            x: Math.min(overlaySize.width, Math.max(0, anchor.x - x)),
            y: Math.min(overlaySize.height, Math.max(0, anchor.y - y)),
        },
    };
}
