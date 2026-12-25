import { useRef, useState } from 'react';
import { ProjectDetailSidebarFieldRow } from './ProjectDetailSidebarFieldRow';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { ProjectSidebarLocalSelectField } from './projectSidebarLocalFields';
import { ProjectSidebarFormDatePicker } from './projectSidebarFormFields';

vi.mock('@/ui/DatePicker', () => ({ DatePickerDesktop: ({onDropdownClose,onChange}:any) => <>
    <button onClick={onDropdownClose}>关闭日历</button>
    <button onClick={() => { onDropdownClose(); onChange(new Date(2026, 10, 3)); }}>选择日期</button>
</> }));

vi.mock('@gate/gate-ui', () => ({
    Select: ({ onChange, onDropdownClose, onKeyDownCapture }: any) => <div onKeyDownCapture={onKeyDownCapture}>
        <button onClick={() => onChange('new')}>新值</button><button onClick={onDropdownClose}>关闭选项</button>
    </div>,
    MultiSelect: () => null, SearchMultiSelect: () => null, Checkbox: () => null,
}));
vi.mock('@/ui', () => ({ InlineLoading: () => null }));
const options = [{value:'old',label:'旧值'}, {value:'new',label:'新值'}];
const field = (save: (value:string)=>Promise<void>) => <ProjectSidebarLocalSelectField ariaLabel="编辑健康度" fieldLabel="健康度" value="old" options={options} placeholder="—" onChange={save} />;

describe('项目公共单选属性', () => {
    it('日历 Esc 只取消属性编辑，不传播到新建抽屉', () => {
        const cancel = vi.fn(); const outer = vi.fn(); const save = vi.fn();
        render(<div onKeyDown={outer}><ProjectSidebarFormDatePicker displayLabel="" onCancel={cancel} onCommit={save} /></div>);
        fireEvent.keyDown(screen.getByRole('button', {name:'选择日期'}), {key:'Escape'});
        expect(cancel).toHaveBeenCalledOnce(); expect(outer).not.toHaveBeenCalled(); expect(save).not.toHaveBeenCalled();
    });
    it('日历无修改关闭退出编辑，选择日期时先更新再保存，不误取消', async () => {
        const cancel = vi.fn(); const order:string[] = [];
        render(<ProjectSidebarFormDatePicker displayLabel="" onCancel={cancel} onChange={() => order.push('change')} onCommit={() => order.push('save')} />);
        await act(async () => fireEvent.click(screen.getByRole('button', {name:'关闭日历'})));
        expect(cancel).toHaveBeenCalledOnce(); cancel.mockClear();
        await act(async () => fireEvent.click(screen.getByRole('button', {name:'选择日期'})));
        expect(order).toEqual(['change','save']);
        expect(cancel).not.toHaveBeenCalled();
    });
    it('立即关闭，失败保留选择并能在属性旁重试', async () => {
        let reject!: (error:Error)=>void;
        const save = vi.fn().mockImplementationOnce(() => new Promise<void>((_, fail) => { reject = fail; })).mockResolvedValue(undefined);
        render(field(save));
        fireEvent.click(screen.getByRole('button', {name:'编辑健康度'}));
        fireEvent.click(screen.getByRole('button', {name:'新值'}));
        expect(screen.queryByRole('button', {name:'关闭选项'})).toBeNull();
        expect((screen.getByRole('button', {name:'编辑健康度'}) as HTMLButtonElement).disabled).toBe(true);
        await act(async () => reject(new Error('offline')));
        fireEvent.click(screen.getByRole('button', {name:'重试保存'}));
        await waitFor(() => expect(save).toHaveBeenNthCalledWith(2, 'new'));
        expect(screen.queryByRole('alert')).toBeNull();
    });
    it('Escape 关闭未修改菜单，不保存、不关闭外层', () => {
        const save = vi.fn(); const outer = vi.fn();
        render(<div onKeyDown={outer}>{field(save)}</div>);
        fireEvent.click(screen.getByRole('button', {name:'编辑健康度'}));
        fireEvent.keyDown(screen.getByRole('button', {name:'新值'}), {key:'Escape'});
        expect(screen.queryByRole('button', {name:'关闭选项'})).toBeNull();
        expect(save).not.toHaveBeenCalled(); expect(outer).not.toHaveBeenCalled();
    });
});

function FormRowHarness() {
    const [editing, setEditing] = useState(false);
    const editorRef = useRef<HTMLDivElement>(null);
    return <ProjectDetailSidebarFieldRow label="类型" value="原类型" editing={editing} editorRef={editorRef}
        onStartEdit={() => setEditing(true)} onCancelEdit={() => setEditing(false)}
        editor={<input aria-label="类型编辑器" onKeyDownCapture={event => {
            if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); setEditing(false); }
        }} />} />;
}
it('表单属性内部消费 Esc 后恢复到触发按钮，不关闭外层详情', async () => {
    const outer = vi.fn();
    render(<div onKeyDown={outer}><FormRowHarness /></div>);
    fireEvent.click(screen.getByRole('button', { name: '编辑类型' }));
    const input = screen.getByRole('textbox', { name: '类型编辑器' });
    input.focus();
    fireEvent.keyDown(input, { key: 'Escape' });
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '编辑类型' })));
    expect(outer).not.toHaveBeenCalled();
});
