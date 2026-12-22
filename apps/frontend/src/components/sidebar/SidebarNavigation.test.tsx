import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { SidebarNavigation } from './SidebarNavigation';

const items = [
    { key: 'group:space', label: '空间管理', collapsedLabel: '空间', icon: <svg />, children: [
        { key: '/projects', label: '项目管理', icon: <svg /> },
        { key: '/requirements', label: '需求管理', icon: <svg /> },
    ] },
    { key: 'group:cockpit', label: '管理驾驶舱', icon: <svg />, children: [
        { key: '/release', label: '发布看板', icon: <svg /> },
    ] },
];
const props = { collapsed: true, items, selectedKey: '/requirements', currentPath: '/requirements/123', collapsedGroups: new Set<string>(), spaceSelect: null, onToggleGroup: vi.fn() };

describe('collapsed sidebar navigation', () => {
    it('opens on hover without stealing focus and stays open while crossing into the submenu', async () => {
        const onSelect = vi.fn();
        render(<><input aria-label="页面搜索" /><SidebarNavigation {...props} onSelect={onSelect} /></>);
        const input = screen.getByRole('textbox');
        input.focus();
        const user = userEvent.setup();
        const trigger = screen.getByRole('button', { name: '空间管理' });
        await user.hover(trigger);
        const popup = await screen.findByRole('dialog');
        expect(document.activeElement).toBe(input);
        await user.unhover(trigger);
        await user.hover(popup);
        await new Promise((resolve) => setTimeout(resolve, 250));
        expect(screen.getByRole('dialog')).toBe(popup);
        expect(onSelect).not.toHaveBeenCalled();
        await user.unhover(popup);
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        expect(document.activeElement).toBe(input);
    });

    it('switches hovered groups and does not let the old close timer dismiss the new popup', async () => {
        render(<SidebarNavigation {...props} items={[...items, {
            key: 'group:system', label: '系统管理', icon: <svg />, children: [
                { key: '/roles', label: '角色管理', icon: <svg /> },
                { key: '/metrics', label: '数据与度量', icon: <svg /> },
            ],
        }]} onSelect={vi.fn()} />);
        const user = userEvent.setup();
        await user.hover(screen.getByRole('button', { name: '空间管理' }));
        await screen.findByRole('dialog');
        await user.hover(screen.getByRole('button', { name: '系统管理' }));
        await new Promise((resolve) => setTimeout(resolve, 250));
        expect(screen.getAllByRole('dialog')).toHaveLength(1);
        expect(screen.getByRole('link', { name: '角色管理' })).not.toBeNull();
        expect(screen.queryByRole('link', { name: '项目管理' })).toBeNull();
    });

    it('does not open on touch hover and still opens with a touch click', async () => {
        render(<SidebarNavigation {...props} onSelect={vi.fn()} />);
        const trigger = screen.getByRole('button', { name: '空间管理' });
        fireEvent.pointerEnter(trigger, { pointerType: 'touch' });
        expect(screen.queryByRole('dialog')).toBeNull();
        fireEvent.click(trigger);
        expect(await screen.findByRole('dialog')).not.toBeNull();
    });

    it('keeps short labels below collapsed navigation icons and full accessible names', () => {
        const view = render(<SidebarNavigation {...props} onSelect={vi.fn()} />);
        const trigger = screen.getByRole('button', { name: '空间管理' });
        expect(trigger.textContent).toBe('空间');
        expect(trigger.querySelector('svg')).not.toBeNull();
        expect(screen.getByRole('link', { name: '发布看板' }).textContent).toBe('发布看板');
        expect(trigger.title).toBe('空间管理');
        view.rerender(<SidebarNavigation {...props} collapsed={false} onSelect={vi.fn()} />);
        expect(screen.getByRole('button', { name: '收起空间管理' }).textContent).toBe('空间管理');
    });

    it('shows the current workspace in the space popup and updates it without navigation', async () => {
        const onSelect = vi.fn();
        const view = render(<SidebarNavigation {...props} currentSpaceLabel="产品空间" onSelect={onSelect} />);
        await userEvent.click(screen.getByRole('button', { name: '空间管理' }));
        const popup = await screen.findByRole('dialog');
        expect(within(popup).getByText('当前空间')).not.toBeNull();
        expect(within(popup).getByText('产品空间')).not.toBeNull();
        view.rerender(<SidebarNavigation {...props} currentSpaceLabel="研发空间" onSelect={onSelect} />);
        expect(within(popup).getByText('研发空间')).not.toBeNull();
        expect(within(popup).queryByText('产品空间')).toBeNull();
        expect(onSelect).not.toHaveBeenCalled();
    });

    it('marks the current child, renders its icon, and closes after selecting a destination', async () => {
        const onSelect = vi.fn();
        render(<SidebarNavigation {...props} onSelect={onSelect} />);
        const trigger = screen.getByRole('button', { name: '空间管理' });
        fireEvent.click(trigger);
        const current = await screen.findByRole('link', { name: '需求管理' });
        expect(current.getAttribute('aria-current')).toBe('page');
        expect(current.querySelector('svg')).not.toBeNull();
        expect(screen.getByRole('link', { name: '项目管理' }).querySelector('svg')).not.toBeNull();
        expect(trigger.getAttribute('aria-expanded')).toBe('true');
        fireEvent.click(screen.getByRole('link', { name: '项目管理' }));
        expect(onSelect).toHaveBeenCalledExactlyOnceWith('/projects');
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        expect(trigger.getAttribute('aria-expanded')).toBe('false');
    });

    it('opens the only visible child directly with a matching label', async () => {
        const onSelect = vi.fn();
        render(<SidebarNavigation {...props} onSelect={onSelect} />);
        await userEvent.click(screen.getByRole('link', { name: '发布看板' }));
        expect(onSelect).toHaveBeenCalledExactlyOnceWith('/release');
        expect(screen.queryByRole('dialog')).toBeNull();
    });

    it('supports keyboard opening, focuses the current page, and restores focus on Escape', async () => {
        render(<SidebarNavigation {...props} onSelect={vi.fn()} />);
        const user = userEvent.setup();
        const trigger = screen.getByRole('button', { name: '空间管理' });
        trigger.focus();
        await user.keyboard('{Enter}');
        const popup = await screen.findByRole('dialog');
        await waitFor(() => expect(document.activeElement).toBe(within(popup).getByRole('link', { name: '需求管理' })));
        await user.keyboard('{Escape}');
        await waitFor(() => expect(document.activeElement).toBe(trigger));
        expect(screen.queryByRole('dialog')).toBeNull();
    });

    it('keeps only the newly opened group active and focuses inside that group', async () => {
        render(<SidebarNavigation {...props} items={[...items, {
            key: 'group:system', label: '系统管理', icon: <svg />, children: [
                { key: '/roles', label: '角色管理', icon: <svg /> },
                { key: '/metrics', label: '数据与度量', icon: <svg /> },
            ],
        }]} onSelect={vi.fn()} />);
        const user = userEvent.setup();
        await user.click(screen.getByRole('button', { name: '空间管理' }));
        await user.click(screen.getByRole('button', { name: '系统管理' }));
        expect(screen.getAllByRole('dialog')).toHaveLength(1);
        expect(screen.getByRole('button', { name: '空间管理' }).getAttribute('aria-expanded')).toBe('false');
        await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('link', { name: '角色管理' })));
    });

    it('closes the popup when navigation changes outside the sidebar', async () => {
        const onSelect = vi.fn();
        const view = render(<SidebarNavigation {...props} onSelect={onSelect} />);
        await userEvent.click(screen.getByRole('button', { name: '空间管理' }));
        view.rerender(<SidebarNavigation {...props} currentPath="/projects" selectedKey="/projects" onSelect={onSelect} />);
        expect(screen.queryByRole('dialog')).toBeNull();
        expect(onSelect).not.toHaveBeenCalled();
    });
});

describe('sidebar menu links', () => {
    it('exposes real hrefs and leaves modifier or middle clicks to the browser', async () => {
        const onSelect = vi.fn();
        const getHref = (key: string) => `${key}?spaceId=s1`;
        render(<SidebarNavigation {...props} collapsed={false} getHref={getHref} onSelect={onSelect} />);
        const link = screen.getByRole('link', { name: '项目管理' });
        expect(link.getAttribute('href')).toBe('/projects?spaceId=s1');
        expect(fireEvent.click(link, { metaKey: true })).toBe(true);
        expect(fireEvent.click(link, { ctrlKey: true })).toBe(true);
        expect(fireEvent.click(link, { button: 1 })).toBe(true);
        expect(onSelect).not.toHaveBeenCalled();
        expect(fireEvent.click(link)).toBe(false);
        expect(onSelect).toHaveBeenCalledExactlyOnceWith('/projects');
    });

    it('gives collapsed direct entries and popup entries the same hrefs', async () => {
        render(<SidebarNavigation {...props} getHref={(key) => `${key}?spaceId=s1`} onSelect={vi.fn()} />);
        expect(screen.getByRole('link', { name: '发布看板' }).getAttribute('href')).toBe('/release?spaceId=s1');
        fireEvent.click(screen.getByRole('button', { name: '空间管理' }));
        expect((await screen.findByRole('link', { name: '需求管理' })).getAttribute('href')).toBe('/requirements?spaceId=s1');
    });
});
