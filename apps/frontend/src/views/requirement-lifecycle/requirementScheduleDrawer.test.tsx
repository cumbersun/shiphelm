import { render } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { gantt } from 'dhtmlx-gantt';
import { RequirementScheduleGantt } from './RequirementScheduleGantt';
import type { RequirementScheduleGanttModel } from './RequirementScheduleGanttModel';

vi.mock('dhtmlx-gantt', () => ({ gantt: {
    config: { types: { project: 'project' } }, templates: {},
    init: vi.fn(), clearAll: vi.fn(), parse: vi.fn(), render: vi.fn(),
    setSizes: vi.fn(), showDate: vi.fn(), detachEvent: vi.fn(),
    attachEvent: vi.fn((name: string) => name),
} }));

const model = { nodes: [], tasks: [], links: [], taskCount: 1 } as unknown as RequirementScheduleGanttModel;
afterEach(() => { vi.unstubAllGlobals(); vi.clearAllMocks(); });

it('keeps drawer scrolling inside the chart, resizes with its host, and disconnects on close', () => {
    let resize: () => void = () => {};
    const disconnect = vi.fn();
    const observe = vi.fn();
    vi.stubGlobal('ResizeObserver', class {
        constructor(callback: () => void) { resize = callback; }
        observe = observe;
        disconnect = disconnect;
    });
    const { unmount } = render(<RequirementScheduleGantt model={model} fillContainer />);
    expect(gantt.config.autosize).toBe(false);
    expect(observe).toHaveBeenCalledOnce();
    resize();
    expect(gantt.setSizes).toHaveBeenCalled();
    unmount();
    expect(disconnect).toHaveBeenCalledOnce();
    expect(gantt.detachEvent).toHaveBeenCalled();
});

it('preserves auto-height for existing embedded usage and the controlled time scale', () => {
    const { rerender } = render(<RequirementScheduleGantt model={model} scale="week" />);
    expect(gantt.config.autosize).toBe('y');
    expect(gantt.config.scales?.[0].unit).toBe('week');
    rerender(<RequirementScheduleGantt model={model} scale="month" />);
    expect(gantt.config.scales?.[0].unit).toBe('month');
});

it('reuses the node palette after seven groups so long schedules keep visible bars', () => {
    const date = new Date(2026, 8, 14);
    const nodes = Array.from({ length: 8 }, (_, index) => ({
        id: `node:${index}`, title: `节点 ${index}`, startDate: date, endDate: date,
        progress: 0, completedCount: 0, taskCount: 1,
    }));
    render(<RequirementScheduleGantt model={{ ...model, nodes } as RequirementScheduleGanttModel} />);
    const calls = vi.mocked(gantt.parse).mock.calls;
    const data = calls[calls.length - 1]?.[0] as { data: Array<{ colorIndex: number }> };
    expect(data.data[7].colorIndex).toBe(0);
});
