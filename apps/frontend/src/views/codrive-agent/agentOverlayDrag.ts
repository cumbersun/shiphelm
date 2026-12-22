import type { FloatingAgentPosition } from './floatingAgentPosition';

export type AgentOverlayDragPhase = 'idle' | 'dragging';

export type AgentOverlayPointerResult =
    | 'dragged'
    | 'cancelled'
    | 'ignored';

export interface AgentOverlayPointerInput {
    pointerId: number;
    button: number;
    clientX: number;
    clientY: number;
}

export interface AgentOverlayDragControllerOptions {
    getPosition: () => FloatingAgentPosition;
    constrainPosition: (
        position: FloatingAgentPosition,
    ) => FloatingAgentPosition;
    onPhaseChange: (phase: AgentOverlayDragPhase) => void;
    onPositionChange: (position: FloatingAgentPosition) => void;
}

export interface AgentOverlayDragController {
    pointerDown: (input: AgentOverlayPointerInput) => boolean;
    pointerMove: (input: AgentOverlayPointerInput) => boolean;
    pointerUp: (pointerId: number) => AgentOverlayPointerResult;
    pointerCancel: (pointerId: number) => AgentOverlayPointerResult;
    getPhase: () => AgentOverlayDragPhase;
    dispose: () => void;
}

export function createAgentOverlayDragController(
    options: AgentOverlayDragControllerOptions,
): AgentOverlayDragController {
    let phase: AgentOverlayDragPhase = 'idle';
    let activePointerId: number | null = null;
    let grabOffset = { x: 0, y: 0 };

    const setPhase = (next: AgentOverlayDragPhase) => {
        if (phase === next) return;
        phase = next;
        options.onPhaseChange(next);
    };

    const finish = (
        pointerId: number,
        result: Exclude<AgentOverlayPointerResult, 'ignored'>,
    ): AgentOverlayPointerResult => {
        if (activePointerId !== pointerId) return 'ignored';
        activePointerId = null;
        setPhase('idle');
        return result;
    };

    return {
        pointerDown: (input) => {
            if (input.button !== 0 || activePointerId !== null) return false;

            const position = options.getPosition();
            activePointerId = input.pointerId;
            grabOffset = {
                x: input.clientX - position.x,
                y: input.clientY - position.y,
            };
            setPhase('dragging');
            return true;
        },
        pointerMove: (input) => {
            if (activePointerId !== input.pointerId) return false;

            options.onPositionChange(
                options.constrainPosition({
                    x: input.clientX - grabOffset.x,
                    y: input.clientY - grabOffset.y,
                }),
            );
            return true;
        },
        pointerUp: (pointerId) => finish(pointerId, 'dragged'),
        pointerCancel: (pointerId) => finish(pointerId, 'cancelled'),
        getPhase: () => phase,
        dispose: () => {
            activePointerId = null;
            setPhase('idle');
        },
    };
}
