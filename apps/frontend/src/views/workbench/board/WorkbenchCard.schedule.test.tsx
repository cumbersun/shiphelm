import { forwardRef, useImperativeHandle } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import type { BoardCard } from '@/api/workbenchApi';
import { patchWorkbenchWorkItem } from '@/api/workbenchApi';
import { request } from '@/utils/request';
import { WorkbenchCard } from './WorkbenchCard';

vi.mock('@/api/requirementApi', () => ({ useUsersQuery: () => ({ data: { list: [] } }) }));
vi.mock('@/ui/DatePicker', () => ({
    DateRangePickerDesktop: forwardRef((props: any, ref) => {
        useImperativeHandle(ref, () => ({ closeDropdown() {} }));
        return <div>{props.targetComponent({ 'data-dropdown-open': false })}
            <button onClick={() => props.onChange([new Date(2026, 9, 13), new Date(2026, 9, 13)])}>选择 10/13</button>
            {props.footerSection}
        </div>;
    }),
}));

const originalAdapter = request.defaults.adapter;
afterEach(() => { request.defaults.adapter = originalAdapter; });

test.each([undefined, 'independent'] as const)('普通/独立任务（source=%s）保留东八区起止日期编辑，UTC 响应回显同日且版本号不转换', async (source) => {
    const bodies: unknown[] = [];
    const card: BoardCard = {
        id: 'work-1', title: '排期任务', priority: 'P2', kind: 'task', status: 'pending', hasMaterials: false,
        assignee: { id: 'user', name: '经办人' }, updatedAt: '2026-10-13T02:03:04.123456Z',
        scheduleStart: '2026-10-12T16:00:00Z', scheduleEnd: '2026-10-13T15:59:59Z',
        source, taskKind: source === 'independent' ? 'operation' : 'delivery',
    };
    request.defaults.adapter = async config => {
        expect(config.url).toBe('/api/work-items/work-1');
        bodies.push(JSON.parse(config.data));
        return { config, status: 200, statusText: 'OK', headers: {}, data: { id: card.id, updatedAt: card.updatedAt } };
    };
    render(<WorkbenchCard card={card} users={[]} onOpen={() => undefined} onTitleChange={() => undefined}
        onAssigneeChange={async () => undefined} onScheduleChange={(current, start, end) => patchWorkbenchWorkItem(current.id, {
            planned_start_at: start ?? null, planned_end_at: end ?? null, expected_updated_at: current.updatedAt,
        })} />);
    expect(screen.getByText('10/13-10/13')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '选择 10/13' }));
    await waitFor(() => expect(bodies).toEqual([{
        planned_start_at: '2026-10-13T00:00:00+08:00', planned_end_at: '2026-10-13T23:59:59+08:00', expected_updated_at: card.updatedAt,
    }]));
    await waitFor(() => expect((screen.getByRole('button', { name: '未排期' }) as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(screen.getByRole('button', { name: '未排期' }));
    await waitFor(() => expect(bodies[1]).toEqual({ planned_start_at: null, planned_end_at: null, expected_updated_at: card.updatedAt }));
});
