import { useState } from 'react';
import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { BusinessLineMultiCascader } from '@/components/BusinessLineMultiCascader';
import { SidebarBusinessLineSelect } from '@/components/SidebarBusinessLineSelect';
import { SidebarBusinessLineMultiCascader } from '@/components/SidebarBusinessLineMultiCascader';

vi.mock('@/ui', async () => ({
    ...await import('./CascaderSelect'),
    ...await import('./MultiCascaderSelect'),
}));

const options = [{ value: 'space', label: '测试空间', nonSelectable: true, children: [
    { value: 'a', label: '交易业务', children: [
        { value: 'a1', label: '现货 USDT' }, { value: 'a2', label: '合约 USDT' },
    ] },
    { value: 'b', label: '钱包业务', children: [{ value: 'b1', label: '现货 USDT' }] },
    { value: 'c', label: '支持业务' },
    { value: 'disabled', label: '禁用业务', disabled: true },
] }];

function renderPicker(multiple: boolean, change = vi.fn()) {
    function Picker() {
        const [value, setValue] = useState<string[]>([]);
        return multiple
            ? <SidebarBusinessLineMultiCascader options={options} value={value} onChange={next => { setValue(next ?? []); change(next); }} />
            : <SidebarBusinessLineSelect options={options} value={value[0]} defaultOpened onChange={next => { setValue(next ? [next] : []); change(next); }} />;
    }
    return { ...render(<Picker />), change };
}

describe.each([false, true])('business hierarchy search (multiple=%s)', multiple => {
    it('matches words across the path, opens the unique branch, highlights without selecting', () => {
        const { change } = renderPicker(multiple);
        fireEvent.change(screen.getByPlaceholderText('搜索业务线'), { target: { value: '交易 USDT' } });
        expect(screen.getByRole('button', { name: '测试空间' })).toBeTruthy();
        const branch = screen.getByRole('button', { name: '交易业务' });
        expect(branch.getAttribute('aria-expanded')).toBe('true');
        expect(screen.queryByRole('button', { name: '钱包业务' })).toBeNull();
        const leaf = screen.getByRole('button', { name: '现货 USDT' });
        expect(leaf.querySelector('mark')?.textContent).toBe('USDT');
        expect(change).not.toHaveBeenCalled();
        fireEvent.click(leaf);
        expect(change).toHaveBeenLastCalledWith(multiple ? ['a1'] : 'a1');
    });

    it('keeps separate branches for identical names and filters children when switching', () => {
        const { change } = renderPicker(multiple);
        fireEvent.change(screen.getByPlaceholderText('搜索业务线'), { target: { value: '现货' } });
        expect(screen.getByRole('button', { name: '测试空间' }).getAttribute('aria-expanded')).toBe('true');
        expect(screen.queryByRole('button', { name: '现货 USDT' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '交易业务' }));
        expect(screen.queryByRole('button', { name: '合约 USDT' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '钱包业务' }));
        expect(change).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '现货 USDT' }));
        expect(change).toHaveBeenLastCalledWith(multiple ? ['b1'] : 'b1');
    });

    it('keeps all children for a matching parent and restores browsing after clearing no results', () => {
        const { change } = renderPicker(multiple);
        fireEvent.click(screen.getByRole('button', { name: '测试空间' }));
        fireEvent.click(screen.getByRole('button', { name: '钱包业务' }));
        const search = screen.getByPlaceholderText('搜索业务线');
        fireEvent.change(search, { target: { value: '交易' } });
        expect(screen.getByRole('button', { name: '合约 USDT' })).toBeTruthy();
        fireEvent.change(search, { target: { value: '不存在' } });
        expect(screen.getByText('未找到匹配业务线')).toBeTruthy();
        expect(screen.queryByRole('button', { name: '交易业务' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '清空搜索' }));
        expect(screen.getByRole('button', { name: '钱包业务' }).getAttribute('aria-expanded')).toBe('true');
        expect(screen.getByRole('button', { name: '交易业务' }).getAttribute('aria-expanded')).toBe('false');
        expect(change).not.toHaveBeenCalled();
    });
});

describe('business multi selection', () => {
    it('separates parent expansion from checking and never cascades selection', () => {
        const { change } = renderPicker(true);
        fireEvent.click(screen.getByRole('button', { name: '测试空间' }));
        expect(screen.queryByRole('checkbox', { name: '选择测试空间' })).toBeNull();
        const parent = screen.getByRole('button', { name: '交易业务' });
        fireEvent.click(parent.querySelector('svg')!);
        expect(change).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('checkbox', { name: '现货 USDT' }));
        expect(change).toHaveBeenLastCalledWith(['a1']);
        const parentCheckbox = screen.getByRole<HTMLInputElement>('checkbox', { name: '选择交易业务' });
        expect(parentCheckbox.checked).toBe(false);
        expect(parentCheckbox.indeterminate).toBe(false);
        fireEvent.click(parentCheckbox);
        expect(change).toHaveBeenLastCalledWith(['a1', 'a']);
        change.mockClear();
        fireEvent.click(parent);
        fireEvent.keyDown(parent, { key: 'ArrowRight' });
        expect(change).not.toHaveBeenCalled();
        expect(parentCheckbox.checked).toBe(true);
        fireEvent.click(parentCheckbox);
        expect(change).toHaveBeenLastCalledWith(['a1']);
        expect(screen.getByRole<HTMLInputElement>('checkbox', { name: '现货 USDT' }).checked).toBe(true);
        expect(screen.getByRole<HTMLInputElement>('checkbox', { name: '禁用业务' }).disabled).toBe(true);
    });

    it('retains selections through search and allows a parent recent shortcut to select directly', () => {
        const change = vi.fn();
        render(<BusinessLineMultiCascader options={options} value={['a1']} recentValues={['b']} onChange={change} searchable searchPlaceholder="搜索业务线" defaultDropdownOpened />);
        fireEvent.click(screen.getByRole('button', { name: '钱包业务，测试空间' }));
        expect(change).toHaveBeenLastCalledWith(['a1', 'b']);
        change.mockClear();
        fireEvent.change(screen.getByPlaceholderText('搜索业务线'), { target: { value: '不存在' } });
        fireEvent.click(screen.getByRole('button', { name: '清空搜索' }));
        expect(change).not.toHaveBeenCalled();
    });
});
