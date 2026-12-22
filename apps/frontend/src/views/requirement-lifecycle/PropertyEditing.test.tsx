import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it, vi } from 'vitest';
import { RelatedRequirementsSidebarField } from './RelatedRequirementsSidebarField';
import { SidebarFieldEditor } from './requirementDetailSidebarRowLayout';
import { createPortal } from 'react-dom';
const options = vi.hoisted(() => [{ id: 'one', requirementNo: 'REQ-1', title: '关联一' }, { id: 'two', requirementNo: 'REQ-2', title: '关联二' }]);
vi.mock('@/ui', () => ({ InlineLoading: () => <span>加载中</span> }));
vi.mock('@/api/requirementApi', () => ({ useSearchRequirementsForRelatedQuery: () => ({ data: options }) }));
vi.mock('@gate/gate-ui', () => ({ Checkbox: () => null, SearchMultiSelect: (p: any) => <div role="listbox">
    <input aria-label="搜索关联" />{p.data.map((o: any) => <button key={o.value} role="option" onClick={() => p.onChange([...p.value, o.value])}>{o.label}</button>)}
    <button onClick={p.onDropdownClose}>外部关闭</button>{p.footerSection}</div> }));
describe('属性编辑统一退出', () => {
    it.each(['Escape', '外部关闭'])('关联需求%s关闭提交', async action => {
        const save = vi.fn(); render(<MemoryRouter><RelatedRequirementsSidebarField selectedRequirements={[]} onChange={save} /></MemoryRouter>);
        fireEvent.click(screen.getByRole('button', { name: '添加关联需求' }));
        fireEvent.click(screen.getByRole('option', { name: /REQ-2/ }));
        if (action === 'Escape') fireEvent.keyDown(screen.getByLabelText('搜索关联'), { key: action });
        else fireEvent.click(screen.getByRole('button', { name: action }));
        await waitFor(() => expect(screen.queryByRole('listbox')).toBeNull()); expect(save).toHaveBeenCalledExactlyOnceWith(['two']);
    });
    it('关联需求等待真实保存结果，失败保留草稿再重试', async () => {
        const save = vi.fn().mockRejectedValueOnce(new Error('failure')).mockResolvedValueOnce(undefined);
        render(<MemoryRouter><RelatedRequirementsSidebarField selectedRequirements={[]} onChange={save} /></MemoryRouter>);
        fireEvent.click(screen.getByRole('button', { name: '添加关联需求' })); fireEvent.click(screen.getByRole('option', { name: /REQ-2/ }));
        fireEvent.click(screen.getByRole('button', { name: '外部关闭' })); await screen.findByRole('alert');
        fireEvent.click(screen.getByRole('button', { name: '重试保存' }));
        await waitFor(() => expect(screen.queryByRole('listbox')).toBeNull()); expect(save).toHaveBeenLastCalledWith(['two']);
    });
    it('Portal中的Esc仅取消属性，输入法Esc不退出', () => {
        const cancel = vi.fn(), outer = vi.fn();
        render(<div onKeyDown={outer}><SidebarFieldEditor onCancel={cancel}>{createPortal(<input aria-label="浮层输入" />, document.body)}</SidebarFieldEditor></div>);
        fireEvent.keyDown(screen.getByLabelText('浮层输入'), { key: 'Escape', isComposing: true }); expect(cancel).not.toHaveBeenCalled(); outer.mockClear();
        fireEvent.keyDown(screen.getByLabelText('浮层输入'), { key: 'Escape' }); expect(cancel).toHaveBeenCalledOnce(); expect(outer).not.toHaveBeenCalled();
    });
});
