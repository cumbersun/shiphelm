export const AGENT_HALF_WIDTH_MIN_RATIO = 0.35;
export const AGENT_HALF_WIDTH_MAX_RATIO = 0.6;
export const AGENT_HALF_WIDTH_DEFAULT_RATIO = 0.5;

export interface AgentHalfPanelResizePointerInput {
    pointerId: number;
    button: number;
    clientX: number;
}

export interface AgentHalfPanelResizeControllerOptions {
    getViewportWidth: () => number;
    onRatioChange: (ratio: number) => void;
}

export interface AgentHalfPanelResizeController {
    pointerDown: (input: AgentHalfPanelResizePointerInput) => boolean;
    pointerMove: (input: AgentHalfPanelResizePointerInput) => boolean;
    pointerUp: (pointerId: number) => boolean;
    pointerCancel: (pointerId: number) => boolean;
    dispose: () => void;
}

export function clampAgentHalfWidthRatio(value: number): number {
    if (!Number.isFinite(value)) return AGENT_HALF_WIDTH_DEFAULT_RATIO;
    return Math.min(
        AGENT_HALF_WIDTH_MAX_RATIO,
        Math.max(AGENT_HALF_WIDTH_MIN_RATIO, value),
    );
}

export function getAgentHalfWidthRatio(
    clientX: number,
    viewportWidth: number,
): number {
    if (!Number.isFinite(viewportWidth) || viewportWidth <= 0) {
        return AGENT_HALF_WIDTH_DEFAULT_RATIO;
    }
    return clampAgentHalfWidthRatio(
        (viewportWidth - clientX) / viewportWidth,
    );
}

export function createAgentHalfPanelResizeController(
    options: AgentHalfPanelResizeControllerOptions,
): AgentHalfPanelResizeController {
    let activePointerId: number | null = null;

    const finish = (pointerId: number) => {
        if (activePointerId !== pointerId) return false;
        activePointerId = null;
        return true;
    };

    return {
        pointerDown: (input) => {
            if (input.button !== 0 || activePointerId !== null) return false;
            activePointerId = input.pointerId;
            return true;
        },
        pointerMove: (input) => {
            if (activePointerId !== input.pointerId) return false;
            options.onRatioChange(
                getAgentHalfWidthRatio(
                    input.clientX,
                    options.getViewportWidth(),
                ),
            );
            return true;
        },
        pointerUp: finish,
        pointerCancel: finish,
        dispose: () => {
            activePointerId = null;
        },
    };
}
