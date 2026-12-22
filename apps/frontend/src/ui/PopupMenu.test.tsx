import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { PopupMenu } from './PopupMenu';

describe('PopupMenu', () => {
    it('exposes checked menu items without changing ordinary actions and closes after selection', () => {
        const select = vi.fn();
        render(<PopupMenu>
            <PopupMenu.Trigger><button type="button">更多</button></PopupMenu.Trigger>
            <PopupMenu.Content menu={[
                { key: 'copy', label: '复制需求' },
                { key: 'skip', label: '是否需要预发验证', checked: true, onClick: select },
            ]} />
        </PopupMenu>);
        fireEvent.click(screen.getByRole('button', { name: '更多' }));
        expect(screen.getByRole('menuitem', { name: '复制需求' }).hasAttribute('aria-checked')).toBe(false);
        const item = screen.getByRole('menuitemcheckbox', { name: '是否需要预发验证' });
        expect(item.getAttribute('aria-checked')).toBe('true');
        fireEvent.click(item);
        expect(select).toHaveBeenCalledOnce();
        expect(screen.queryByRole('menuitemcheckbox')).toBeNull();
    });

    it('keeps an unchecked disabled item visible without invoking its callback', () => {
        const select = vi.fn();
        render(<PopupMenu>
            <PopupMenu.Trigger><button type="button">更多</button></PopupMenu.Trigger>
            <PopupMenu.Content menu={[
                { key: 'skip', label: '是否需要预发验证', checked: false, disabled: true, onClick: select },
            ]} />
        </PopupMenu>);
        fireEvent.click(screen.getByRole('button', { name: '更多' }));
        const item = screen.getByRole('menuitemcheckbox', { name: '是否需要预发验证' });
        expect(item.getAttribute('aria-checked')).toBe('false');
        expect(item.hasAttribute('disabled')).toBe(true);
        fireEvent.click(item);
        expect(select).not.toHaveBeenCalled();
    });

    it('requires Trigger and Content', () => {
        expect(() =>
            render(
                <PopupMenu>
                    <PopupMenu.Trigger>
                        <button type="button">更多</button>
                    </PopupMenu.Trigger>
                </PopupMenu>,
            )).toThrow(/PopupMenu\.Content is required/);

        expect(() =>
            render(
                <PopupMenu>
                    <PopupMenu.Content menu={[]} />
                </PopupMenu>,
            )).toThrow(/PopupMenu\.Trigger is required/);
    });

    it('opens via trigger, selects item, and fires onClose', () => {
        const clicks: string[] = [];
        const closes: string[] = [];

        render(
            <PopupMenu>
                <PopupMenu.Trigger>
                    <button type="button">更多</button>
                </PopupMenu.Trigger>
                <PopupMenu.Content
                    onClose={() => closes.push('closed')}
                    menu={[
                        { key: 'edit', label: '编辑', onClick: () => clicks.push('edit') },
                        { key: 'delete', label: '删除', disabled: true },
                    ]}
                />
            </PopupMenu>,
        );

        expect(screen.queryByText('编辑')).toBeNull();
        fireEvent.click(screen.getByText('更多'));
        expect(screen.getByText('编辑')).toBeTruthy();
        expect(screen.getByText('编辑').closest('[data-radix-popper-content-wrapper]')?.firstElementChild?.className).toContain('z-[1500]');

        fireEvent.click(screen.getByText('编辑'));
        expect(clicks).toEqual(['edit']);
        expect(screen.queryByText('编辑')).toBeNull();
        expect(closes).toEqual(['closed']);
    });

    it('root disabled does not open', () => {
        render(
            <PopupMenu disabled>
                <PopupMenu.Trigger>
                    <button type="button">更多</button>
                </PopupMenu.Trigger>
                <PopupMenu.Content menu={[{ key: 'a', label: 'A' }]} />
            </PopupMenu>,
        );
        fireEvent.click(screen.getByText('更多'));
        expect(screen.queryByText('A')).toBeNull();
    });

    it('Trigger disabled prop is applied to child', () => {
        render(
            <PopupMenu>
                <PopupMenu.Trigger disabled>
                    <button type="button" data-testid="trigger-btn">
                        更多
                    </button>
                </PopupMenu.Trigger>
                <PopupMenu.Content menu={[{ key: 'a', label: 'A' }]} />
            </PopupMenu>,
        );
        const btn = screen.getByTestId('trigger-btn') as HTMLButtonElement;
        expect(btn.disabled).toBe(true);
    });

    it('supports opting out of focusing the first field when opened', async () => {
        render(
            <PopupMenu>
                <PopupMenu.Trigger>
                    <button type="button">分组</button>
                </PopupMenu.Trigger>
                <PopupMenu.Content
                    menu={[]}
                    onOpenAutoFocus={(event) => event.preventDefault()}
                    popupRender={() => <input aria-label="分组字段" />}
                />
            </PopupMenu>,
        );

        const trigger = screen.getByText('分组');
        trigger.focus();
        fireEvent.click(trigger);

        await waitFor(() => expect(screen.getByLabelText('分组字段')).toBeTruthy());
        expect(document.activeElement).toBe(trigger);
    });
});
