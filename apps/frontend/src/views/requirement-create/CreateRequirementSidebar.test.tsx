import { IterationEditableField } from '@/components/properties/IterationEditableField';
import { createPortal } from 'react-dom';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { PrioritySidebarField, ParticipantRoleRow, BusinessLineEditableRow } from './CreateRequirementSidebar';
vi.mock('@gate/gate-ui', () => ({
    Select: (p: any) => createPortal(<div role="listbox">{p.topSection}<input autoFocus aria-label="选择器" />{p.data.map((o: any) => <button key={o.value} onClick={() => p.onChange(o.value)}>{o.label}</button>)}{!p.data.length && p.nothingFound}</div>, document.body),
    Input: ({ value, onChange, placeholder }: any) => <input value={value} onChange={onChange} placeholder={placeholder} />,
    Avatar: ({ name }: any) => <span>{name}</span>, Checkbox: () => null,
    Tooltip: ({ children }: any) => children,
}));
vi.mock('@/ui', () => ({
    PopupMenu: () => null,
    SidebarUserOptionRow: ({ label, trailing }: any) => <span>{label}{trailing}</span>,
    SidebarUserMultiSelect: (p: any) => createPortal(<div role="listbox"><input autoFocus aria-label="搜索成员" onChange={e => p.onSearchChange(e.target.value)} />{p.data.map((o: any) => <button key={o.value} onClick={() => p.onChange(p.value.includes(o.value) ? p.value.filter((id: string) => id !== o.value) : [...p.value, o.value])}>{o.label}</button>)}{p.nothingFound && !p.data.length && p.nothingFound}{p.footerSection}</div>, document.body),
    SidebarUserSelect: (p: any) => createPortal(<div role="listbox"><input autoFocus aria-label="搜索成员" onChange={e => p.onSearchChange(e.target.value)} />{p.data.map((o: any) => <button key={o.value} onClick={() => p.onChange(o.value)}>{o.label}</button>)}</div>, document.body),
}));
vi.mock('@/components/BusinessLineCascader', () => ({ BusinessLineCascader: () => null }));
vi.mock('@/components/BusinessLineMultiCascader', () => ({ BusinessLineMultiCascader: (p: any) => createPortal(<div role="listbox"><input autoFocus aria-label="业务线搜索" /><button onClick={() => p.onChange(['new'])}>选择业务线</button>{p.footerSection}</div>, document.body) }));
const recentPicks = vi.hoisted(() => ({ items: [] as Array<{ value: string; label: string; avatarUrl?: string }> }));
// 与真实排序一致：不在当前页的「最近选过」人员会被补进下拉
vi.mock('@/ui/useUserPickerOrder', () => ({ useUserPickerOrder: () => ({ recentOptions: recentPicks.items, orderOptions: (items: any[]) => [...new Map([...items, ...recentPicks.items].map(i => [i.value, i])).values()], rememberPicks: () => {} }) }));
describe('新建需求属性选择', () => {
    it('删除角色只调用移除入口，不打开人员选择器或触发外层点击', () => {
        const remove = vi.fn(), outer = vi.fn();
        render(<div onClick={outer}><ParticipantRoleRow roleKey="QC" detailLayout options={[]} onSearch={() => {}} onDelete={remove} /></div>);
        const button = screen.getByRole('button', { name: '删除 QC 角色' });
        expect(button.querySelector('svg')?.getAttribute('width')).toBe('14');
        fireEvent.click(button);
        expect(remove).toHaveBeenCalledTimes(1);
        expect(outer).not.toHaveBeenCalled();
        expect(screen.queryByRole('listbox')).toBeNull();
    });
    it('迭代搜索不混入未匹配的已选项，清空和取消搜索保留当前值', () => {
        const change = vi.fn();
        render(<IterationEditableField value="a" displayValue="Week50" emptyDisplay="选择迭代" placeholder="选择迭代" editable iterationEnabled
            options={[{ value: 'a', label: 'Week50' }, { value: 'b', label: 'Week51' }]} onChange={change} />);
        fireEvent.click(screen.getByRole('button', { name: '选择迭代' }));
        const search = screen.getByPlaceholderText('搜索迭代');
        fireEvent.change(search, { target: { value: '不存在' } });
        expect(screen.getByText('无匹配结果')).toBeTruthy();
        expect(screen.queryByRole('button', { name: 'Week50' })).toBeNull();
        expect(change).not.toHaveBeenCalled();
        fireEvent.change(search, { target: { value: ' week51 ' } });
        expect(screen.getByRole('button', { name: 'Week51' })).toBeTruthy();
        expect(screen.queryByRole('button', { name: 'Week50' })).toBeNull();
        fireEvent.change(search, { target: { value: '' } });
        expect(screen.getByRole('button', { name: 'Week50' })).toBeTruthy();
        fireEvent.keyDown(search, { key: 'Escape' });
        expect(screen.queryByRole('listbox')).toBeNull();
        expect(change).not.toHaveBeenCalled();
        expect(screen.getByRole('button', { name: '选择迭代' }).textContent).toContain('Week50');
    });
    it('必填角色显示标记，已选头像聚焦显示完整姓名，点击仍进入选择', async () => {
        const name = '完整姓名-Codrive-开发团队';
        const { rerender } = render(<ParticipantRoleRow roleKey="PD" detailLayout required selectedIds={['u1']} options={[{ value: 'u1', label: name }]} onSearch={() => {}} />);
        expect(screen.getByText('*')).toBeTruthy();
        fireEvent.focus(screen.getByRole('button', { name: '选择 PD 成员' }));
        await screen.findByRole('dialog', { name: '已选人员 · 共 1 人' });
        expect(screen.getByRole('list', { name: '已选人员' }).textContent).toContain(name);
        fireEvent.click(screen.getByRole('button', { name: '选择 PD 成员' }));
        expect(screen.queryByRole('dialog')).toBeNull(); expect(screen.getByRole('listbox')).toBeTruthy();
        rerender(<ParticipantRoleRow roleKey="PD" detailLayout options={[]} onSearch={() => {}} />);
        expect(screen.queryByText('*')).toBeNull();
    });
    it('Portal 中 Esc 仅关闭优先级，焦点返回且不改变表单', async () => {
        const change = vi.fn(), outer = vi.fn();
        render(<div onKeyDown={outer}><PrioritySidebarField value="P2" onChange={change} /></div>);
        fireEvent.click(screen.getByRole('button', { name: '选择优先级' }));
        fireEvent.keyDown(screen.getByLabelText('选择器'), { key: 'Escape' });
        expect(screen.queryByRole('listbox')).toBeNull(); expect(change).not.toHaveBeenCalled(); expect(outer).not.toHaveBeenCalled();
        await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '选择优先级' })));
    });
    it('选择优先级只回传表单值', () => {
        const change = vi.fn(); render(<PrioritySidebarField value="P2" onChange={change} />);
        fireEvent.click(screen.getByRole('button', { name: '选择优先级' })); fireEvent.click(screen.getByRole('button', { name: '高 P1' }));
        expect(change).toHaveBeenCalledExactlyOnceWith('P1'); expect(screen.queryByRole('listbox')).toBeNull();
    });
    it('人员多选 Esc 回填草稿并清理搜索', async () => {
        const change = vi.fn(), search = vi.fn(), outer = vi.fn();
        render(<div onKeyDown={outer}><ParticipantRoleRow roleKey="PD" options={[{ value: 'u1', label: '测试人员' }]} onSelectedIdsChange={change} onSearch={search} /></div>);
        fireEvent.click(screen.getByRole('button', { name: '选择 PD 成员' })); fireEvent.click(screen.getByRole('button', { name: '测试人员' }));
        expect(change).not.toHaveBeenCalled();
        fireEvent.keyDown(screen.getByLabelText('搜索成员'), { key: 'Escape' });
        expect(screen.queryByRole('listbox')).toBeNull(); expect(search).toHaveBeenLastCalledWith(''); expect(outer).not.toHaveBeenCalled();
        await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '选择 PD 成员' })));
    });
    it('协作业务线 Esc 回填选择', () => {
        const change = vi.fn(); render(<BusinessLineEditableRow label="协作" value={[]} displayValue="" options={[]} multiple placeholder="选择业务线" onChange={change} />);
        fireEvent.click(screen.getByRole('button', { name: '选择协作业务线' })); fireEvent.click(screen.getByRole('button', { name: '选择业务线' }));
        fireEvent.keyDown(screen.getByLabelText('业务线搜索'), { key: 'Escape' }); expect(change).toHaveBeenCalledExactlyOnceWith(['new']); expect(screen.queryByRole('listbox')).toBeNull();
    });
    it('协作业务线关闭才回填，不显示保存取消按钮', () => {
        const change = vi.fn();
        render(<BusinessLineEditableRow label="协作" value={[]} displayValue="" options={[]} multiple placeholder="选择业务线" onChange={change} />);
        fireEvent.click(screen.getByRole('button', { name: '选择协作业务线' }));
        fireEvent.click(screen.getByRole('button', { name: '选择业务线' }));
        expect(change).not.toHaveBeenCalled();
        expect(screen.queryByRole('button', { name: '确定' })).toBeNull();
        fireEvent.keyDown(screen.getByLabelText('业务线搜索'), { key: 'Escape' });
        expect(change).toHaveBeenCalledExactlyOnceWith(['new']);
    });
    it('不可选择的业务线不提供编辑入口', () => {
        render(<BusinessLineEditableRow label="主导" displayValue="" options={[]} disabled placeholder="选择业务线" />);
        expect((screen.getByRole('button', { name: '选择主导业务线' }) as HTMLButtonElement).disabled).toBe(true);
    });
    it('可后补的主导业务线允许清除默认值，必填场景没有清除按钮', () => {
        const change = vi.fn();
        const row = (allowClear: boolean) => <BusinessLineEditableRow label="主导" value="a" displayValue="默认业务线"
            options={[]} placeholder="选择业务线" allowClear={allowClear} onChange={change} />;
        const { rerender } = render(row(false));
        fireEvent.click(screen.getByRole('button', { name: '选择主导业务线' }));
        expect(screen.queryByRole('button', { name: '清除主导业务线' })).toBeNull();
        rerender(row(true));
        const clearButton = screen.getByRole('button', { name: '清除主导业务线' });
        expect(clearButton.previousElementSibling?.classList.contains('relative')).toBe(true);
        fireEvent.pointerDown(clearButton);
        expect(change).toHaveBeenCalledExactlyOnceWith(undefined);
    });
});

it('人员多选关闭回填，未改关闭不回填', () => {
    const change = vi.fn();
    render(<ParticipantRoleRow roleKey="PD" selectedIds={['u1']} options={[{ value: 'u1', label: '原成员' }, { value: 'u2', label: '新成员' }]} onSearch={() => {}} onSelectedIdsChange={change} />);
    fireEvent.click(screen.getByRole('button', { name: '选择 PD 成员' }));
    fireEvent.keyDown(screen.getByLabelText('搜索成员'), { key: 'Escape' });
    expect(change).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '选择 PD 成员' }));
    fireEvent.click(screen.getByRole('button', { name: '新成员' }));
    expect(change).not.toHaveBeenCalled();
    fireEvent.keyDown(screen.getByLabelText('搜索成员'), { key: 'Escape' });
    expect(change).toHaveBeenCalledExactlyOnceWith(['u1', 'u2']);
    expect(screen.queryByRole('listbox')).toBeNull();
});
it('人员加载失败显示重试，不误报无匹配结果', () => {
    const retry = vi.fn();
    render(<ParticipantRoleRow roleKey="PD" options={[]} error onRetry={retry} onSearch={() => {}} />);
    fireEvent.click(screen.getByRole('button', { name: '选择 PD 成员' }));
    expect(screen.getByRole('alert').textContent).toContain('加载失败');
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    expect(retry).toHaveBeenCalledOnce();
});
it('切换人员搜索结果后，草稿仍保留已选人员的完整姓名', () => {
    const change = vi.fn();
    const { rerender } = render(<ParticipantRoleRow roleKey="PD" options={[{ value: 'a', label: '搜索到的长姓名-A' }]} onSearch={() => {}} onSelectedIdsChange={change} />);
    fireEvent.click(screen.getByRole('button', { name: '选择 PD 成员' }));
    fireEvent.click(screen.getByRole('button', { name: '搜索到的长姓名-A' }));
    rerender(<ParticipantRoleRow roleKey="PD" options={[{ value: 'b', label: '另一位人员' }]} onSearch={() => {}} onSelectedIdsChange={change} />);
    expect(screen.getByRole('button', { name: '搜索到的长姓名-A' })).toBeTruthy();
    expect(screen.queryByText('成员信息暂不可用')).toBeNull();
    fireEvent.keyDown(screen.getByLabelText('搜索成员'), { key: 'Escape' });
    expect(change).toHaveBeenCalledExactlyOnceWith(['a']);
});
it('选中只在「最近选过」里的人员，显示真实姓名而不是成员信息暂不可用', () => {
    recentPicks.items = [{ value: 'recent', label: '最近选过的人' }];
    const change = vi.fn();
    try {
        // 任务侧会把已选但不在当前页的人员补成 label=ID 的占位项
        const { rerender } = render(<ParticipantRoleRow roleKey="关注人" options={[{ value: 'a', label: '当前页人员' }]} onSearch={() => {}} onSelectedIdsChange={change} />);
        fireEvent.click(screen.getByRole('button', { name: '选择 关注人 成员' }));
        fireEvent.click(screen.getByRole('button', { name: '最近选过的人' }));
        expect(screen.queryByText('成员信息暂不可用')).toBeNull();
        fireEvent.keyDown(screen.getByLabelText('搜索成员'), { key: 'Escape' });
        expect(change).toHaveBeenCalledExactlyOnceWith(['recent']);
        rerender(<ParticipantRoleRow roleKey="关注人" selectedIds={['recent']} options={[{ value: 'a', label: '当前页人员' }, { value: 'recent', label: 'recent' }]} onSearch={() => {}} onSelectedIdsChange={change} />);
        expect(screen.getByText('最近选过的人')).toBeTruthy();
        expect(screen.queryByText('成员信息暂不可用')).toBeNull();
    } finally {
        recentPicks.items = [];
    }
});
