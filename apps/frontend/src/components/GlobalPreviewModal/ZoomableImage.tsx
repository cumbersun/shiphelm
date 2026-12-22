import { useCallback, useEffect, useRef, useState } from 'react';
import { PREVIEW_VIEWPORT_INSET_X, PREVIEW_VIEWPORT_INSET_Y } from '@/ui';

const MIN_SCALE = 1;
const MAX_SCALE = 8;
const DOUBLE_CLICK_SCALE = 2;
/** 触控板捏合的 deltaY 与缩放倍率的换算系数 */
const PINCH_SENSITIVITY = 0.01;

interface Transform {
    scale: number;
    x: number;
    y: number;
}

const IDENTITY: Transform = { scale: MIN_SCALE, x: 0, y: 0 };

function clamp(value: number, min: number, max: number) {
    return Math.min(Math.max(value, min), max);
}

/** 可视区域 = 遮罩内的预览留白范围，图片放大后可在其中平移 */
function getViewportSize() {
    return {
        width: Math.max(0, window.innerWidth - PREVIEW_VIEWPORT_INSET_X),
        height: Math.max(0, window.innerHeight - PREVIEW_VIEWPORT_INSET_Y),
    };
}

/**
 * 整张图片随缩放一起变大，可以溢出 1x 时的预览框，但不会被拖出可视区域：
 * 可平移范围 = 图片超出可视区域的一半。图片未超出时锁死居中。
 */
function clampOffset(next: Transform, container: { width: number; height: number }): Transform {
    const viewport = getViewportSize();
    const maxX = Math.max(0, (container.width * next.scale - viewport.width) / 2);
    const maxY = Math.max(0, (container.height * next.scale - viewport.height) / 2);
    return {
        scale: next.scale,
        x: clamp(next.x, -maxX, maxX),
        y: clamp(next.y, -maxY, maxY),
    };
}

export interface ZoomableImageProps {
    src: string;
    alt: string;
    className?: string;
}

/**
 * 图片预览缩放容器：支持 macOS 触控板捏合（wheel + ctrlKey / Safari gesture 事件）、
 * 双指平移、鼠标拖拽和双击切换。放大时整张图片一起变大并可溢出 1x 预览框，
 * 平移范围限制在遮罩内的可视区域中。
 */
export function ZoomableImage({ src, alt, className = '' }: ZoomableImageProps) {
    const containerRef = useRef<HTMLDivElement | null>(null);
    const [transform, setTransform] = useState<Transform>(IDENTITY);
    const [dragging, setDragging] = useState(false);
    // 仅双击/重置走过渡；捏合与拖拽必须即时跟手，否则连续手势会拖尾
    const [smooth, setSmooth] = useState(false);
    const dragOriginRef = useRef<{ pointerX: number; pointerY: number; x: number; y: number } | null>(null);
    // Safari gesturechange 的 event.scale 是相对手势起点的累计值
    const gestureStartScaleRef = useRef(MIN_SCALE);

    // 换图时重置
    useEffect(() => {
        setTransform(IDENTITY);
        setSmooth(false);
    }, [src]);

    const getContainerSize = useCallback(() => {
        const rect = containerRef.current?.getBoundingClientRect();
        return { width: rect?.width ?? 0, height: rect?.height ?? 0 };
    }, []);

    /** 以容器内某点为锚点缩放，保证锚点下的像素不动 */
    const zoomAt = useCallback((nextScaleRaw: number, anchorX: number, anchorY: number) => {
        setTransform((current) => {
            const size = getContainerSize();
            if (!size.width || !size.height) return current;

            const nextScale = clamp(nextScaleRaw, MIN_SCALE, MAX_SCALE);
            if (nextScale === current.scale) return current;
            if (nextScale === MIN_SCALE) return IDENTITY;

            const ratio = nextScale / current.scale;
            return clampOffset(
                {
                    scale: nextScale,
                    x: anchorX - (anchorX - current.x) * ratio,
                    y: anchorY - (anchorY - current.y) * ratio,
                },
                size,
            );
        });
    }, [getContainerSize]);

    // wheel 必须以 passive: false 注册，否则 preventDefault 无效，
    // macOS 会去缩放整个页面而不是图片。React 的 onWheel 是 passive 的。
    useEffect(() => {
        const container = containerRef.current;
        if (!container) return;

        const handleWheel = (event: WheelEvent) => {
            setSmooth(false);
            const rect = container.getBoundingClientRect();
            const anchorX = event.clientX - rect.left - rect.width / 2;
            const anchorY = event.clientY - rect.top - rect.height / 2;

            // 触控板捏合：浏览器把 pinch 映射成 ctrl + wheel
            if (event.ctrlKey) {
                event.preventDefault();
                setTransform((current) => {
                    const nextScale = clamp(
                        current.scale * (1 - event.deltaY * PINCH_SENSITIVITY),
                        MIN_SCALE,
                        MAX_SCALE,
                    );
                    if (nextScale === current.scale) return current;
                    if (nextScale === MIN_SCALE) return IDENTITY;
                    const size = { width: rect.width, height: rect.height };
                    const ratio = nextScale / current.scale;
                    return clampOffset(
                        {
                            scale: nextScale,
                            x: anchorX - (anchorX - current.x) * ratio,
                            y: anchorY - (anchorY - current.y) * ratio,
                        },
                        size,
                    );
                });
                return;
            }

            // 双指平移：仅在放大状态下接管，1x 时交还给页面
            setTransform((current) => {
                if (current.scale <= MIN_SCALE) return current;
                event.preventDefault();
                return clampOffset(
                    { scale: current.scale, x: current.x - event.deltaX, y: current.y - event.deltaY },
                    { width: rect.width, height: rect.height },
                );
            });
        };

        // Safari 专有手势事件（非标准，Chrome 不派发）
        const handleGestureStart = (event: Event) => {
            event.preventDefault();
            gestureStartScaleRef.current = transform.scale;
        };
        const handleGestureChange = (event: Event) => {
            event.preventDefault();
            const gestureScale = (event as Event & { scale?: number }).scale ?? 1;
            zoomAt(gestureStartScaleRef.current * gestureScale, 0, 0);
        };

        container.addEventListener('wheel', handleWheel, { passive: false });
        container.addEventListener('gesturestart', handleGestureStart);
        container.addEventListener('gesturechange', handleGestureChange);
        return () => {
            container.removeEventListener('wheel', handleWheel);
            container.removeEventListener('gesturestart', handleGestureStart);
            container.removeEventListener('gesturechange', handleGestureChange);
        };
    }, [transform.scale, zoomAt]);

    // 拖拽平移：指针可能移出容器，监听挂在 window 上
    useEffect(() => {
        if (!dragging) return;

        const handleMove = (event: PointerEvent) => {
            const origin = dragOriginRef.current;
            if (!origin) return;
            setTransform((current) => clampOffset(
                {
                    scale: current.scale,
                    x: origin.x + (event.clientX - origin.pointerX),
                    y: origin.y + (event.clientY - origin.pointerY),
                },
                getContainerSize(),
            ));
        };
        const handleUp = () => {
            dragOriginRef.current = null;
            setDragging(false);
        };

        window.addEventListener('pointermove', handleMove);
        window.addEventListener('pointerup', handleUp);
        window.addEventListener('pointercancel', handleUp);
        return () => {
            window.removeEventListener('pointermove', handleMove);
            window.removeEventListener('pointerup', handleUp);
            window.removeEventListener('pointercancel', handleUp);
        };
    }, [dragging, getContainerSize]);

    const zoomed = transform.scale > MIN_SCALE;

    return (
        <div
            ref={containerRef}
            className={`relative ${zoomed ? (dragging ? 'cursor-grabbing' : 'cursor-grab') : ''} ${className}`}
            style={{ touchAction: 'none' }}
            onPointerDown={(event) => {
                if (!zoomed || event.button !== 0) return;
                event.preventDefault();
                setSmooth(false);
                dragOriginRef.current = {
                    pointerX: event.clientX,
                    pointerY: event.clientY,
                    x: transform.x,
                    y: transform.y,
                };
                setDragging(true);
            }}
            onDoubleClick={(event) => {
                const rect = containerRef.current?.getBoundingClientRect();
                if (!rect) return;
                setSmooth(true);
                if (zoomed) {
                    setTransform(IDENTITY);
                    return;
                }
                zoomAt(
                    DOUBLE_CLICK_SCALE,
                    event.clientX - rect.left - rect.width / 2,
                    event.clientY - rect.top - rect.height / 2,
                );
            }}
        >
            <img
                src={src}
                alt={alt}
                draggable={false}
                className="block max-h-[var(--preview-max-h)] max-w-[var(--preview-max-w)] select-none object-contain"
                style={{
                    transform: `translate(${transform.x}px, ${transform.y}px) scale(${transform.scale})`,
                    transformOrigin: 'center center',
                    transition: smooth ? 'transform 160ms ease-out' : 'none',
                }}
            />
        </div>
    );
}
