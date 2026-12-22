/** Shared control acceptance: keyboard tabs, calendar commit and non-submit actions. */
import { useState } from 'react';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it, vi } from 'vitest';
import { DateTimePicker } from './date-time-picker';
import { Tabs, TabsList, TabsTrigger, TabsContent } from './tabs';
import { Button } from './button';
import { ChoiceGroup } from './choice-group';
it('commits UTC+08 wall time through the shared calendar, with no browser date input', async () => {
    const change=vi.fn(); const {container}=render(<DateTimePicker label="结束时间" value="2026-11-20T18:30" onChange={change}/>);
    expect(container.querySelector('input[type="datetime-local"]')).toBeNull();
    fireEvent.click(screen.getByRole('button',{name:'结束时间'}));
    expect(await screen.findByRole('grid')).toBeTruthy();
    fireEvent.click(screen.getByRole('button',{name:'确定时间'}));
    expect(change).toHaveBeenCalledWith('2026-11-20T18:30');
    await waitFor(()=>expect(screen.queryByRole('grid')).toBeNull());
});
it('supports keyboard selection in preview tabs and audience choices', async () => {
    const user=userEvent.setup();
    function Form(){const [value,setValue]=useState('all');return <><Tabs defaultValue="write"><TabsList aria-label="编辑模式"><TabsTrigger value="write">编辑</TabsTrigger><TabsTrigger value="preview">预览</TabsTrigger></TabsList><TabsContent value="write">正文输入</TabsContent><TabsContent value="preview">正文预览</TabsContent></Tabs><ChoiceGroup label="接收范围" value={value} onValueChange={setValue} options={[{value:'all',label:'全体用户'},{value:'selected',label:'指定用户'}]}/></>;}
    render(<Form/>);screen.getByRole('tab',{name:'编辑'}).focus();await user.keyboard('{ArrowRight}');expect(await screen.findByText('正文预览')).toBeTruthy();
    screen.getByRole('radio',{name:'全体用户'}).focus();await user.keyboard('{ArrowDown>}');await waitFor(()=>expect(screen.getByRole('radio',{name:'指定用户'}).getAttribute('aria-checked')).toBe('true'));await user.keyboard('{/ArrowDown}');
});
it('does not submit a form from a secondary action without explicit submit type', () => {
    const submit=vi.fn((e)=>e.preventDefault());render(<form onSubmit={submit}><Button>清除</Button><Button type="submit">筛选</Button></form>);
    fireEvent.click(screen.getByRole('button',{name:'清除'}));expect(submit).not.toHaveBeenCalled();fireEvent.click(screen.getByRole('button',{name:'筛选'}));expect(submit).toHaveBeenCalledTimes(1);
});
