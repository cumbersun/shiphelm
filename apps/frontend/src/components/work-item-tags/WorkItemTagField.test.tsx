import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { WorkItemTagField } from './WorkItemTagField';
import userEvent from '@testing-library/user-event';
const api = vi.hoisted(() => ({ save: vi.fn(), lastData: [] as Array<{ value: string }>, tags: [{ id: 'a', name: '现有标签', kind: 'CUSTOM' }, { id: 'b', name: '新标签', kind: 'CUSTOM' }] }));
vi.mock('@/ui', () => ({ Tag: ({ children }: any) => <span>{children}</span> }));
vi.mock('@/api/tagApi', () => ({ useVisibleTagsQuery: () => ({ data: api.tags }), useReplaceWorkItemTagsMutation: () => ({ mutateAsync: api.save, isPending: false }) }));
vi.mock('@gate/gate-ui', () => ({
    Tooltip: ({ children }: any) => children,
    SearchMultiSelect: (p: any) => { api.lastData = p.data; return <>{p.targetComponent({ onClick: p.onDropdownOpen })}{p.dropdownOpened && <div role="listbox" ref={p.optionsRef}>
        <input placeholder={p.searchPlaceholder} onChange={e => p.onSearchChange(e.target.value)} />
        {p.data.filter((o: any) => !p.filter || p.filter(document.querySelector<HTMLInputElement>('input')?.value ?? '', o)).map((o: any) => <button role="option" disabled={o.disabled} key={o.value} aria-selected={p.value.includes(o.value)} onClick={() => p.onChange(p.value.includes(o.value) ? p.value.filter((v: string) => v !== o.value) : [...p.value, o.value])}>{p.renderOption({ option: o, checked: p.value.includes(o.value) })}</button>)}
        <button onClick={p.onDropdownClose}>外部关闭</button>{p.footerSection}</div>}</>; },
}));
function mount() { api.save.mockReset(); render(<WorkItemTagField compact entity="requirement" id="test" spaceId="space" tags={[api.tags[0] as any]} />); fireEvent.click(screen.getByRole('button', { name: '编辑标签' })); }
describe('标签草稿提交', () => {
    it.each(['requirement', 'bug'] as const)('%s 值区无删除入口，通过选项取消后关闭保存', async entity => {
        api.save.mockReset(); api.save.mockResolvedValue({ tags: [api.tags[1]] });
        render(<WorkItemTagField compact entity={entity} id="test" spaceId="space" tags={api.tags as any} />);
        expect(screen.queryByRole('button', { name: /移除标签/ })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '编辑标签' }));
        fireEvent.click(screen.getByRole('option', { name: '现有标签' }));
        expect(api.save).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '外部关闭' }));
        await waitFor(() => expect(api.save).toHaveBeenCalledExactlyOnceWith(['新标签']));
    });
    it('键盘取消选择后保存失败保留草稿，重试可成功', async () => {
        const user = userEvent.setup();
        api.save.mockReset(); api.save.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({ tags: [] });
        render(<WorkItemTagField compact entity="requirement" id="test" spaceId="space" tags={[api.tags[0] as any]} />);
        fireEvent.click(screen.getByRole('button', { name: '编辑标签' }));
        screen.getByRole('option', { name: '现有标签' }).focus();
        await user.keyboard('{Enter}{Escape}');
        expect(await screen.findByRole('alert')).toBeTruthy();
        expect(screen.queryByRole('listbox')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '重试保存' }));
        await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
        expect(api.save).toHaveBeenCalledTimes(2);
        expect(api.save).toHaveBeenLastCalledWith([]);
    });
    it('只读和受限系统标签不提供直接删除入口', () => {
        api.save.mockReset();
        const { rerender } = render(<WorkItemTagField compact readOnly entity="requirement" id="test" spaceId="space" tags={api.tags as any} />);
        expect(screen.queryByRole('button', { name: /移除标签/ })).toBeNull();
        rerender(<WorkItemTagField compact entity="requirement" id="test" spaceId="space" disabledTagCodes={['locked']}
            tags={[{ id: 'sys', name: '系统标签', kind: 'SYSTEM', code: 'locked' } as any]} />);
        expect(screen.queryByRole('button', { name: /移除标签/ })).toBeNull();
        expect(api.save).not.toHaveBeenCalled();
    });
    it.each(['外部关闭', 'Escape'])('%s提交标签草稿', async action => {
        mount(); fireEvent.click(screen.getByRole('option', { name: '新标签' }));
        if (action === 'Escape') fireEvent.keyDown(screen.getByPlaceholderText('搜索/添加标签'), { key: action });
        else fireEvent.click(screen.getByRole('button', { name: action }));
        await waitFor(() => expect(api.save).toHaveBeenCalledExactlyOnceWith(['现有标签', '新标签']));
    });
    it('保存失败保留草稿，重试成功后关闭', async () => {
        mount(); api.save.mockRejectedValueOnce(new Error('network')).mockResolvedValueOnce({ tags: api.tags });
        fireEvent.click(screen.getByRole('option', { name: '新标签' }));
        fireEvent.click(screen.getByRole('button', { name: '外部关闭' }));
        await screen.findByRole('alert');
        expect(screen.queryByRole('listbox')).toBeNull();
        expect(screen.getByRole('button', { name: '编辑标签' }).textContent).toContain('新标签');
        fireEvent.click(screen.getByRole('button', { name: '重试保存' }));
        await waitFor(() => expect(screen.queryByRole('listbox')).toBeNull());
        expect(api.save).toHaveBeenLastCalledWith(['现有标签', '新标签']);
    });
    it('搜索 Enter 不创建，明确选择创建项后关闭才提交', () => {
        mount(); const input = screen.getByPlaceholderText('搜索/添加标签');
        fireEvent.change(input, { target: { value: '待创建' } });
        fireEvent.keyDown(input, { key: 'Enter' });
        expect(api.save).not.toHaveBeenCalled();
        expect(screen.queryByRole('option', { name: '待创建' })).toBeNull();
        fireEvent.click(screen.getByRole('option', { name: '创建「待创建」' }));
        expect(api.save).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '外部关闭' }));
        expect(api.save).toHaveBeenCalledExactlyOnceWith(['现有标签', '待创建']);
    });
    it('搜索部分匹配时，方向键与 Enter 选择已有项，不误创建同名搜索词', () => {
        mount();
        const input = screen.getByPlaceholderText('搜索/添加标签');
        fireEvent.change(input, { target: { value: '新' } });
        fireEvent.keyDown(input, { key: 'Enter' });
        expect(screen.getByRole('option', { name: '新标签' }).getAttribute('aria-selected')).toBe('false');
        fireEvent.keyDown(input, { key: 'ArrowDown' });
        expect(document.activeElement).toBe(screen.getByRole('option', { name: '新标签' }));
        fireEvent.keyDown(document.activeElement!, { key: 'Enter' });
        expect(screen.getByRole('option', { name: '新标签' }).getAttribute('aria-selected')).toBe('true');
        expect(screen.queryByRole('option', { name: '新' })).toBeNull();
        expect(api.save).not.toHaveBeenCalled();
    });
    it('输入法确认不创建、不取消', () => {
        mount();
        const input = screen.getByPlaceholderText('搜索/添加标签');
        fireEvent.change(input, { target: { value: '新' } });
        fireEvent.keyDown(input, { key: 'Enter', isComposing: true });
        fireEvent.keyDown(input, { key: 'Escape', isComposing: true });
        expect(screen.getByRole('listbox')).toBeTruthy();
        expect(api.save).not.toHaveBeenCalled();
    });

    it.each(['requirement', 'bug'] as const)('%s 使用相同的关闭提交语义', async entity => {
        api.save.mockReset(); api.save.mockResolvedValue({ tags: api.tags });
        render(<WorkItemTagField compact entity={entity} id="test" spaceId="space" tags={[]} />);
        fireEvent.click(screen.getByRole('button', { name: '编辑标签' }));
        fireEvent.click(screen.getByRole('option', { name: '新标签' }));
        expect(api.save).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '外部关闭' }));
        await waitFor(() => expect(api.save).toHaveBeenCalledExactlyOnceWith(['新标签']));
    });
    it('保留自定义数量限制，禁用项不进入键盘导航，已选仍可移除', () => {
        api.save.mockReset();
        const tags = Array.from({ length: 10 }, (_, i) => ({ id: `c${i}`, name: `自定义${i}`, kind: 'CUSTOM' as const, createdAt: 0, updatedAt: 0 }));
        render(<WorkItemTagField compact entity="requirement" id="test" spaceId="space" tags={tags} />);
        fireEvent.click(screen.getByRole('button', { name: '编辑标签' }));
        const input = screen.getByPlaceholderText('搜索/添加标签');
        fireEvent.change(input, { target: { value: '新' } });
        expect(screen.queryByRole('option', { name: '创建「新」' })).toBeNull();
        expect((screen.getByRole('option', { name: '新标签' }) as HTMLButtonElement).disabled).toBe(true);
        fireEvent.keyDown(input, { key: 'ArrowDown' });
        expect(document.activeElement).not.toBe(screen.getByRole('option', { name: '新标签' }));
        fireEvent.change(input, { target: { value: '自定义0' } });
        fireEvent.keyDown(input, { key: 'ArrowDown' });
        fireEvent.keyDown(document.activeElement!, { key: ' ' });
        expect(screen.getByRole('option', { name: '自定义0' }).getAttribute('aria-selected')).toBe('false');
        expect(api.save).not.toHaveBeenCalled();
    });
    it('重名标签不提供创建入口，系统禁用规则不变', () => {
        api.save.mockReset();
        render(<WorkItemTagField compact entity="bug" id="test" spaceId="space"
            tags={[{ id: 'sys', name: '系统标签', kind: 'SYSTEM', code: 'locked' } as any]} disabledTagCodes={['locked']} />);
        fireEvent.click(screen.getByRole('button', { name: '编辑标签' }));
        expect((screen.getByRole('option', { name: '系统标签' }) as HTMLButtonElement).disabled).toBe(true);
        fireEvent.change(screen.getByPlaceholderText('搜索/添加标签'), { target: { value: '新标签' } });
        expect(screen.queryByRole('option', { name: '创建「新标签」' })).toBeNull();
    });

});


it('标签保存未返回时立即关闭，后台失败可重试', async () => {
    mount();
    let reject!: (reason: Error) => void;
    const pending = new Promise<unknown>((_, fail) => { reject = fail; });
    api.save.mockImplementationOnce(() => pending).mockResolvedValue({ tags: api.tags });
    fireEvent.click(screen.getByRole('option', { name: '新标签' }));
    fireEvent.click(screen.getByRole('button', { name: '外部关闭' }));
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(screen.queryByText('保存中…')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '编辑标签' }));
    expect(screen.queryByRole('listbox')).toBeNull();
    await act(async () => { reject(new Error('offline')); await pending.catch(() => {}); });
    expect(screen.getByRole('alert')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '重试保存' }));
    await waitFor(() => expect(api.save).toHaveBeenCalledTimes(2));
    expect(api.save.mock.calls[1]).toEqual(api.save.mock.calls[0]);
    expect(screen.queryByRole('listbox')).toBeNull();
});

it.each([true, false])('打开期间分区固定，搜索不重排，重新打开才更新（compact=%s）', async compact => {
    api.save.mockReset();
    api.save.mockResolvedValue({ tags: [api.tags[1]] });
    render(<WorkItemTagField compact={compact} entity="requirement" id="test" spaceId="space" tags={[api.tags[0] as any]} />);
    const open = () => fireEvent.click(screen.getByRole('button', { name: compact ? '编辑标签' : '添加标签' }));
    open();
    const labels = () => screen.getAllByRole('option').map(option => option.textContent);
    const boundary = () => screen.getAllByRole('option').filter(option => option.querySelector('[data-tag-section-start]')).map(option => option.textContent);
    expect(labels()).toEqual(['现有标签', '新标签']);
    expect(boundary()).toEqual(['新标签']);
    fireEvent.click(screen.getByRole('option', { name: '新标签' }));
    expect(screen.getByRole('option', { name: '新标签' }).getAttribute('aria-selected')).toBe('true');
    expect(labels()).toEqual(['现有标签', '新标签']);
    expect(boundary()).toEqual(['新标签']);
    fireEvent.click(screen.getByRole('option', { name: '现有标签' }));
    expect(screen.getByRole('option', { name: '现有标签' }).getAttribute('aria-selected')).toBe('false');
    expect(labels()).toEqual(['现有标签', '新标签']);
    expect(boundary()).toEqual(['新标签']);
    fireEvent.change(screen.getByPlaceholderText('搜索/添加标签'), { target: { value: '现有标签' } });
    expect(labels()).toEqual(['现有标签']);
    expect(api.lastData.map(option => option.value)).toEqual(['a', 'b']); // Gate resolves selected values before filtering.
    expect(boundary()).toEqual([]);
    fireEvent.change(screen.getByPlaceholderText('搜索/添加标签'), { target: { value: '' } });
    expect(labels()).toEqual(['现有标签', '新标签']);
    expect(boundary()).toEqual(['新标签']);
    expect(api.save).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '外部关闭' }));
    await waitFor(() => expect(api.save).toHaveBeenCalledExactlyOnceWith(['新标签']));
    open();
    expect(labels()).toEqual(['新标签', '现有标签']);
    expect(boundary()).toEqual(['现有标签']);
});


it('项目复用标签选择器，关闭后仅调用项目原保存回调；失败可重试', async () => {
    api.save.mockReset();
    const saveProject = vi.fn().mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(undefined);
    render(<WorkItemTagField compact entity="project" id="project" spaceId="space" tags={[api.tags[0] as any]} onSaveNames={saveProject} />);
    fireEvent.click(screen.getByRole('button', { name: '编辑标签' }));
    fireEvent.click(screen.getByRole('option', { name: '新标签' }));
    expect(saveProject).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '外部关闭' }));
    await screen.findByRole('alert');
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(saveProject).toHaveBeenCalledExactlyOnceWith(['现有标签', '新标签']);
    expect(api.save).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '重试保存' }));
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
    expect(saveProject).toHaveBeenLastCalledWith(['现有标签', '新标签']);
    expect(saveProject).toHaveBeenCalledTimes(2);
});
