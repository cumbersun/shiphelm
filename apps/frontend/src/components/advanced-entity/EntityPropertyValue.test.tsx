import { render, screen, fireEvent } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { renderBugSeverityValue, renderBugStatusValue, renderProjectStatusValue, renderBugClientTypeValue } from './entityPropertyCells';
import { TaskPriorityValue, TaskStatusValue, TASK_PRIORITY_OPTIONS } from '@/views/project-space/task-management/TaskPropertyValues';
import { getProjectDetailStatusMeta } from '@/views/project-space/project-manage/detail/ProjectDetailDrawerModel';
import { AppliedFilterItems } from './AppliedFilterItems';

it.each(['planning', 'approved', 'executing', 'closed', 'custom-status'])('project %s follows detail labels and uses an icon value', status => {
    const { container } = render(<>{renderProjectStatusValue(status)}</>);
    expect(screen.getByText(getProjectDetailStatusMeta(status).label)).toBeTruthy();
    expect(container.querySelector('svg')).toBeTruthy();
    expect(container.querySelector('.property-value-weight')).toBeTruthy();
    expect(container.querySelector('[data-variant="status"]')).toBeNull();
});
it('bug values preserve dictionary wording and unknown values instead of substituting priority codes', () => {
    render(<>{renderBugSeverityValue('critical', '严重')}{renderBugSeverityValue('future', '新严重程度')}{renderBugStatusValue('new', '新建')}</>);
    expect(screen.getByText('严重')).toBeTruthy();
    expect(screen.getByText('新严重程度')).toBeTruthy();
    expect(screen.queryByText('P1')).toBeNull();
});
it.each(TASK_PRIORITY_OPTIONS)('task list priority uses detail wording $label', option => {
    render(<TaskPriorityValue value={option.value} />);
    expect(screen.getByText(option.label)).toBeTruthy();
});
it('preserves terminal and unknown task states', () => {
    render(<><TaskStatusValue value="canceled" /><TaskStatusValue value="custom" label="自定义状态" /></>);
    expect(screen.getByText('已取消')).toBeTruthy();
    expect(screen.getByText('自定义状态')).toBeTruthy();
});
it('removing one domain filter leaves mandatory dates and other filters untouched', () => {
    const remove = vi.fn();
    render(<AppliedFilterItems items={[{ key: 'dates', label: '日期', value: '11-03 至 11-10' }, { key: 'source', label: '来源', value: '手工新建', onRemove: remove }]} />);
    fireEvent.click(screen.getByRole('button', { name: '清除来源筛选' }));
    expect(remove).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole('button', { name: '清除日期筛选' })).toBeNull();
    expect(screen.getByText('11-03 至 11-10')).toBeTruthy();
});

it('shows all client values on demand without triggering row navigation', async () => {
    const openRow = vi.fn();
    render(<div onClick={openRow}>{renderBugClientTypeValue(['web', 'ios', 'android'], ['Web', 'iOS', 'Android'])}</div>);
    expect(screen.getByText('Web、iOS')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '查看全部 3 个所属端' }));
    expect(await screen.findByText('Android')).toBeTruthy();
    expect(openRow).not.toHaveBeenCalled();
});
