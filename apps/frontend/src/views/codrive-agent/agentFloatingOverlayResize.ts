import { getAgentFloatingOverlaySizeBounds } from './agentFloatingOverlaySize';
import {
    FLOATING_AGENT_SAFETY_MARGIN,
    type FloatingAgentPosition,
    type FloatingAgentSize,
} from './floatingAgentPosition';

export type AgentFloatingOverlayResizeDirection =
    | 'n'
    | 'ne'
    | 'e'
    | 'se'
    | 's'
    | 'sw'
    | 'w'
    | 'nw';

export interface AgentFloatingOverlayRect {
    position: FloatingAgentPosition;
    size: FloatingAgentSize;
}

export interface AgentFloatingOverlayResizePointerInput {
    pointerId: number;
    button: number;
    clientX: number;
    clientY: number;
}

export type AgentFloatingOverlayResizePointerResult =
    | 'resized'
    | 'cancelled'
    | 'ignored';

export interface AgentFloatingOverlayResizeControllerOptions {
    getRect: () => AgentFloatingOverlayRect;
    resizeRect: (
        start: AgentFloatingOverlayRect,
        direction: AgentFloatingOverlayResizeDirection,
        delta: FloatingAgentPosition,
    ) => AgentFloatingOverlayRect;
    onPhaseChange: (
        direction: AgentFloatingOverlayResizeDirection | null,
    ) => void;
    onRectChange: (rect: AgentFloatingOverlayRect) => void;
    onCommit: (rect: AgentFloatingOverlayRect) => void;
}

export interface AgentFloatingOverlayResizeController {
    pointerDown: (
        direction: AgentFloatingOverlayResizeDirection,
        input: AgentFloatingOverlayResizePointerInput,
    ) => boolean;
    pointerMove: (input: AgentFloatingOverlayResizePointerInput) => boolean;
    pointerUp: (
        pointerId: number,
    ) => AgentFloatingOverlayResizePointerResult;
    pointerCancel: (
        pointerId: number,
    ) => AgentFloatingOverlayResizePointerResult;
    dispose: () => void;
}

function finiteOrZero(value: number): number {
    return Number.isFinite(value) ? value : 0;
}

function clamp(value: number, min: number, max: number): number {
    return Math.min(max, Math.max(min, finiteOrZero(value)));
}

function copyRect(rect: AgentFloatingOverlayRect): AgentFloatingOverlayRect {
    return {
        position: { ...rect.position },
        size: { ...rect.size },
    };
}

export function resizeAgentFloatingOverlayRect(
    start: AgentFloatingOverlayRect,
    direction: AgentFloatingOverlayResizeDirection,
    delta: FloatingAgentPosition,
    viewport: FloatingAgentSize,
): AgentFloatingOverlayRect {
    const bounds = getAgentFloatingOverlaySizeBounds(viewport);
    const right = start.position.x + start.size.width;
    const bottom = start.position.y + start.size.height;
    let x = start.position.x;
    let y = start.position.y;
    let width = start.size.width;
    let height = start.size.height;

    if (direction.includes('e')) {
        const maxWidthAtPosition = Math.max(
            0,
            viewport.width - FLOATING_AGENT_SAFETY_MARGIN - x,
        );
        const maxWidth = Math.min(bounds.max.width, maxWidthAtPosition);
        const minWidth = Math.min(bounds.min.width, maxWidth);
        width = clamp(start.size.width + delta.x, minWidth, maxWidth);
    } else if (direction.includes('w')) {
        const maxWidthAtPosition = Math.max(
            0,
            right - FLOATING_AGENT_SAFETY_MARGIN,
        );
        const maxWidth = Math.min(bounds.max.width, maxWidthAtPosition);
        const minWidth = Math.min(bounds.min.width, maxWidth);
        width = clamp(start.size.width - delta.x, minWidth, maxWidth);
        x = right - width;
    }

    if (direction.includes('s')) {
        const maxHeightAtPosition = Math.max(
            0,
            viewport.height - FLOATING_AGENT_SAFETY_MARGIN - y,
        );
        const maxHeight = Math.min(bounds.max.height, maxHeightAtPosition);
        const minHeight = Math.min(bounds.min.height, maxHeight);
        height = clamp(
            start.size.height + delta.y,
            minHeight,
            maxHeight,
        );
    } else if (direction.includes('n')) {
        const maxHeightAtPosition = Math.max(
            0,
            bottom - FLOATING_AGENT_SAFETY_MARGIN,
        );
        const maxHeight = Math.min(bounds.max.height, maxHeightAtPosition);
        const minHeight = Math.min(bounds.min.height, maxHeight);
        height = clamp(
            start.size.height - delta.y,
            minHeight,
            maxHeight,
        );
        y = bottom - height;
    }

    return {
        position: { x, y },
        size: { width, height },
    };
}

export function createAgentFloatingOverlayResizeController(
    options: AgentFloatingOverlayResizeControllerOptions,
): AgentFloatingOverlayResizeController {
    let activePointerId: number | null = null;
    let direction: AgentFloatingOverlayResizeDirection | null = null;
    let startPointer: FloatingAgentPosition | null = null;
    let startRect: AgentFloatingOverlayRect | null = null;
    let currentRect: AgentFloatingOverlayRect | null = null;

    const setIdle = () => {
        activePointerId = null;
        direction = null;
        startPointer = null;
        startRect = null;
        currentRect = null;
        options.onPhaseChange(null);
    };

    const cancel = (
        pointerId: number,
    ): AgentFloatingOverlayResizePointerResult => {
        if (activePointerId !== pointerId || !startRect) return 'ignored';
        options.onRectChange(copyRect(startRect));
        setIdle();
        return 'cancelled';
    };

    return {
        pointerDown: (nextDirection, input) => {
            if (input.button !== 0 || activePointerId !== null) return false;
            activePointerId = input.pointerId;
            direction = nextDirection;
            startPointer = { x: input.clientX, y: input.clientY };
            startRect = copyRect(options.getRect());
            currentRect = copyRect(startRect);
            options.onPhaseChange(nextDirection);
            return true;
        },
        pointerMove: (input) => {
            if (
                activePointerId !== input.pointerId ||
                !direction ||
                !startPointer ||
                !startRect
            ) {
                return false;
            }
            currentRect = options.resizeRect(startRect, direction, {
                x: input.clientX - startPointer.x,
                y: input.clientY - startPointer.y,
            });
            options.onRectChange(copyRect(currentRect));
            return true;
        },
        pointerUp: (pointerId) => {
            if (activePointerId !== pointerId || !currentRect) {
                return 'ignored';
            }
            const committed = copyRect(currentRect);
            setIdle();
            options.onCommit(committed);
            return 'resized';
        },
        pointerCancel: cancel,
        dispose: () => {
            if (activePointerId !== null) {
                cancel(activePointerId);
            }
        },
    };
}
