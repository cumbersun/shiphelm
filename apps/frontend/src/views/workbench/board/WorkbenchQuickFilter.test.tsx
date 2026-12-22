import { useState } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { WorkbenchQuickFilter } from './WorkbenchQuickFilter';
import type { WorkbenchQuickFilter as FilterValue } from './workbenchFilterContracts';

describe('工作台快捷筛选', () => {
    it('shows one checked option across both groups and closes after selecting', async () => {
        function Harness() {
            const [value, setValue] = useState<FilterValue>('all');
            return <WorkbenchQuickFilter value={value} pending={false} onChange={setValue} />;
        }
        render(<Harness />);
        const trigger = screen.getByRole('button', { name: '筛选' });
        fireEvent.click(trigger);
        expect(screen.getAllByRole('menuitemradio')).toHaveLength(7);
        expect(screen.getAllByRole('menuitemradio', { checked: true })).toHaveLength(1);
        expect(screen.getByText('类型')).toBeTruthy();
        expect(screen.getByText('排期与时间')).toBeTruthy();
        fireEvent.click(screen.getByRole('menuitemradio', { name: '今日到期' }));
        expect(trigger.textContent).toBe('筛选：今日到期');
        expect(screen.queryByRole('menu')).toBeNull();
        await waitFor(() => expect(document.activeElement).toBe(trigger));
        fireEvent.click(trigger);
        expect(screen.getByRole('menuitemradio', { name: '今日到期', checked: true })).toBeTruthy();
        fireEvent.click(screen.getByRole('menuitemradio', { name: '仅看 Bug' }));
        fireEvent.click(trigger);
        expect(screen.getAllByRole('menuitemradio', { checked: true })).toHaveLength(1);
        expect(screen.getByRole('menuitemradio', { name: '仅看 Bug', checked: true })).toBeTruthy();
    });

    it('supports keyboard navigation without applying until Enter and restores focus on Escape', async () => {
        const user = userEvent.setup();
        const onChange = vi.fn();
        render(<WorkbenchQuickFilter value="due_today" pending={false} onChange={onChange} />);
        const trigger = screen.getByRole('button', { name: '筛选' });
        await user.tab();
        await user.keyboard('{Enter}');
        expect(document.activeElement).toBe(screen.getByRole('menuitemradio', { name: '今日到期' }));
        await user.keyboard('{ArrowUp}');
        expect(document.activeElement).toBe(screen.getByRole('menuitemradio', { name: '已逾期任务' }));
        await user.keyboard('{Home}{ArrowUp}');
        expect(document.activeElement).toBe(screen.getByRole('menuitemradio', { name: '今日开始' }));
        await user.keyboard('{ArrowDown}');
        expect(document.activeElement).toBe(screen.getByRole('menuitemradio', { name: '全部' }));
        expect(onChange).not.toHaveBeenCalled();
        await user.keyboard('{End}{Enter}');
        expect(onChange).toHaveBeenCalledWith('starts_today');
        await waitFor(() => expect(document.activeElement).toBe(trigger));
        await user.keyboard('{Enter}{Escape}');
        expect(screen.queryByRole('menu')).toBeNull();
        expect(onChange).toHaveBeenCalledTimes(1);
        await waitFor(() => expect(document.activeElement).toBe(trigger));
    });

    it('dismisses on outside click without changing the selection', async () => {
        const user = userEvent.setup();
        const onChange = vi.fn();
        render(<><button>外部操作</button><WorkbenchQuickFilter value="bug" pending={false} onChange={onChange} /></>);
        await user.click(screen.getByRole('button', { name: '筛选' }));
        await user.click(screen.getByRole('button', { name: '外部操作' }));
        expect(screen.queryByRole('menu')).toBeNull();
        expect(onChange).not.toHaveBeenCalled();
    });

    it('clears through 全部 while loading without a separate close button and restores focus', async () => {
        const onChange = vi.fn();
        render(<WorkbenchQuickFilter value="overdue" pending onChange={onChange} />);
        const trigger = screen.getByRole('button', { name: '筛选' });
        expect(trigger.getAttribute('aria-busy')).toBe('true');
        expect(screen.queryByRole('button', { name: '清除筛选' })).toBeNull();
        fireEvent.click(trigger);
        fireEvent.click(await screen.findByRole('menuitemradio', { name: '全部' }));
        expect(onChange).toHaveBeenCalledWith('all');
        await waitFor(() => expect(document.activeElement).toBe(trigger));
    });
});
