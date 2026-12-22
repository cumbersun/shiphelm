import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import dayjs from 'dayjs';
import { request } from '@/utils/request';
import type { Requirement, WorkItem } from '@/types/requirementWorkflow';
import { TaskReleaseFields } from './TaskReleaseFields';
import { WorkItemExecutionSidebarV5 } from './work-item-execution-v5/WorkItemExecutionSidebarV5';

vi.mock('@/ui', () => ({ SidebarUserOptionRow: () => null, SidebarUserSelect: () => null }));
vi.mock('antd', async importOriginal => ({
    ...await importOriginal<typeof import('antd')>(),
    DatePicker: (props: any) => <input aria-label="截止时间" value={props.value?.format('YYYY-MM-DD') ?? ''}
        onChange={event => props.onChange(event.target.value ? dayjs(event.target.value) : null)} />,
}));
vi.mock('@/api/requirementApi', async importOriginal => ({
    ...await importOriginal<typeof import('@/api/requirementApi')>(),
    useUsersQuery: () => ({ data: { list: [] } }),
}));
vi.mock('./TaskManagementPanelV5', () => ({
    AssigneeScheduleRangePicker: (props: any) => <div>
        <span>{props.value?.map((date: any) => date.format('YYYY-MM-DD')).join(' - ')}</span>
        <button onClick={() => { props.onChange([dayjs('2026-10-13'), dayjs('2026-10-13')]); props.onClose(); }}>选择同日排期</button>
        <button onClick={() => { props.onChange(null); props.onClose(); }}>清空排期</button>
    </div>,
}));

const originalAdapter = request.defaults.adapter;
const bodies: Record<string, unknown>[] = [];
const item: WorkItem = {
    id: 'work-1', requirementId: 'req-1', requirementNodeId: 'node-1', nodeTitle: '需求发布', workItemType: 'requirement', assigneeName: '经办人',
    title: '发布任务', status: 'pending', releaseTag: 'SERVER',
    plannedStartAt: '2026-09-22T16:00:00Z', plannedEndAt: '2026-10-13T15:59:59Z',
};

beforeEach(() => {
    bodies.length = 0;
    // 使用真实 mutation 和 Axios JSON 序列化，仅在 HTTP 传输边界替换后端。
    request.defaults.adapter = async config => {
        expect(config.method).toBe('patch');
        expect(config.url).toBe('/api/work-items/work-1');
        bodies.push(JSON.parse(config.data));
        return { config, status: 200, statusText: 'OK', headers: {}, data: { code: 0, data: item } };
    };
});
afterEach(() => { request.defaults.adapter = originalAdapter; });

function renderWithQueryClient(children: React.ReactNode) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    return render(<QueryClientProvider client={client}>{children}</QueryClientProvider>);
}

test('发布详情经真实请求序列化提交东八区日始/日末，UTC 回显不跨日，清空仍传 null', async () => {
    renderWithQueryClient(<TaskReleaseFields item={item} />);
    expect((screen.getByLabelText('截止时间') as HTMLInputElement).value).toBe('2026-10-13');
    fireEvent.change(screen.getByLabelText('截止时间'), { target: { value: '2026-10-14' } });
    await waitFor(() => expect(bodies).toEqual([{ planned_start_at: '2026-10-14T00:00:00+08:00', planned_end_at: '2026-10-14T23:59:59+08:00' }]));
    await waitFor(() => expect((screen.getByLabelText('截止时间') as HTMLInputElement).value).toBe('2026-10-14'));
    fireEvent.change(screen.getByLabelText('截止时间'), { target: { value: '' } });
    await waitFor(() => expect(bodies[1]).toEqual({ planned_start_at: null, planned_end_at: null }));
});

test('任务详情回显不跨日，编辑与清空排期按真实 PATCH 请求保存', async () => {
    const requirement = { id: 'req-1', title: '所属需求', priority: 'P2' } as Requirement;
    renderWithQueryClient(<WorkItemExecutionSidebarV5 requirement={requirement} workItem={{ ...item, nodeTitle: '开发', estimateDays: null }} onOpenRequirement={() => undefined} />);
    expect(screen.getByRole('button', { name: '编辑排期' }).textContent).toContain('09/23-10/13');
    fireEvent.click(screen.getByRole('button', { name: '编辑排期' }));
    expect(screen.getByText('2026-09-23 - 2026-10-13')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '选择同日排期' }));
    await waitFor(() => expect(bodies).toEqual([{ planned_start_at: '2026-10-13T00:00:00+08:00', planned_end_at: '2026-10-13T23:59:59+08:00', estimate_days: 1 }]));
    await waitFor(() => expect((screen.getByRole('button', { name: '编辑排期' }) as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(screen.getByRole('button', { name: '编辑排期' }));
    fireEvent.click(screen.getByRole('button', { name: '清空排期' }));
    await waitFor(() => expect(bodies[1]).toEqual({ planned_start_at: null, planned_end_at: null }));
});
