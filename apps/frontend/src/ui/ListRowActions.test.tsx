import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { ListRowActions } from './ListRowActions';

describe('列表公共操作', () => {
    it('打开与执行菜单不会触发行跳转，执行后关闭', () => {
        const row = vi.fn(); const edit = vi.fn(); const remove = vi.fn();
        render(<div onClick={row}><ListRowActions name="示例" items={[
            { key:'edit', label:'编辑', icon:null, onClick:edit },
            { key:'delete', label:'删除', icon:null, danger:true, disabled:true, onClick:remove },
        ]} /></div>);
        fireEvent.click(screen.getByRole('button', {name:'更多操作：示例'}));
        expect(row).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', {name:'删除'}));
        expect(remove).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', {name:'编辑'}));
        expect(edit).toHaveBeenCalledOnce(); expect(row).not.toHaveBeenCalled();
        expect(screen.queryByRole('button', {name:'编辑'})).toBeNull();
    });
    it('Esc 关闭菜单并返回触发器，不执行任何操作', async () => {
        const action = vi.fn();
        render(<ListRowActions name="日历" items={[{key:'open',label:'查看日历',icon:null,onClick:action}]} />);
        const trigger = screen.getByRole('button', {name:'更多操作：日历'});
        fireEvent.click(trigger);
        fireEvent.keyDown(screen.getByRole('button', {name:'查看日历'}), {key:'Escape'});
        await waitFor(() => expect(screen.queryByRole('button', {name:'查看日历'})).toBeNull());
        await waitFor(() => expect(document.activeElement).toBe(trigger));
        expect(action).not.toHaveBeenCalled();
    });
});
