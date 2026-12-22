import userEvent from '@testing-library/user-event';
import { useState, type ReactNode } from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { RequirementInfoSidebarField } from './RequirementInfoSidebarField';
import { notifyRequirementDetailEditStart } from './requirementDetailEditSession';

// Vendor boundary deliberately delivers callbacks even while disabled.
vi.mock('@gate/gate-ui', () => {
    type Props = { withSearchBox?: boolean; minDropdownHeight?: number; classNames?: { dropdown?: string }; value: string | string[]; data: Array<{ value: string; label: string; disabled?: boolean }>; dropdownOpened: boolean; onDropdownOpen: () => void; onDropdownClose: () => void; onChange: (value: string | string[]) => void; footerSection?: ReactNode; targetComponent: (p: { onClick: () => void }) => ReactNode; };
    const Menu = ({ multiple = false, ...props }: Props & { multiple?: boolean }) => <>
        {props.targetComponent({ onClick: () => props.dropdownOpened ? props.onDropdownClose() : props.onDropdownOpen() })}
        {props.dropdownOpened && <div role="listbox" className={props.classNames?.dropdown} data-searchable={String(props.withSearchBox)} data-min-height={props.minDropdownHeight}>
            {props.data.map((item) => <button key={item.value} role="option" disabled={item.disabled} onClick={() => {
                const current = Array.isArray(props.value) ? props.value : [];
                props.onChange(multiple ? current.includes(item.value) ? current.filter((v) => v !== item.value) : [...current, item.value] : item.value);
            }}>{item.label}</button>)}
            <button onClick={() => props.onChange(multiple ? [] : '')}>清空</button>
            {props.footerSection}
        </div>}
    </>;
    return { Tooltip: ({ children }: { children: ReactNode }) => <>{children}</>, SearchSelect: Menu, SearchMultiSelect: (p: Props) => <Menu {...p} multiple />, Empty: ({ label }: { label: string }) => <span>{label}</span> };
});

function Field({ field = 'clientTypes', initial = ['web'], onSave = vi.fn(), readOnly = false }: {
    field?: 'clientTypes' | 'complexity' | 'requirementType'; initial?: string | string[];
    onSave?: (v: string | string[]) => unknown; readOnly?: boolean;
}) {
    const [value, setValue] = useState(initial);
    return <RequirementInfoSidebarField field={field} value={value} readOnly={readOnly} onSave={async (next) => { await onSave(next); setValue(next); }} />;
}

describe('三个基本信息属性独立编辑', () => {
    it('少量枚举不占搜索高度，方向键只移动焦点，Esc不保存', async () => {
        const onSave = vi.fn();
        const scroll = vi.fn();
        render(<Field onSave={onSave} />);
        fireEvent.click(screen.getByRole('button', { name: '编辑所属端' }));
        screen.getAllByRole('option').forEach(option => { option.scrollIntoView = scroll; });
        expect(screen.getByRole('listbox').getAttribute('data-searchable')).toBe('false');
        expect(screen.getByRole('listbox').getAttribute('data-min-height')).toBe('0');
        const web = screen.getByRole('option', { name: 'Web' });
        web.focus();
        fireEvent.keyDown(web, { key: 'ArrowDown' });
        expect(document.activeElement).toBe(screen.getByRole('option', { name: 'APP' }));
        fireEvent.keyDown(document.activeElement!, { key: 'End' });
        expect(document.activeElement).toBe(screen.getByRole('option', { name: '服务端' }));
        fireEvent.keyDown(document.activeElement!, { key: 'Escape' });
        expect(screen.queryByRole('listbox')).toBeNull();
        expect(onSave).not.toHaveBeenCalled();
        await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '编辑所属端' })));
    });
    it('分类选项较多时继续保留搜索', () => {
        render(<Field field="requirementType" initial="其它" />);
        fireEvent.click(screen.getByRole('button', { name: '编辑分类' }));
        expect(screen.getByRole('listbox').getAttribute('data-searchable')).toBe('true');
    });
    it.each([['requirementType', '分类', '其它', '交易产品/订单/策略'], ['complexity', '复杂度', 'L2', 'L3 跨端/跨系统级']] as const)('%s选择即保存，单字段未改不提交', async (field, label, initial, option) => {
        const onSave = vi.fn();
        render(<Field field={field} initial={initial} onSave={onSave} />);
        fireEvent.click(screen.getByRole('button', { name: `编辑${label}` }));
        fireEvent.click(screen.getByRole('option', { name: field === 'complexity' ? 'L2 功能/规则级' : initial }));
        expect(onSave).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: `编辑${label}` }));
        fireEvent.click(screen.getByRole('option', { name: field === 'requirementType' ? option.split('/').join(' / ') : option }));
        await waitFor(() => expect(onSave).toHaveBeenCalledExactlyOnceWith(field === 'complexity' ? 'L3' : option));
        expect(screen.queryByRole('listbox')).toBeNull();
    });
    it('所属端关闭保存，禁止清空，未改不提交', async () => {
        const onSave = vi.fn();
        render(<Field onSave={onSave} />);
        fireEvent.click(screen.getByRole('button', { name: '编辑所属端' }));
        act(() => notifyRequirementDetailEditStart());
        expect(onSave).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '编辑所属端' }));
        fireEvent.click(screen.getByRole('option', { name: 'APP' }));
        expect(onSave).not.toHaveBeenCalled();
        fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
        await waitFor(() => expect(onSave).toHaveBeenCalledExactlyOnceWith(['web', 'APP']));
        fireEvent.click(screen.getByRole('button', { name: '编辑所属端' }));
        fireEvent.click(screen.getByRole('button', { name: '清空' }));
        act(() => notifyRequirementDetailEditStart());
        expect(onSave).toHaveBeenCalledTimes(1);
        expect(screen.getByRole('button', { name: '编辑所属端' }).parentElement?.textContent).toMatch(/Web.*APP/);
    });
    it.each([['requirementType', '分类', '其它'], ['complexity', '复杂度', 'L2']] as const)('%s拒绝空值回调且保留原值', (field, label, initial) => {
        const onSave = vi.fn();
        render(<Field field={field} initial={initial} onSave={onSave} />);
        fireEvent.click(screen.getByRole('button', { name: `编辑${label}` }));
        fireEvent.click(screen.getByRole('button', { name: '清空' }));
        act(() => notifyRequirementDetailEditStart());
        expect(onSave).not.toHaveBeenCalled();
        expect(screen.getByRole('button', { name: `编辑${label}` }).textContent).toContain(initial);
    });
    it('所属端不能取消最后一项，但可先添加再替换原选项', async () => {
        const onSave = vi.fn();
        render(<Field onSave={onSave} />);
        fireEvent.click(screen.getByRole('button', { name: '编辑所属端' }));
        fireEvent.click(screen.getByRole('option', { name: 'Web' }));
        expect(screen.getByRole('button', { name: '编辑所属端' }).parentElement?.textContent).toContain('Web');
        fireEvent.click(screen.getByRole('option', { name: 'APP' }));
        fireEvent.click(screen.getByRole('option', { name: 'Web' }));
        fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
        await waitFor(() => expect(onSave).toHaveBeenCalledExactlyOnceWith(['APP']));
    });
    it.each([
        ['requirementType', '分类', '', '其它', '其它'],
        ['complexity', '复杂度', '', 'L2 功能/规则级', 'L2'],
        ['clientTypes', '所属端', [], 'Web', ['web']],
    ] as const)('%s历史空值可首次填写', async (field, label, initial, option, expected) => {
        const onSave = vi.fn();
        render(<Field field={field} initial={Array.isArray(initial) ? [...initial] : initial as string} onSave={onSave} />);
        fireEvent.click(screen.getByRole('button', { name: `编辑${label}` }));
        act(() => notifyRequirementDetailEditStart());
        expect(onSave).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: `编辑${label}` }));
        fireEvent.click(screen.getByRole('option', { name: field === 'requirementType' ? option.split('/').join(' / ') : option }));
        if (field === 'clientTypes') fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
        await waitFor(() => expect(onSave).toHaveBeenCalledExactlyOnceWith(expected));
    });
    it('Esc提交草稿且不冒泡，冻结时不能打开', async () => {
        const onSave = vi.fn(); const close = vi.fn();
        const view = render(<div onKeyDown={close}><Field onSave={onSave} /></div>);
        fireEvent.click(screen.getByRole('button', { name: '编辑所属端' }));
        fireEvent.click(screen.getByRole('option', { name: 'APP' }));
        fireEvent.keyDown(screen.getByRole('option', { name: 'APP' }), { key: 'Escape' });
        expect(close).not.toHaveBeenCalled(); await waitFor(() => expect(onSave).toHaveBeenCalledExactlyOnceWith(['web', 'APP']));
        expect(screen.getByRole('button', { name: '编辑所属端' }).parentElement?.textContent).toContain('APP');
        view.unmount(); render(<Field readOnly />);
        expect((screen.getByRole('button', { name: '编辑所属端' }) as HTMLButtonElement).disabled).toBe(true);
    });
    it('保存失败保留草稿，继续修改可重试', async () => {
        const onSave = vi.fn().mockRejectedValueOnce(new Error('failed')).mockResolvedValueOnce(undefined);
        render(<Field onSave={onSave} />);
        fireEvent.click(screen.getByRole('button', { name: '编辑所属端' }));
        fireEvent.click(screen.getByRole('option', { name: 'APP' }));
        fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
        await screen.findByRole('alert');
        expect(screen.getByRole('button', { name: '编辑所属端' }).parentElement?.textContent).toMatch(/Web.*APP/);
        expect(screen.queryByRole('listbox')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '编辑所属端' }));
        fireEvent.click(screen.getByRole('option', { name: '服务端' }));
        fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
        await waitFor(() => expect(onSave).toHaveBeenLastCalledWith(['web', 'APP', 'BE']));
        expect(screen.queryByRole('alert')).toBeNull();
    });
    it('未知历史端可取消，取消后不再提供未知选项', async () => {
        const onSave = vi.fn(); render(<Field initial={['legacy-client']} onSave={onSave} />);
        fireEvent.click(screen.getByRole('button', { name: '编辑所属端' }));
        fireEvent.click(screen.getByRole('option', { name: 'Web' }));
        fireEvent.click(screen.getByRole('option', { name: 'legacy-client' }));
        expect(screen.queryByRole('option', { name: 'legacy-client' })).toBeNull();
        fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
        await waitFor(() => expect(onSave).toHaveBeenCalledExactlyOnceWith(['web']));
    });
});

it.each(['outside', 'switch', 'escape'])('多选 %s 关闭提交一次，Esc 返回编辑按钮', async close => {
    const onSave = vi.fn(); const user = userEvent.setup();
    render(<Field onSave={onSave} />);
    await user.click(screen.getByRole('button', { name: '编辑所属端' }));
    expect(screen.queryByRole('button', { name: '保存' })).toBeNull();
    expect(screen.queryByRole('button', { name: '取消' })).toBeNull();
    await user.click(screen.getByRole('option', { name: 'APP' }));
    expect(onSave).not.toHaveBeenCalled();
    if (close === 'outside') await user.click(screen.getByRole('button', { name: '编辑所属端' }));
    if (close === 'switch') act(() => notifyRequirementDetailEditStart());
    if (close === 'escape') await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('listbox')).toBeNull());
    expect(onSave).toHaveBeenCalledExactlyOnceWith(['web', 'APP']);
    if (close === 'escape') await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '编辑所属端' })));
});

it('分类 Esc 恢复焦点，输入法候选 Esc 不关闭菜单', async () => {
    const user = userEvent.setup(); const onSave = vi.fn();
    render(<Field field="requirementType" initial="其它" onSave={onSave} />);
    await user.click(screen.getByRole('button', { name: '编辑分类' }));
    const option = screen.getByRole('option', { name: '其它' });
    fireEvent.keyDown(option, { key: 'Escape', isComposing: true });
    expect(screen.getByRole('listbox')).toBeTruthy();
    fireEvent.keyDown(option, { key: 'Escape' });
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '编辑分类' })));
    expect(onSave).not.toHaveBeenCalled();
});

it('保存期间立即关闭且不显示保存中，防止重复提交', async () => {
    let resolve: () => void = () => {}; const onSave = vi.fn(() => new Promise<void>(done => { resolve = done; }));
    render(<Field onSave={onSave} />);
    fireEvent.click(screen.getByRole('button', { name: '编辑所属端' }));
    fireEvent.click(screen.getByRole('option', { name: 'APP' }));
    fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(screen.queryByText('保存中…')).toBeNull();
    expect(screen.queryByRole('button', { name: '取消' })).toBeNull();
    act(() => notifyRequirementDetailEditStart());
    fireEvent.click(screen.getByRole('button', { name: '编辑所属端' }));
    expect(onSave).toHaveBeenCalledTimes(1);
    await act(async () => resolve());
    expect(screen.queryByRole('listbox')).toBeNull();
});


it('编辑所属端时不叠加完整明细预览，未改关闭不提交', async () => {
    const user = userEvent.setup();
    const onSave = vi.fn();
    const width = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(100);
    const bounds = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
        return { width: this.hasAttribute('data-measure-count') ? 24 : 40, height: 20, x: 0, y: 0, top: 0, left: 0, right: 40, bottom: 20, toJSON() {} };
    });
    try {
        render(<Field initial={['web', 'APP', 'H5', 'BE']} onSave={onSave} />);
        await user.click(screen.getByRole('button', { name: '查看全部所属端，共 4 项' }));
        expect(screen.getByRole('dialog', { name: '所属端 · 4' })).toBeTruthy();
        await user.keyboard('{Escape}');
        await user.click(screen.getByRole('button', { name: '编辑所属端' }));
        const trigger = screen.getByRole('button', { name: '编辑所属端' });
        fireEvent.focus(trigger);
        fireEvent.mouseEnter(trigger.querySelector('.requirement-multi-cell')!);
        await act(async () => { await new Promise(resolve => setTimeout(resolve, 220)); });
        expect(screen.getByRole('listbox')).toBeTruthy();
        expect(screen.queryByRole('dialog', { name: '所属端 · 4' })).toBeNull();
        fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
        expect(screen.queryByRole('listbox')).toBeNull();
        expect(onSave).not.toHaveBeenCalled();
    } finally { width.mockRestore(); bounds.mockRestore(); }
});

it('所属端浮层删除直接保存且不能删除最后一项', async () => {
    const width = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(1);
    const rect = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({ width: 40 } as DOMRect);
    const onSave = vi.fn();
    render(<Field initial={['web', 'APP']} onSave={onSave} />);
    fireEvent.click(screen.getByRole('button', { name: '查看全部所属端，共 2 项' }));
    fireEvent.click(screen.getByRole('button', { name: '移除所属端：APP' }));
    await waitFor(() => expect(onSave).toHaveBeenCalledExactlyOnceWith(['web']));
    expect(screen.queryByRole('listbox')).toBeNull();
    expect((screen.getByRole('button', { name: '移除所属端：Web' }) as HTMLButtonElement).disabled).toBe(true);
    width.mockRestore(); rect.mockRestore();
});
