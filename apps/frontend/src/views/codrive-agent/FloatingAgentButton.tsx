import { trackUsage, usageId, useUsageExposure } from '@/lib/analytics/usage';
import { WORKBENCH_EVENTS } from '@/lib/analytics';
import { reportWorkbenchContextEvent } from '@/lib/analytics/workbench';
import {
    useEffect,
    useLayoutEffect,
    useRef,
    useState,
    type KeyboardEvent as ReactKeyboardEvent,
    type MouseEvent as ReactMouseEvent,
    type PointerEvent as ReactPointerEvent,
} from 'react';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { agentChromeZIndex, APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import {
    createFloatingAgentDragController,
    resolveFloatingAgentButtonVisualState,
    type FloatingAgentDragController,
    type FloatingAgentDragPhase,
    type FloatingAgentPointerResult,
} from './floatingAgentDrag';
import {
    clampFloatingAgentPosition,
    FLOATING_AGENT_DEFAULT_EDGE_GAP,
    FLOATING_AGENT_DEFAULT_SIZE,
    getDefaultFloatingAgentPosition,
    type FloatingAgentSize,
} from './floatingAgentPosition';
import { useAgentFloatingButtonStore } from './store/agentFloatingButtonStore';
import { useAgentOverlayStore } from './store/agentOverlayStore';
import { useAgentOnboardStore } from './store/agentOnboardStore';
import { useFloatingAgentAvoidance } from './useFloatingAgentAvoidance';
import { useAbeeIconSrc } from './useAbeeIconSrc';

function getViewportSize(): FloatingAgentSize {
    return {
        width: window.innerWidth,
        height: window.innerHeight,
    };
}

function getButtonSize(button: HTMLDivElement | null): FloatingAgentSize {
    const rect = button?.getBoundingClientRect();
    return {
        width: rect?.width || FLOATING_AGENT_DEFAULT_SIZE.width,
        height: rect?.height || FLOATING_AGENT_DEFAULT_SIZE.height,
    };
}

// The layout remounts once when the authenticated user is restored.
const lastFabExposure: { current: string | undefined } = { current: undefined };

/**
 * 右下角悬浮球：打开 Overlay 时隐藏；running 时 pulse；waiting_user 红点
 */
export function FloatingAgentButton() {
    const iconSrc = useAbeeIconSrc();
    const buttonRef = useRef<HTMLDivElement>(null);
    const controllerRef = useRef<FloatingAgentDragController | null>(null);
    const suppressPointerClickRef = useRef(false);
    const [dragPhase, setDragPhase] =
        useState<FloatingAgentDragPhase>('idle');
    const userId = useCurrentUserStore((s) => s.user?.userId ?? null);
    const open = useAgentOverlayStore((s) => s.open);
    const uiState = useAgentOverlayStore((s) => s.uiState);
    const openOverlay = useAgentOverlayStore((s) => s.openOverlay);
    const dismissOnboard = useAgentOnboardStore((s) => s.dismiss);
    const position = useAgentFloatingButtonStore((s) => s.position);
    const bindUser = useAgentFloatingButtonStore((s) => s.bindUser);
    const clampToViewport = useAgentFloatingButtonStore(
        (s) => s.clampToViewport,
    );

    const avoidance = useFloatingAgentAvoidance(position, open, dragPhase === 'dragging');

    useEffect(() => {
        controllerRef.current = createFloatingAgentDragController({
            getPosition: () => {
                const rect = buttonRef.current?.parentElement?.getBoundingClientRect();
                if (rect) return { x: rect.left, y: rect.top };
                const livePosition =
                    useAgentFloatingButtonStore.getState().position;
                return (
                    livePosition ??
                    getDefaultFloatingAgentPosition(
                        getViewportSize(),
                        getButtonSize(buttonRef.current),
                    )
                );
            },
            constrainPosition: (next) =>
                clampFloatingAgentPosition(
                    next,
                    getViewportSize(),
                    getButtonSize(buttonRef.current),
                ),
            onPhaseChange: setDragPhase,
            onPositionChange: (next) =>
                useAgentFloatingButtonStore.getState().setPosition(next),
            onCommit: (next) =>
                useAgentFloatingButtonStore
                    .getState()
                    .persistPosition(
                        next,
                        getViewportSize(),
                        getButtonSize(buttonRef.current),
                    ),
        });

        return () => {
            controllerRef.current?.dispose();
            controllerRef.current = null;
        };
    }, []);

    useEffect(() => {
        if (open) controllerRef.current?.dispose();
    }, [open]);

    useLayoutEffect(() => {
        if (open || !buttonRef.current) return;
        bindUser(
            userId,
            getViewportSize(),
            getButtonSize(buttonRef.current),
        );
    }, [bindUser, open, userId]);

    useEffect(() => {
        const handleResize = () => {
            clampToViewport(
                getViewportSize(),
                getButtonSize(buttonRef.current),
            );
        };
        window.addEventListener('resize', handleResize);
        return () => window.removeEventListener('resize', handleResize);
    }, [clampToViewport]);

    useUsageExposure('abee_fab_view', !open && userId ? JSON.stringify([userId, window.location.pathname]) : undefined, { entry: 'fab' }, lastFabExposure);
    if (open) return null;

    const streaming = uiState === 'running';
    const waitingUser = uiState === 'waiting_user';

    const handleClick = () => {
        dismissOnboard();
        const open_id = usageId();
        openOverlay(open_id);
        if (window.location.pathname === '/') reportWorkbenchContextEvent(WORKBENCH_EVENTS.ABEE_OPEN, { entry: 'fab', open_id });
        else trackUsage('abee_open', { entry: 'fab', open_id });
    };

    const releasePointer = (event: ReactPointerEvent<HTMLDivElement>) => {
        try {
            if (event.currentTarget.hasPointerCapture(event.pointerId)) {
                event.currentTarget.releasePointerCapture(event.pointerId);
            }
        } catch {
            /* The browser may already have released capture. */
        }
    };

    const rememberPointerResult = (result: FloatingAgentPointerResult) => {
        suppressPointerClickRef.current =
            result === 'dragged' || result === 'cancelled';
    };

    const handlePointerDown = (event: ReactPointerEvent<HTMLDivElement>) => {
        const accepted = controllerRef.current?.pointerDown(event) ?? false;
        if (!accepted) return;
        suppressPointerClickRef.current = false;
        try {
            event.currentTarget.setPointerCapture(event.pointerId);
        } catch {
            /* Pointer capture is optional in older embedded webviews. */
        }
    };

    const handlePointerMove = (event: ReactPointerEvent<HTMLDivElement>) => {
        const handled = controllerRef.current?.pointerMove(event) ?? false;
        if (handled && controllerRef.current?.getPhase() === 'dragging') {
            event.preventDefault();
        }
    };

    const handlePointerUp = (event: ReactPointerEvent<HTMLDivElement>) => {
        const result =
            controllerRef.current?.pointerUp(event) ?? 'ignored';
        rememberPointerResult(result);
        releasePointer(event);
    };

    const handlePointerCancel = (event: ReactPointerEvent<HTMLDivElement>) => {
        const result =
            controllerRef.current?.pointerCancel(event.pointerId) ??
            'ignored';
        rememberPointerResult(result);
        releasePointer(event);
    };

    const handleButtonClick = (event: ReactMouseEvent<HTMLDivElement>) => {
        if (suppressPointerClickRef.current && event.detail > 0) {
            suppressPointerClickRef.current = false;
            event.preventDefault();
            event.stopPropagation();
            return;
        }
        suppressPointerClickRef.current = false;
        handleClick();
    };

    const handleButtonKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
        if (event.key !== 'Enter' && event.key !== ' ') return;
        event.preventDefault();
        handleClick();
    };

    const visualState = resolveFloatingAgentButtonVisualState(dragPhase);
    const cursorClass =
        visualState.cursor === 'grabbing'
            ? 'cursor-grabbing'
            : 'cursor-pointer';
    const displayedPosition = avoidance?.position ?? position;
    const fixedStyle = displayedPosition
        ? { left: displayedPosition.x, top: displayedPosition.y }
        : {
              right: FLOATING_AGENT_DEFAULT_EDGE_GAP,
              bottom: FLOATING_AGENT_DEFAULT_EDGE_GAP,
          };

    return (
        <div
            // Keep the entry available beside property panels; a full-width sheet wins when no safe area exists.
            className="pointer-events-none fixed"
            style={{
                ...fixedStyle,
                zIndex: agentChromeZIndex(avoidance?.behindPanel
                    ? APP_OVERLAY_Z_INDEX.agentBehindPropertyPanel
                    : APP_OVERLAY_Z_INDEX.agentFloating),
            }}
            data-drag-phase={dragPhase}
        >
            <div
                ref={buttonRef}
                role="button"
                tabIndex={0}
                onClick={handleButtonClick}
                onKeyDown={handleButtonKeyDown}
                onPointerDown={handlePointerDown}
                onPointerMove={handlePointerMove}
                onPointerUp={handlePointerUp}
                onPointerCancel={handlePointerCancel}
                onDragStart={(event) => event.preventDefault()}
                title="Abee（拖动可移动）"
                aria-label="打开 Abee"
                style={{ touchAction: 'none' }}
                className={[
                    `pointer-events-auto agent-floating-button relative h-[48px] w-[48px] overflow-clip rounded-[999px] border border-solid shadow-[0px_4px_14px_0px_rgba(0,0,0,0.08)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--app-accent)] ${cursorClass}`,
                    visualState.elevated
                        ? '-translate-y-1 scale-110 drop-shadow-[0_18px_24px_color-mix(in_srgb,var(--app-accent)_28%,transparent)] transition-none motion-reduce:translate-y-0 motion-reduce:scale-100'
                        : 'transition-transform duration-200',
                ].join(' ')}
            >
                <img
                    aria-hidden
                    alt=""
                    src={iconSrc}
                    draggable={false}
                    className="agent-bee-icon pointer-events-none absolute left-1/2 top-[-1px] h-[66px] w-[66px] max-w-none -translate-x-1/2 object-cover brightness-[1.04]"
                />
                {streaming && (
                    <span
                        aria-hidden
                        className="pointer-events-none absolute inset-1 rounded-full border-2 border-solid border-[var(--app-accent)] motion-safe:animate-pulse"
                    />
                )}
                {waitingUser && (
                    <span
                        aria-label="待确认"
                        className="agent-floating-button-waiting absolute right-1 top-1 h-2.5 w-2.5 rounded-full bg-red-500"
                    />
                )}
            </div>
        </div>
    );
}
