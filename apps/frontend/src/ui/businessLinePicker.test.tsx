import { useState } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { CascaderSelect, type CascaderOption } from './CascaderSelect';
import { MultiCascaderSelect } from './MultiCascaderSelect';
import { collectCascaderEntries, searchCascaderEntries } from './CascaderOptionViews';
import { readRecentBusinessLines, rememberBusinessLines } from '@/components/useRecentBusinessLines';

const options: CascaderOption[] = [{ value: 'space', label: '当前空间', nonSelectable: true, children: [
    { value: 'group', label: '交易', nonSelectable: true, children: [{ value: 'spot', label: '现货' }, { value: 'contract', label: '合约' }] },
    { value: 'wallet', label: '钱包' }, { value: 'disabled', label: '禁用', disabled: true },
] }];
afterEach(() => { localStorage.clear(); vi.restoreAllMocks(); });

describe('业务线选择体验', () => {
    it('按完整路径搜索，直接提交叶子路径，不必逐级展开', () => {
        const change = vi.fn();
        render(<CascaderSelect options={options} searchable flatSearch defaultOpened onChange={change} />);
        fireEvent.change(screen.getByPlaceholderText('搜索选项'), { target: { value: '交易 现货' } });
        const result = screen.getByRole('button', { name: '现货，当前空间 / 交易' });
        expect(screen.queryByRole('button', { name: '当前空间' })).toBeNull();
        fireEvent.click(result);
        expect(change).toHaveBeenCalledWith(['space', 'group', 'spot'], expect.any(Array));
    });
    it('多选跨分支搜索、已选计数和移除始终使用同一组值', () => {
        const change = vi.fn();
        function Picker() {
            const [value, setValue] = useState(['spot', 'wallet']);
            return <MultiCascaderSelect options={options} value={value} onChange={next => { setValue(next); change(next); }} searchable flatSearch showSelected defaultOpened />;
        }
        render(<Picker />);
        fireEvent.click(screen.getByRole('button', { name: '已选 2' }));
        fireEvent.click(screen.getByRole('button', { name: '钱包，当前空间' }));
        expect(screen.getByRole('button', { name: '已选 1' })).toBeTruthy();
        expect(change).toHaveBeenLastCalledWith(['spot']);
        fireEvent.click(screen.getByRole('button', { name: '全部' }));
        fireEvent.change(screen.getByPlaceholderText('搜索选项'), { target: { value: '合约' } });
        fireEvent.click(screen.getByRole('button', { name: '合约，当前空间 / 交易' }));
        expect(screen.getByRole('button', { name: '已选 2' })).toBeTruthy();
        expect(change).toHaveBeenLastCalledWith(['spot', 'contract']);
    });
    it('方向键进入选项、展开父级不提交；左键返回；输入法 Esc 不关闭', async () => {
        const change = vi.fn();
        render(<MultiCascaderSelect options={options} searchable flatSearch defaultOpened onChange={change} data-testid="keyboard" />);
        const input = screen.getByPlaceholderText('搜索选项');
        fireEvent.keyDown(input, { key: 'ArrowDown' });
        const root = screen.getByRole('button', { name: '当前空间' });
        expect(document.activeElement).toBe(root);
        fireEvent.keyDown(root, { key: 'ArrowRight' });
        await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '交易' })));
        expect(change).not.toHaveBeenCalled();
        fireEvent.keyDown(document.activeElement!, { key: 'ArrowLeft' });
        expect(document.activeElement).toBe(root);
        fireEvent.keyDown(input, { key: 'Escape', isComposing: true });
        expect(screen.getByTestId('keyboard-panel')).toBeTruthy();
        fireEvent.keyDown(input, { key: 'Escape' });
        expect(screen.queryByTestId('keyboard-panel')).toBeNull();
    });
    it('搜索无结果清楚提示，回车不冒泡到新建表单', () => {
        const outer = vi.fn();
        render(<div onKeyDown={outer}><CascaderSelect options={options} searchable flatSearch defaultOpened /></div>);
        const input = screen.getByPlaceholderText('搜索选项');
        fireEvent.change(input, { target: { value: '不存在' } });
        expect(screen.getByText('未找到匹配业务线')).toBeTruthy();
        fireEvent.keyDown(input, { key: 'Enter' });
        expect(outer).not.toHaveBeenCalled();
    });
    it('最近选择过滤失效、禁用和非可选节点，仍按真实路径选择', () => {
        const change = vi.fn();
        render(<CascaderSelect options={options} recentValues={['missing', 'disabled', 'space', 'spot']} defaultOpened onChange={change} />);
        expect(screen.getByText('最近：')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '现货，当前空间 / 交易' }));
        expect(change).toHaveBeenCalledWith(['space', 'group', 'spot'], expect.any(Array));
    });
    it('最近选择和层级列表之间可以用方向键导航，不改变选中值', () => {
        const change = vi.fn();
        render(<CascaderSelect options={options} searchable recentValues={['spot']} defaultOpened onChange={change} />);
        const input = screen.getByPlaceholderText('搜索选项');
        fireEvent.keyDown(input, { key: 'ArrowDown' });
        const recent = screen.getByRole('button', { name: '现货，当前空间 / 交易' });
        expect(document.activeElement).toBe(recent);
        fireEvent.keyDown(recent, { key: 'ArrowDown' });
        const root = screen.getByRole('button', { name: '当前空间' });
        expect(document.activeElement).toBe(root);
        fireEvent.keyDown(root, { key: 'ArrowLeft' });
        expect(document.activeElement).toBe(input);
        expect(change).not.toHaveBeenCalled();
    });
    it('缓存按账号隔离、去重、保留最近两项且容忍损坏缓存', () => {
        rememberBusinessLines('one', ['a', 'b', 'c', 'd', 'e']);
        rememberBusinessLines('one', ['b', 'f']);
        expect(readRecentBusinessLines('one')).toEqual(['b', 'f']);
        expect(JSON.parse(localStorage.getItem('codrive:recent-business-lines:v1:one')!)).toEqual(['b', 'f']);
        rememberBusinessLines('one', ['f']);
        expect(readRecentBusinessLines('one')).toEqual(['f', 'b']);
        rememberBusinessLines('one', ['g']);
        expect(readRecentBusinessLines('one')).toEqual(['g', 'f']);
        expect(readRecentBusinessLines('two')).toEqual([]);
        localStorage.setItem('codrive:recent-business-lines:v1:one', '{broken');
        expect(readRecentBusinessLines('one')).toEqual([]);
    });
    it('旧缓存超过两项时读取即截断，仍先去重并过滤无效类型', () => {
        localStorage.setItem('codrive:recent-business-lines:v1:one', JSON.stringify(['a', 'a', null, 3, 'b', 'c', 'd']));
        expect(readRecentBusinessLines('one')).toEqual(['a', 'b']);
    });
    it('路径搜索保留同名选项及不可用分支的禁用属性', () => {
        const entries = collectCascaderEntries([{ value: 'x', label: '停用空间', disabled: true, children: [{ value: 'a', label: '现货' }] }, ...options]);
        expect(searchCascaderEntries(entries, '现货')).toHaveLength(2);
        expect(entries.find(entry => entry.option.value === 'a')?.option.disabled).toBe(true);
    });

});
