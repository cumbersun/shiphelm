import { clampFloatingAgentPosition, FLOATING_AGENT_DEFAULT_SIZE, FLOATING_AGENT_SAFETY_MARGIN, type FloatingAgentPosition, type FloatingAgentSize } from './floatingAgentPosition';

export interface FloatingAgentObstacle { left: number; right: number; top: number; bottom: number }

/** Temporary presentation only: never persist automatic avoidance as the user's drag preference. */
export function avoidPropertyPanels(position: FloatingAgentPosition, viewport: FloatingAgentSize, obstacles: FloatingAgentObstacle[]) {
    const size = FLOATING_AGENT_DEFAULT_SIZE;
    const gap = FLOATING_AGENT_SAFETY_MARGIN;
    const preferred = clampFloatingAgentPosition(position, viewport);
    const visible = obstacles.filter(rect => rect.right > rect.left && rect.bottom > rect.top && rect.right > 0 && rect.left < viewport.width && rect.bottom > 0 && rect.top < viewport.height);
    const overlaps = (point: FloatingAgentPosition) => visible.some(rect => point.x < rect.right + gap && point.x + size.width > rect.left - gap && point.y < rect.bottom + gap && point.y + size.height > rect.top - gap);
    if (!overlaps(preferred)) return { position: preferred, behindPanel: false };
    const candidates = visible.flatMap(rect => [
        { x: rect.left - size.width - gap, y: preferred.y },
        { x: rect.right + gap, y: preferred.y },
        { x: preferred.x, y: rect.top - size.height - gap },
        { x: preferred.x, y: rect.bottom + gap },
    ]).map(point => clampFloatingAgentPosition(point, viewport));
    const free = candidates.find(point => !overlaps(point));
    // On a full-width property sheet there is no safe area. Let the sheet win.
    return { position: free ?? preferred, behindPanel: !free };
}
