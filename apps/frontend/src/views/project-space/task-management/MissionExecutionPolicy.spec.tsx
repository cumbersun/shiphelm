import { expect, test } from 'vitest';
import { render, screen } from '@testing-library/react';
import { MissionLocalToolsButton } from './MissionLocalToolsButton';
import { missionExecutionDisabledReason, type IndependentTask, type TaskContext } from './taskManagementModel';

const context = { userId: 'owner' } as TaskContext;
const task = { id: 'mission', title: '普通临时任务', assigneeId: 'owner', status: 'pending' } as IndependentTask;
test.each([
    [task, context, false, ''],
    [task, context, true, '请先保存任务修改'],
    [{ ...task, status: 'completed' }, context, false, '任务已完成'],
    [{ ...task, status: 'canceled' }, context, false, '任务已取消'],
    [task, { ...context, userId: '' }, false, '当前用户未登录'],
    [{ ...task, assigneeId: '' }, context, false, '未分配负责人'],
    [task, { ...context, userId: 'other' }, false, '非本人任务，无法执行'],
] as const)('Mission 执行权限与本地工具保持一致 %#', (value, actor, busy, reason) => {
    expect(missionExecutionDisabledReason(value, actor, busy)).toBe(reason);
    render(<MissionLocalToolsButton task={value} context={actor} busy={busy} />);
    expect((screen.getByRole('button', { name: '本地工具' }) as HTMLButtonElement).disabled).toBe(Boolean(reason));
});
