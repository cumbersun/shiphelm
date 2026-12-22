import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { ManagedSpace } from '@/api/spaceApi';
import { SidebarSpaceSelect } from './SidebarSpaceSelect';
import { PopupMenu } from '@/ui/PopupMenu';

const spaces: ManagedSpace[] = ['Alpha', '开发空间', '当前空间名称很长也应当可以识别'].map((name, index) => ({
    id: String(index), name, status: 'ACTIVE', createdAt: 0, updatedAt: 0,
}));

function setup(props: Partial<React.ComponentProps<typeof SidebarSpaceSelect>> = {}) {
    const onSelect = vi.fn();
    render(<SidebarSpaceSelect spaces={spaces} loading={false} selectedId="2" onSelect={onSelect} {...props} />);
    return { user: userEvent.setup(), onSelect, trigger: screen.getByRole('button', { name: '切换工作空间' }) };
}

describe('workspace switch popup', () => {
    it('opens with search focused and current space first; Escape returns focus', async () => {
        const { user, trigger } = setup();
        trigger.focus();
        await user.keyboard('{Enter}');
        expect(document.activeElement).toBe(screen.getByRole('combobox', { name: '搜索空间' }));
        expect(screen.getAllByRole('option')[0].getAttribute('aria-selected')).toBe('true');
        await user.keyboard('{Escape}');
        await waitFor(() => expect(document.activeElement).toBe(trigger));
        expect(screen.queryByRole('listbox')).toBeNull();
    });

    it('filters without case/outer whitespace sensitivity and selects once using keyboard', async () => {
        const { user, trigger, onSelect } = setup();
        await user.click(trigger);
        await user.type(screen.getByRole('combobox'), ' ALP ');
        expect(screen.getAllByRole('option')).toHaveLength(1);
        await user.keyboard('{ArrowDown}{Enter}');
        expect(onSelect).toHaveBeenCalledExactlyOnceWith('0');
        expect(screen.queryByRole('listbox')).toBeNull();
        await user.click(trigger);
        expect((screen.getByRole('combobox') as HTMLInputElement).value).toBe('');
    });

    it('closes without reselecting the current space', async () => {
        const { user, trigger, onSelect } = setup();
        await user.click(trigger);
        await user.click(screen.getByRole('option', { selected: true }));
        expect(onSelect).not.toHaveBeenCalled();
        expect(screen.queryByRole('listbox')).toBeNull();
    });

    it('supports arrow navigation and does not select while composing Chinese text', async () => {
        const { user, trigger, onSelect } = setup();
        await user.click(trigger);
        const input = screen.getByRole('combobox');
        await user.keyboard('{ArrowDown}');
        fireEvent.keyDown(input, { key: 'Enter', isComposing: true });
        expect(onSelect).not.toHaveBeenCalled();
        await user.keyboard('{Enter}');
        expect(onSelect).toHaveBeenCalledExactlyOnceWith('0');
    });

    it('does not select a stale row after a search has no matches', async () => {
        const { user, trigger, onSelect } = setup();
        await user.click(trigger);
        await user.type(screen.getByRole('combobox'), '不存在的空间');
        expect(screen.queryAllByRole('option')).toHaveLength(0);
        expect(screen.getByText('未找到匹配空间')).toBeTruthy();
        await user.keyboard('{ArrowDown}{Enter}');
        expect(onSelect).not.toHaveBeenCalled();
    });

    it('does not invent a selection for an unavailable space', async () => {
        const { trigger, user } = setup({ selectedId: 'missing' });
        expect(trigger.textContent).toContain('选择空间');
        await user.click(trigger);
        expect(screen.queryByRole('option', { selected: true })).toBeNull();
    });

    it('prevents opening while initially loading', async () => {
        const { trigger, user } = setup({ spaces: [], loading: true, selectedId: '' });
        expect((trigger as HTMLButtonElement).disabled).toBe(true);
        await user.click(trigger);
        expect(screen.queryByRole('listbox')).toBeNull();
    });

    it('closes another popup when opening and closes itself on outside interaction', async () => {
        render(<PopupMenu><PopupMenu.Trigger><button>个人菜单</button></PopupMenu.Trigger>
            <PopupMenu.Content aria-label="个人菜单" popupRender={() => <button>主题</button>} />
        </PopupMenu>);
        const { user, trigger } = setup();
        await user.click(screen.getByRole('button', { name: '个人菜单' }));
        await user.click(trigger);
        expect(screen.queryByRole('dialog', { name: '个人菜单' })).toBeNull();
        expect(screen.getByRole('listbox')).toBeTruthy();
        await user.click(document.body);
        expect(screen.queryByRole('listbox')).toBeNull();
    });

    it('shows an empty state and clear restores options and search focus', async () => {
        const { user, trigger } = setup();
        await user.click(trigger);
        await user.type(screen.getByRole('combobox'), '不存在');
        await user.click(screen.getByRole('button', { name: '清空搜索' }));
        expect(screen.getAllByRole('option')).toHaveLength(3);
        expect(document.activeElement).toBe(screen.getByRole('combobox'));
    });
});
