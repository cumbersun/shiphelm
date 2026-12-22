/**
 * @file src/views/project-space/project-manage/detail/gantt/projectGanttTestEnv.ts
 * @module project-space/project-manage/detail
 * @description jsdom 下渲染 SVAR Gantt 所需的最小 DOM 能力桩（canvas 2d 网格背景、虚拟滚动所需的元素尺寸）
 * @owner miquel-fe
 */
import { act } from '@testing-library/react';
import { vi } from 'vitest';

const STUB_WIDTH = 1000;
const STUB_HEIGHT = 1200;

function stubSvarGanttDom() {
    // jsdom 元素尺寸恒为 0，SVAR 虚拟滚动会不渲染任何行；给出足够大的视口让全部行渲染
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(STUB_WIDTH);
    vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockReturnValue(STUB_WIDTH);
    vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(STUB_HEIGHT);
    vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockReturnValue(STUB_HEIGHT);
    vi.spyOn(Element.prototype, 'getBoundingClientRect').mockReturnValue(
        { x: 0, y: 0, top: 0, left: 0, right: STUB_WIDTH, bottom: STUB_HEIGHT, width: STUB_WIDTH, height: STUB_HEIGHT, toJSON: () => ({}) } as DOMRect,
    );
    // 全局 setup 的 ResizeObserver 桩不会回调；SVAR 只在回调里读取尺寸，observe 后在微任务中回调一次
    vi.stubGlobal('ResizeObserver', class {
        private readonly callback: ResizeObserverCallback;
        constructor(callback: ResizeObserverCallback) { this.callback = callback; }
        observe(target: Element) {
            queueMicrotask(() => this.callback(
                [{ target, contentRect: target.getBoundingClientRect() } as ResizeObserverEntry],
                this as unknown as ResizeObserver,
            ));
        }
        unobserve() {}
        disconnect() {}
    });
    vi.spyOn(HTMLCanvasElement.prototype, 'toDataURL').mockReturnValue('data:,');
    const context = {
        translate: vi.fn(),
        beginPath: vi.fn(),
        moveTo: vi.fn(),
        lineTo: vi.fn(),
        stroke: vi.fn(),
        strokeStyle: '',
    };
    return vi.spyOn(HTMLCanvasElement.prototype, 'getContext')
        .mockImplementation(() => context as unknown as CanvasRenderingContext2D);
}

/** SVAR 的尺寸回调会级联触发多轮布局，等待其稳定后再断言 */
async function flushSvarGanttLayout(rounds = 5) {
    for (let index = 0; index < rounds; index += 1) {
        await act(async () => {});
    }
}

export { stubSvarGanttDom, flushSvarGanttLayout };
