import { useState } from 'react';
import { fireEvent, render, screen } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
import { TaskAttributeFields } from './TaskAttributeFields';
import { newTaskDraft } from './taskManagementModel';
vi.mock('@/ui/PropertyMembersPreview', () => ({ PropertyMembersPreview: ({ children }: any) => <div className="w-full">{children}</div> }));
vi.mock('@/ui/SidebarUserSelect', () => {
    const picker = (multiple: boolean) => (props: any) => <div data-testid={multiple ? 'followers-picker' : 'assignee-picker'} data-width={props.popoverWidth}>
        {props.targetComponent?.({ onClick: props.onDropdownOpen, dropdownOpened: false })}
        <input aria-label={props.searchPlaceholder} onChange={event => props.onSearchChange(event.target.value)} />
        <select aria-label={props['aria-label']} multiple={multiple} value={props.value} disabled={props.disabled} onChange={event => props.onChange(multiple ? Array.from(event.target.selectedOptions).map(option => option.value) : event.target.value)} onBlur={props.onDropdownClose}>
            {props.data.map((item: any) => <option key={item.value} value={item.value}>{item.label}</option>)}
        </select>
    </div>;
    return { SidebarUserSelect: picker(false), SidebarUserMultiSelect: picker(true), SidebarUserOptionRow: () => null, SidebarUserOptionCheck: () => null };
});
test('详情经办人与关注人使用独立搜索框和固定宽度人员弹层，选择后回写 ID', () => {
    const search = vi.fn();
    const change = vi.fn();
    function Harness() {
        const [value, setValue] = useState(newTaskDraft({ spaceId: 's', userId: 'me', userName: '我' }));
        return <TaskAttributeFields value={value} onChange={next => { setValue(next); change(next); }} creatorName="我" onPeopleSearch={search} options={{ canCreate: true, businessLines: [], iterations: [], users: [{ value: 'me', label: '我' }, { value: 'other', label: '其他成员' }] }} />;
    }
    render(<Harness />);
    fireEvent.change(screen.getByLabelText('搜索经办人'), { target: { value: '其他' } });
    expect(search).toHaveBeenLastCalledWith('其他');
    expect(screen.getByTestId('assignee-picker').getAttribute('data-width')).toBe('min(340px, calc(100vw - 32px))');
    fireEvent.change(screen.getByLabelText('经办人 *'), { target: { value: 'other' } });
    expect(change).toHaveBeenLastCalledWith(expect.objectContaining({ assigneeId: 'other' }));
    fireEvent.change(screen.getByLabelText('搜索关注人'), { target: { value: '我' } });
    expect(search).toHaveBeenLastCalledWith('我');
    expect(screen.getByTestId('followers-picker').getAttribute('data-width')).toBe('min(340px, calc(100vw - 32px))');
    fireEvent.click(screen.getByRole('button', { name: '选择关注人' }));
    change.mockClear();
    const followers = screen.getByLabelText('关注人') as HTMLSelectElement;
    followers.options[1].selected = true;
    fireEvent.change(followers);
    expect(change).not.toHaveBeenCalled();
    fireEvent.blur(followers);
    expect(change).toHaveBeenLastCalledWith(expect.objectContaining({ followerIds: ['other'] }));
    expect(search).toHaveBeenLastCalledWith('');
});

test('关注人触发按钮覆盖整个属性值区域，包括头像之外的空白', () => {
    render(<TaskAttributeFields value={newTaskDraft({ spaceId: 's', userId: 'me', userName: '我' })} onChange={() => {}} creatorName="我" options={{ canCreate: true, businessLines: [], iterations: [], users: [] }} />);
    const trigger = screen.getByRole('button', { name: '选择关注人' });
    expect(trigger.className).toContain('w-full');
    expect(trigger.className).toContain('px-2');
    expect(trigger.closest('[data-testid="followers-picker"]')?.parentElement?.className).toContain('w-full');
});

test('关注人搜索浮层中的 Esc 提交一次草稿并阻止外层关闭', () => {
    const change = vi.fn();
    const outer = vi.fn();
    render(<div onKeyDown={outer}><TaskAttributeFields value={newTaskDraft({ spaceId: 's', userId: 'me', userName: '我' })} onChange={change} creatorName="我" options={{ canCreate: true, businessLines: [], iterations: [], users: [{value:'other',label:'其他成员'}] }} /></div>);
    fireEvent.click(screen.getByRole('button', {name:'选择关注人'}));
    const select = screen.getByLabelText('关注人') as HTMLSelectElement;
    select.options[0].selected = true;
    fireEvent.change(select);
    expect(change).not.toHaveBeenCalled();
    fireEvent.keyDown(screen.getByLabelText('搜索关注人'), {key:'Escape'});
    fireEvent.blur(select);
    expect(change).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({followerIds:['other']}));
    expect(outer).not.toHaveBeenCalled();
});

test('预估工时 Esc 取消本地输入，不保存也不关闭外层详情', () => {
    const change = vi.fn(); const outer = vi.fn();
    render(<div onKeyDown={outer}><TaskAttributeFields value={{...newTaskDraft({spaceId:'s',userId:'me',userName:'我'}),estimate:2}} onChange={change} creatorName="我" options={{canCreate:true,businessLines:[],iterations:[],users:[]}} /></div>);
    const input = screen.getByLabelText('预估工时（人天）');
    fireEvent.change(input, {target:{value:'5'}});
    fireEvent.keyDown(input, {key:'Escape'});
    fireEvent.blur(input);
    expect((input as HTMLInputElement).value).toBe('2');
    expect(change).not.toHaveBeenCalled(); expect(outer).not.toHaveBeenCalled();
});
