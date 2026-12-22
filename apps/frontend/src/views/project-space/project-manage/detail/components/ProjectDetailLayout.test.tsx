import { fireEvent, render, screen } from '@testing-library/react';
import { createPortal } from 'react-dom';
import { expect, it, vi } from 'vitest';
import { ProjectDetailLayout, ProjectPropertiesToggle, shouldDismissProjectDetail } from './ProjectDetailLayout';

it('ignores a portal Escape delivered to the drawer window listener after the menu unmounts', () => {
    const { container } = render(<div className="project-detail-drawer"><button>关闭</button></div>);
    const target = screen.getByRole('button', { name: '关闭' });
    expect(shouldDismissProjectDetail({ type: 'keydown', defaultPrevented: false, target })).toBe(true);
    expect(shouldDismissProjectDetail({ type: 'keydown', defaultPrevented: true, target })).toBe(false);
    const detachedMenuItem = document.createElement('button');
    expect(shouldDismissProjectDetail({ type: 'keydown', defaultPrevented: false, target: detachedMenuItem })).toBe(false);
    expect(shouldDismissProjectDetail({ type: 'click', defaultPrevented: false, target: container })).toBe(true);
});

it('opens properties without replacing the active tab; Escape closes only properties and restores focus', () => {
    const outerEscape = vi.fn();
    render(<div onKeyDown={outerEscape}><ProjectDetailLayout header={<ProjectPropertiesToggle />} navigation={<span>概览</span>}
        sidebar={<button>编辑属性</button>}><p>项目正文</p></ProjectDetailLayout></div>);
    const toggle = screen.getByRole('button', { name: '显示属性' });
    fireEvent.click(toggle);
    expect(toggle.getAttribute('aria-expanded')).toBe('true');
    expect(screen.getByText('项目正文')).toBeTruthy();
    fireEvent.keyDown(screen.getByRole('button', { name: '编辑属性' }), { key: 'Escape' });
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
    expect(document.activeElement).toBe(toggle);
    expect(outerEscape).not.toHaveBeenCalled();
});
it('respects Escape handled by an editor or a portal and allows backdrop dismissal', () => {
    render(<ProjectDetailLayout header={<ProjectPropertiesToggle />} navigation={null}
        sidebar={createPortal(<button>弹层内容</button>, document.body)}>
        <input aria-label="编辑描述" onKeyDown={event => event.preventDefault()} />
    </ProjectDetailLayout>);
    const toggle = screen.getByRole('button', { name: '显示属性' });
    fireEvent.click(toggle);
    fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Escape' });
    fireEvent.keyDown(screen.getByRole('button', { name: '弹层内容' }), { key: 'Escape' });
    expect(toggle.getAttribute('aria-expanded')).toBe('true');
    fireEvent.click(screen.getByRole('button', { name: '收起属性' }));
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
    expect(document.activeElement).toBe(toggle);
});
