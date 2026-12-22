import { useState } from 'react';
import { expect, test, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { TaskCreateAttributes } from './TaskCreateAttributes';
import { newTaskDraft } from './taskManagementModel';
vi.mock('@/components/advanced-entity/ManagementDatePicker', () => ({
    ManagementDatePicker: ({ 'aria-label': label, zIndex, value, onChange }: any) => <div>
        <button aria-label={label} data-layer={zIndex} onClick={() => onChange(new Date(2026, 8, label === '计划开始' ? 15 : 16))}>选日期</button>
        <button aria-label={`清除${label}`} onClick={() => onChange(null)}>清除</button>
        <span>{value?.getDate()}</span>
    </div>,
}));
function Fixture({ disabled = false }: { disabled?: boolean }) {
    const [value, setValue] = useState(newTaskDraft({ spaceId: 's', userId: 'u', userName: '用户' }));
    return <><TaskCreateAttributes value={value} onChange={setValue} options={{ users: [{value: 'u', label: '用户'}], businessLines: [], iterations: [], canCreate: true }} disabled={disabled} creatorName="用户" /><output>{JSON.stringify([value.startDate, value.endDate])}</output></>;
}
test('开始和完成日期的浮层均高于任务抽屉，并独立回填、清除', () => {
    render(<Fixture />);
    for (const label of ['计划开始', '计划完成']) {
        fireEvent.click(screen.getByLabelText(label));
        const trigger = screen.getByLabelText(label);
        expect(Number(trigger.getAttribute('data-layer'))).toBeGreaterThan(1002);
        fireEvent.click(trigger);
    }
    expect(screen.getByRole('status').textContent).toBe('["2026-09-15","2026-09-16"]');
    fireEvent.click(screen.getByLabelText('计划开始'));
    fireEvent.click(screen.getByLabelText('清除计划开始'));
    expect(screen.getByRole('status').textContent).toBe('[null,"2026-09-16"]');
    fireEvent.click(screen.getByLabelText('计划完成'));
    fireEvent.click(screen.getByLabelText('清除计划完成'));
    expect(screen.getByRole('status').textContent).toBe('[null,null]');
});

test('完整排期默认包含首尾日，并允许人工覆盖且不被后续改期覆盖', () => {
    render(<Fixture />);
    fireEvent.click(screen.getByLabelText('计划开始'));
    fireEvent.click(screen.getByLabelText('计划开始'));
    expect(screen.getByLabelText('预估工时（人天）').querySelector('[title="填写预估工时"]')).toBeTruthy();
    fireEvent.click(screen.getByLabelText('计划完成'));
    fireEvent.click(screen.getByLabelText('计划完成'));
    expect(screen.getByLabelText('预估工时（人天）').textContent).toContain('2');
    fireEvent.click(screen.getByLabelText('预估工时（人天）'));
    fireEvent.change(screen.getByLabelText('预估工时（人天）'), { target: { value: '0.5' } });
    fireEvent.blur(screen.getByLabelText('预估工时（人天）'));
    fireEvent.click(screen.getByLabelText('计划完成'));
    fireEvent.click(screen.getByLabelText('清除计划完成'));
    fireEvent.click(screen.getByLabelText('计划完成'));
    fireEvent.click(screen.getByLabelText('计划完成'));
    expect(screen.getByLabelText('预估工时（人天）').textContent).toContain('0.5');
});

test('预估工时 Esc 取消草稿，Enter 确认', () => {
    render(<Fixture />);
    fireEvent.click(screen.getByLabelText('预估工时（人天）'));
    fireEvent.change(screen.getByRole('spinbutton'), { target: { value: '0.5' } });
    fireEvent.keyDown(screen.getByRole('spinbutton'), { key: 'Escape' });
    expect(screen.getByLabelText('预估工时（人天）').querySelector('[title="填写预估工时"]')).toBeTruthy();
    fireEvent.click(screen.getByLabelText('预估工时（人天）'));
    fireEvent.change(screen.getByRole('spinbutton'), { target: { value: '1.5' } });
    fireEvent.keyDown(screen.getByRole('spinbutton'), { key: 'Enter' });
    expect(screen.getByLabelText('预估工时（人天）').textContent).toContain('1.5');
});

test('禁用时排期和预估工时均不能开始编辑', () => {
    render(<Fixture disabled />);
    for (const label of ['计划开始', '计划完成', '预估工时（人天）']) {
        const trigger = screen.getByRole('button', { name: label });
        expect((trigger as HTMLButtonElement).disabled).toBe(true);
        fireEvent.click(trigger);
    }
    expect(screen.queryByRole('spinbutton')).toBeNull();
    expect(screen.queryByLabelText('清除计划开始')).toBeNull();
});

test('日期菜单 Esc 不提交日期，也不传递给外层抽屉', () => {
    const outer = vi.fn();
    render(<div onKeyDown={outer}><Fixture /></div>);
    fireEvent.click(screen.getByLabelText('计划开始'));
    fireEvent.keyDown(screen.getByLabelText('计划开始'), { key: 'Escape' });
    expect(screen.queryByLabelText('清除计划开始')).toBeNull();
    expect(screen.getByRole('status').textContent).toBe('[null,null]');
    expect(outer).not.toHaveBeenCalled();
});
