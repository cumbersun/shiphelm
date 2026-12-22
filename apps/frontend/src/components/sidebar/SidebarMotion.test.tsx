import { useState } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { SidebarHeader } from './SidebarHeader';
import { SidebarMenuGroup } from './SidebarMenuGroup';

vi.mock('./SidebarMenuItemIcon', () => ({ SidebarMenuItemIcon: () => null }));
afterEach(cleanup);

describe('sidebar motion interactions', () => {
    it('preserves the toggle and its focus when rapidly reversing sidebar direction', () => {
        function Header() {
            const [collapsed, setCollapsed] = useState(false);
            return <SidebarHeader collapsed={collapsed} onCollapsedChange={setCollapsed} />;
        }
        render(<Header />);
        const toggle = screen.getByRole('button', { name: '折叠侧边栏' });
        const activeGlyph = () => toggle.querySelector('svg[data-active="true"]')?.classList;
        expect(activeGlyph()?.contains('tabler-icon-layout-sidebar-left-collapse')).toBe(true);
        toggle.focus();
        fireEvent.click(toggle);
        expect(screen.getByRole('button', { name: '展开侧边栏' })).toBe(toggle);
        expect(screen.getByLabelText('Gate Codrive').getAttribute('aria-hidden')).toBeNull();
        expect(screen.getByText('Gate Codrive').getAttribute('aria-hidden')).toBe('true');
        expect(activeGlyph()?.contains('tabler-icon-layout-sidebar-right-collapse')).toBe(true);
        expect(document.activeElement).toBe(toggle);
        fireEvent.click(toggle);
        expect(screen.getByRole('button', { name: '折叠侧边栏' })).toBe(toggle);
        expect(screen.getByText('Gate Codrive').getAttribute('aria-hidden')).toBeNull();
        expect(activeGlyph()?.contains('tabler-icon-layout-sidebar-left-collapse')).toBe(true);
        expect(document.activeElement).toBe(toggle);
    });

    it('keeps group content mounted for reversal but makes closed content inert', () => {
        const item = { key: 'group:space', label: '空间管理', icon: null, children: [{ key: '/projects', label: '项目管理', icon: null }] };
        const props = { item, selectedKey: '/projects', onToggle: vi.fn(), onSelect: vi.fn(), spaceSelect: <button>切换空间</button> };
        const view = render(<SidebarMenuGroup {...props} collapsed={false} />);
        const entry = screen.getByRole('button', { name: '切换空间' });
        entry.focus();
        view.rerender(<SidebarMenuGroup {...props} collapsed />);
        expect(entry.isConnected).toBe(true);
        expect(entry.closest('[inert]')).not.toBeNull();
        expect(entry.closest('[aria-hidden="true"]')).not.toBeNull();
        const toggle = screen.getByRole('button', { name: '展开空间管理' });
        expect(document.activeElement).toBe(toggle);
        expect(toggle.getAttribute('aria-expanded')).toBe('false');
        view.rerender(<SidebarMenuGroup {...props} collapsed={false} />);
        expect(screen.getByRole('button', { name: '切换空间' })).toBe(entry);
        expect(entry.closest('[inert]')).toBeNull();
        fireEvent.click(screen.getByRole('link', { name: '项目管理' }));
        expect(props.onSelect).toHaveBeenCalledWith('/projects');
    });
});
