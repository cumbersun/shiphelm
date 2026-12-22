import type { FloatingAgentPosition } from './floatingAgentPosition';

export type FloatingAgentDragPhase =
    | 'idle'
    | 'pressing'
    | 'dragging'
    | 'cancelled';

export type FloatingAgentPointerResult =
    | 'click'
    | 'dragged'
    | 'cancelled'
    | 'ignored';

export interface FloatingAgentPointerInput {
    pointerId: number;
    button: number;
    clientX: number;
    clientY: number;
}

export interface FloatingAgentDragControllerOptions {
    getPosition: () => FloatingAgentPosition;
    constrainPosition: (
        position: FloatingAgentPosition,
    ) => FloatingAgentPosition;
    onPhaseChange: (phase: FloatingAgentDragPhase) => void;
    onPositionChange: (position: FloatingAgentPosition) => void;
    onCommit: (position: FloatingAgentPosition) => void;
    schedule?: (callback: () => void, delayMs: number) => unknown;
    cancelSchedule?: (handle: unknown) => void;
    longPressMs?: number;
    movementTolerance?: number;
}

export interface FloatingAgentDragController {
    pointerDown: (input: FloatingAgentPointerInput) => boolean;
    pointerMove: (input: FloatingAgentPointerInput) => boolean;
    pointerUp: (
        input: FloatingAgentPointerInput,
    ) => FloatingAgentPointerResult;
    pointerCancel: (pointerId: number) => FloatingAgentPointerResult;
    getPhase: () => FloatingAgentDragPhase;
    dispose: () => void;
}

export function resolveFloatingAgentButtonVisualState(
    phase: FloatingAgentDragPhase,
): { cursor: 'pointer' | 'grabbing'; elevated: boolean } {
    return phase === 'dragging'
        ? { cursor: 'grabbing', elevated: true }
        : { cursor: 'pointer', elevated: false };
}

export function createFloatingAgentDragController(
    options: FloatingAgentDragControllerOptions,
): FloatingAgentDragController {
    const schedule =
        options.schedule ??
        ((callback: () => void, delayMs: number) =>
            globalThis.setTimeout(callback, delayMs));
    const cancelSchedule =
        options.cancelSchedule ??
        ((handle: unknown) =>
            globalThis.clearTimeout(
                handle as ReturnType<typeof globalThis.setTimeout>,
            ));
    const longPressMs = options.longPressMs ?? 1000;
    const movementTolerance = options.movementTolerance ?? 6;

    let phase: FloatingAgentDragPhase = 'idle';
    let activePointerId: number | null = null;
    let activationHandle: unknown = null;
    let startPointer = { x: 0, y: 0 };
    let grabOffset = { x: 0, y: 0 };
    let latestPosition: FloatingAgentPosition = { x: 0, y: 0 };

    const setPhase = (next: FloatingAgentDragPhase) => {
        if (phase === next) return;
        phase = next;
        options.onPhaseChange(next);
    };

    const clearActivation = () => {
        if (activationHandle === null) return;
        cancelSchedule(activationHandle);
        activationHandle = null;
    };

    const finish = (
        pointerId: number,
        allowClick: boolean,
    ): FloatingAgentPointerResult => {
        if (activePointerId !== pointerId) return 'ignored';

        const finishedPhase = phase;
        clearActivation();
        activePointerId = null;

        if (finishedPhase === 'dragging') {
            options.onCommit(latestPosition);
            setPhase('idle');
            return 'dragged';
        }

        setPhase('idle');
        if (finishedPhase === 'pressing' && allowClick) return 'click';
        return 'cancelled';
    };

    return {
        pointerDown: (input) => {
            if (input.button !== 0 || activePointerId !== null) return false;

            latestPosition = options.getPosition();
            activePointerId = input.pointerId;
            startPointer = { x: input.clientX, y: input.clientY };
            grabOffset = {
                x: input.clientX - latestPosition.x,
                y: input.clientY - latestPosition.y,
            };
            setPhase('pressing');
            activationHandle = schedule(() => {
                activationHandle = null;
                if (
                    activePointerId === input.pointerId &&
                    phase === 'pressing'
                ) {
                    setPhase('dragging');
                }
            }, longPressMs);
            return true;
        },
        pointerMove: (input) => {
            if (activePointerId !== input.pointerId) return false;

            if (phase === 'pressing') {
                const distance = Math.hypot(
                    input.clientX - startPointer.x,
                    input.clientY - startPointer.y,
                );
                if (distance > movementTolerance) {
                    clearActivation();
                    setPhase('dragging');
                    latestPosition = options.constrainPosition({
                        x: input.clientX - grabOffset.x,
                        y: input.clientY - grabOffset.y,
                    });
                    options.onPositionChange(latestPosition);
                }
                return true;
            }

            if (phase === 'dragging') {
                latestPosition = options.constrainPosition({
                    x: input.clientX - grabOffset.x,
                    y: input.clientY - grabOffset.y,
                });
                options.onPositionChange(latestPosition);
                return true;
            }

            return phase === 'cancelled';
        },
        pointerUp: (input) => finish(input.pointerId, true),
        pointerCancel: (pointerId) => finish(pointerId, false),
        getPhase: () => phase,
        dispose: () => {
            clearActivation();
            activePointerId = null;
            setPhase('idle');
        },
    };
}
