import {
    FLOATING_AGENT_DEFAULT_OVERLAY_SIZE,
    FLOATING_AGENT_SAFETY_MARGIN,
    type FloatingAgentSize,
} from './floatingAgentPosition';

export const AGENT_FLOATING_OVERLAY_MAX_WIDTH = 680;
export const AGENT_FLOATING_OVERLAY_MAX_WIDTH_RATIO = 0.46;
export const AGENT_FLOATING_OVERLAY_MAX_HEIGHT = 800;
export const AGENT_FLOATING_OVERLAY_SIZE_VERSION = 1;

export interface AgentFloatingOverlaySizeBounds {
    min: FloatingAgentSize;
    max: FloatingAgentSize;
}

function finiteNonNegative(value: number): number {
    return Number.isFinite(value) ? Math.max(0, value) : 0;
}

function finiteOr(value: number, fallback: number): number {
    return Number.isFinite(value) ? value : fallback;
}

export function getAgentFloatingOverlaySizeBounds(
    viewport: FloatingAgentSize,
): AgentFloatingOverlaySizeBounds {
    const viewportWidth = finiteNonNegative(viewport.width);
    const viewportHeight = finiteNonNegative(viewport.height);
    const availableWidth = Math.max(
        0,
        viewportWidth - FLOATING_AGENT_SAFETY_MARGIN * 2,
    );
    const availableHeight = Math.max(
        0,
        viewportHeight - FLOATING_AGENT_SAFETY_MARGIN * 2,
    );
    const minWidth = Math.min(
        FLOATING_AGENT_DEFAULT_OVERLAY_SIZE.width,
        availableWidth,
    );
    const minHeight = Math.min(
        FLOATING_AGENT_DEFAULT_OVERLAY_SIZE.height,
        availableHeight,
    );
    const maxWidth = Math.min(
        availableWidth,
        Math.max(
            minWidth,
            Math.min(
                AGENT_FLOATING_OVERLAY_MAX_WIDTH,
                viewportWidth * AGENT_FLOATING_OVERLAY_MAX_WIDTH_RATIO,
            ),
        ),
    );
    const maxHeight = Math.min(
        AGENT_FLOATING_OVERLAY_MAX_HEIGHT,
        availableHeight,
    );

    return {
        min: { width: minWidth, height: minHeight },
        max: { width: maxWidth, height: maxHeight },
    };
}

export function clampAgentFloatingOverlaySize(
    size: FloatingAgentSize,
    viewport: FloatingAgentSize,
): FloatingAgentSize {
    const bounds = getAgentFloatingOverlaySizeBounds(viewport);
    const width = finiteOr(
        size.width,
        FLOATING_AGENT_DEFAULT_OVERLAY_SIZE.width,
    );
    const height = finiteOr(
        size.height,
        FLOATING_AGENT_DEFAULT_OVERLAY_SIZE.height,
    );

    return {
        width: Math.min(bounds.max.width, Math.max(bounds.min.width, width)),
        height: Math.min(
            bounds.max.height,
            Math.max(bounds.min.height, height),
        ),
    };
}

export function getAgentFloatingOverlaySizeStorageKey(
    userId: string,
): string {
    return `codrive.agent.overlay.size.v1.${userId}`;
}

export function parseAgentFloatingOverlaySize(
    raw: string | null,
): FloatingAgentSize | null {
    if (!raw) return null;

    try {
        const value = JSON.parse(raw) as {
            version?: unknown;
            width?: unknown;
            height?: unknown;
        };
        if (
            value.version !== AGENT_FLOATING_OVERLAY_SIZE_VERSION ||
            typeof value.width !== 'number' ||
            typeof value.height !== 'number' ||
            !Number.isFinite(value.width) ||
            !Number.isFinite(value.height) ||
            value.width <= 0 ||
            value.height <= 0
        ) {
            return null;
        }
        return { width: value.width, height: value.height };
    } catch {
        return null;
    }
}

export function serializeAgentFloatingOverlaySize(
    size: FloatingAgentSize,
): string {
    return JSON.stringify({
        version: AGENT_FLOATING_OVERLAY_SIZE_VERSION,
        width: size.width,
        height: size.height,
    });
}
