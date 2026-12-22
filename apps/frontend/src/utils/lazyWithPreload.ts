import { lazy } from 'react';
import type { ComponentType, LazyExoticComponent } from 'react';

type IdleCallbackHandle = number;
type IdleCallback = (callback: () => void, options?: { timeout?: number }) => IdleCallbackHandle;
type CancelIdleCallback = (handle: IdleCallbackHandle) => void;

type WindowWithIdleCallback = Window & {
    requestIdleCallback?: IdleCallback;
    cancelIdleCallback?: CancelIdleCallback;
};

const PRELOAD_CONCURRENCY = 2;

export type PreloadableLazyComponent<T extends ComponentType<any>> = LazyExoticComponent<T> & {
    preload: () => Promise<{ default: T }>;
};

export function lazyWithPreload<T extends ComponentType<any>>(
    loadComponent: () => Promise<{ default: T }>,
): PreloadableLazyComponent<T> {
    let componentPromise: Promise<{ default: T }> | null = null;

    const preload = () => {
        componentPromise ??= loadComponent().catch((error) => {
            componentPromise = null;
            throw error;
        });
        return componentPromise;
    };

    const Component = lazy(preload) as PreloadableLazyComponent<T>;
    Component.preload = preload;
    return Component;
}

export function preloadLazyRoutes(
    preloaders: readonly PreloadableLazyComponent<ComponentType<any>>[],
    label = 'route-group',
) {
    const uniquePreloaders = [...new Set(preloaders)];
    let cancelled = false;

    const preloadOne = async (component: PreloadableLazyComponent<ComponentType<any>>, index: number) => {
        const startedAt = performance.now();
        console.info('[frontend][preload] item start', { label, index });
        try {
            await component.preload();
            console.info('[frontend][preload] item done', {
                label,
                index,
                elapsedMs: Math.round(performance.now() - startedAt),
            });
        } catch (error) {
            console.info('[frontend][preload] item failed', { label, index, error });
        }
    };

    const run = () => {
        console.info('[frontend][preload] trigger', {
            label,
            count: uniquePreloaders.length,
            concurrency: PRELOAD_CONCURRENCY,
        });
        let nextIndex = 0;
        const workers = Array.from({ length: Math.min(PRELOAD_CONCURRENCY, uniquePreloaders.length) }, async () => {
            while (!cancelled && nextIndex < uniquePreloaders.length) {
                const index = nextIndex;
                nextIndex += 1;
                await preloadOne(uniquePreloaders[index], index);
            }
        });
        void Promise.all(workers).then(() => {
            if (!cancelled) {
                console.info('[frontend][preload] group done', { label, count: uniquePreloaders.length });
            }
        });
    };

    const scheduleIdle = () => {
        if (cancelled) return;
        const idleWindow = window as WindowWithIdleCallback;
        if (idleWindow.requestIdleCallback && idleWindow.cancelIdleCallback) {
            console.info('[frontend][preload] schedule', {
                label,
                strategy: 'load+requestIdleCallback',
                count: uniquePreloaders.length,
                concurrency: PRELOAD_CONCURRENCY,
            });
            const handle = idleWindow.requestIdleCallback(run, { timeout: 2_000 });
            return () => idleWindow.cancelIdleCallback?.(handle);
        }

        console.info('[frontend][preload] schedule', {
            label,
            strategy: 'load+setTimeout',
            count: uniquePreloaders.length,
            concurrency: PRELOAD_CONCURRENCY,
        });
        const handle = globalThis.setTimeout(run, 500);
        return () => globalThis.clearTimeout(handle);
    };

    let cancelScheduledIdle: (() => void) | undefined;
    const onLoad = () => {
        cancelScheduledIdle = scheduleIdle();
    };

    if (document.readyState === 'complete') {
        cancelScheduledIdle = scheduleIdle();
    } else {
        console.info('[frontend][preload] wait window load', { label, count: uniquePreloaders.length });
        window.addEventListener('load', onLoad, { once: true });
    }

    return () => {
        cancelled = true;
        window.removeEventListener('load', onLoad);
        cancelScheduledIdle?.();
    };
}
