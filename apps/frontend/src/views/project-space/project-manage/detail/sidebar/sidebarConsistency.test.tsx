import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { SidebarEditableField } from '../../../detail-sidebar';
import { ProjectSidebarReadonlyValueRow, ProjectSidebarLocalMultiSelectField } from './projectSidebarLocalFields';
import { ProjectTagEditor } from '../../create/ProjectTagEditor';

vi.mock('@/ui', () => ({ Tag: ({ children }: any) => <span>{children}</span> }));
vi.mock('@/api/tagApi', () => ({ useReplaceWorkItemTagsMutation: () => ({ mutateAsync: vi.fn(), isPending: false }), useVisibleTagsQuery: () => ({ data: [{id:'one',name:'标签一',kind:'CUSTOM'}, {id:'two',name:'标签二',kind:'CUSTOM'}] }) }));
vi.mock('@gate/gate-ui', () => {
    const Multi = ({ value, onChange, onDropdownClose, targetComponent, onDropdownOpen, dropdownOpened, data }: any) => <div>
        {targetComponent?.({onClick: dropdownOpened ? onDropdownClose : onDropdownOpen, dropdownOpened})}
        {dropdownOpened && <><button onClick={() => onChange([...(value || []), [...data].reverse().find((item:any)=>!(value || []).includes(item.value)).value])}>选择第二项</button><button onClick={onDropdownClose}>关闭选择器</button></>}
    </div>;
    return { Tooltip: ({children}:any) => children, MultiSelect: Multi, SearchMultiSelect: Multi, Select: Multi, Checkbox: ({checked}:any)=><input type="checkbox" checked={checked} readOnly/> };
});

describe('详情属性栏交互一致性', () => {
    it('BUG 字段内 Esc 不继续关闭外层详情', () => {
        const dismiss = vi.fn();
        render(<div onKeyDown={dismiss}><SidebarEditableField label="等级" placeholder="等级" empty={false} display="P2" renderEditor={close=><input aria-label="等级编辑" onKeyDown={e=>{if(e.key==='Escape')close();}}/>}/></div>);
        fireEvent.click(screen.getByRole('button',{name:/P2/}));
        fireEvent.keyDown(screen.getByRole('textbox'),{key:'Escape'});
        expect(dismiss).not.toHaveBeenCalled();
        expect(screen.queryByRole('textbox')).toBeNull();
    });
    it('只读立项日期禁用按钮，需求数仍可跳转', () => {
        const go = vi.fn();
        render(<><ProjectSidebarReadonlyValueRow label="立项时间" ariaLabel="立项时间">2026-09-17</ProjectSidebarReadonlyValueRow><ProjectSidebarReadonlyValueRow label="需求数" ariaLabel="查看关联需求" onClick={go}>1</ProjectSidebarReadonlyValueRow></>);
        expect((screen.getByRole('button',{name:'立项时间'}) as HTMLButtonElement).disabled).toBe(true);
        fireEvent.click(screen.getByRole('button',{name:'查看关联需求'}));
        expect(go).toHaveBeenCalledOnce();
    });
    it('关联项目连续选择后退出只提交一次，保留尚未加载的关联', async () => {
        const onChange = vi.fn().mockResolvedValue(undefined);
        render(<ProjectSidebarLocalMultiSelectField ariaLabel="编辑关联项目" fieldLabel="关联项目" value={['missing']} options={[{value:'one',label:'项目一'},{value:'two',label:'项目二'}]} placeholder="请选择" onChange={onChange}/>);
        fireEvent.click(screen.getByRole('button',{name:'编辑关联项目'}));
        fireEvent.click(screen.getByRole('button',{name:'选择第二项'}));
        expect(onChange).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button',{name:'关闭选择器'}));
        await waitFor(()=>expect(onChange).toHaveBeenCalledExactlyOnceWith(['missing','two']));
    });
    it('关联项目不修改直接退出不保存', () => {
        const onChange=vi.fn();
        render(<ProjectSidebarLocalMultiSelectField ariaLabel="编辑关联项目" fieldLabel="关联项目" value={[]} options={[]} placeholder="请选择" onChange={onChange}/>);
        fireEvent.click(screen.getByRole('button',{name:'编辑关联项目'}));
        fireEvent.click(screen.getByRole('button',{name:'关闭选择器'}));
        expect(onChange).not.toHaveBeenCalled();
    });
    it('项目详情标签使用退出提交，创建页仍可以即时更新表单', async () => {
        const onChange = vi.fn().mockResolvedValue(undefined);
        render(<ProjectTagEditor spaceId="space" value={['标签一']} onChange={onChange} commitOnClose />);
        fireEvent.click(screen.getByRole('button',{name:'编辑标签'}));
        fireEvent.click(screen.getByRole('button',{name:'选择第二项'}));
        expect(onChange).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button',{name:'关闭选择器'}));
        await waitFor(()=>expect(onChange).toHaveBeenCalledExactlyOnceWith(['标签一','标签二']));
    });
    it('标签菜单 Esc 只关闭选择器，不向详情冒泡', () => {
        const onChange = vi.fn();
        const dismiss = vi.fn();
        render(<div onKeyDown={dismiss}><ProjectTagEditor spaceId="space" value={[]} onChange={onChange} commitOnClose /></div>);
        fireEvent.click(screen.getByRole('button', { name: '编辑标签' }));
        fireEvent.keyDown(screen.getByRole('button', { name: '关闭选择器' }), { key: 'Escape' });
        expect(screen.queryByRole('button', { name: '关闭选择器' })).toBeNull();
        expect(onChange).not.toHaveBeenCalled();
        expect(dismiss).not.toHaveBeenCalled();
    });

});
