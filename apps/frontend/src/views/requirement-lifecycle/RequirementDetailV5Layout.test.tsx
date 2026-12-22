import { expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { createPortal } from 'react-dom';
import { RequirementDetailV5Layout, RequirementPropertiesToggle } from './RequirementDetailV5Layout';

it('opens properties without losing content, and Escape closes only properties and restores focus', () => {
    const outerEscape = vi.fn();
    render(<div onKeyDown={outerEscape}><RequirementDetailV5Layout        header={<RequirementPropertiesToggle />} flow={<p>需求内容</p>} sidebar={<button>属性编辑</button>}
 /></div>);
    const toggle = screen.getByRole('button', { name: '显示属性' });
    fireEvent.click(toggle);
    expect(toggle.getAttribute('aria-expanded')).toBe('true');
    expect(screen.getByText('需求内容')).toBeTruthy();
    fireEvent.keyDown(screen.getByRole('button', { name: '属性编辑' }), { key: 'Escape' });
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
    expect(document.activeElement).toBe(toggle);
    expect(outerEscape).not.toHaveBeenCalled();
});
it('does not swallow Escape owned by nested dialogs or editors', () => {
    render(<RequirementDetailV5Layout header={<RequirementPropertiesToggle />}
        flow={<input aria-label="编辑描述" onKeyDown={e => e.preventDefault()} />}
        sidebar={createPortal(<button>嵌套弹窗</button>, document.body)} />);
    const toggle = screen.getByRole('button', { name: '显示属性' });
    fireEvent.click(toggle);
    fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Escape' });
    expect(toggle.getAttribute('aria-expanded')).toBe('true');
    fireEvent.keyDown(screen.getByRole('button', { name: '嵌套弹窗' }), { key: 'Escape' });
    expect(toggle.getAttribute('aria-expanded')).toBe('true');
});

it('wide properties collapse and reopen without remounting, and narrow overlays keep independent visibility', () => {
    let width = 1000;
    const observers = new Set<() => void>();
    const resize = () => observers.forEach(callback => callback());
    const rect = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(() => ({ width, height: 800, top: 0, left: 0, right: width, bottom: 800, x: 0, y: 0, toJSON() {} }));
    vi.stubGlobal('ResizeObserver', class {
        constructor(private callback: () => void) { observers.add(callback); }
        observe() {} disconnect() { observers.delete(this.callback); } unobserve() {}
    });
    try {
        const outerEscape = vi.fn();
        render(<div onKeyDown={outerEscape}><RequirementDetailV5Layout            header={<RequirementPropertiesToggle />} flow={<button>正文</button>}
            sidebar={<input aria-label="属性草稿" defaultValue="保留草稿" />} /></div>);
        const editor = screen.getByRole('textbox', { name: '属性草稿' });
        const aside = editor.closest('aside')!;
        const toggle = screen.getByRole('button', { name: '隐藏属性' });
        expect(aside.getAttribute('data-open')).toBe('true');
        expect(screen.queryByRole('button', { name: '收起属性' })).toBeNull();
        fireEvent.keyDown(screen.getByRole('button', { name: '正文' }), { key: 'Escape' });
        expect(outerEscape).toHaveBeenCalledOnce();
        fireEvent.click(toggle);
        expect(aside.getAttribute('data-open')).toBe('false');
        fireEvent.click(toggle);
        expect(aside.getAttribute('data-open')).toBe('true');
        expect(screen.getByRole('textbox', { name: '属性草稿' })).toBe(editor);
        act(() => { width = 400; resize(); });
        expect(toggle.getAttribute('aria-expanded')).toBe('false');
        fireEvent.click(toggle);
        expect(screen.getByRole('button', { name: '收起属性' })).toBeTruthy();
        fireEvent.keyDown(editor, { key: 'Escape' });
        expect(toggle.getAttribute('aria-expanded')).toBe('false');
        act(() => { width = 1000; resize(); });
        expect(toggle.getAttribute('aria-expanded')).toBe('true');
    } finally { rect.mockRestore(); vi.unstubAllGlobals(); }
});


it('resizes properties within bounds, preserves drafts, and restores the saved width after the container grows', () => {
    let width = 1100;
    const observers = new Set<() => void>();
    const storedKey = 'codrive:drawer-width:requirement-properties';
    localStorage.removeItem(storedKey);
    vi.stubGlobal('ResizeObserver', class {
        constructor(private callback: () => void) { observers.add(callback); }
        observe() {} disconnect() { observers.delete(this.callback); } unobserve() {}
    });
    vi.stubGlobal('PointerEvent', class extends MouseEvent {
        pointerId: number;
        constructor(type: string, init: PointerEventInit = {}) { super(type, init); this.pointerId = init.pointerId ?? 1; }
    });
    const rect = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
        if (this.matches('aside')) {
            const value = this.closest<HTMLElement>('.requirement-detail-surface')!.style.getPropertyValue('--requirement-properties-width');
            const panelWidth = value.endsWith('px') ? Number.parseFloat(value) : 284;
            return new DOMRect(width - panelWidth, 0, panelWidth, 800);
        }
        return new DOMRect(0, 0, width, 800);
    });
    const tree = <RequirementDetailV5Layout header={<RequirementPropertiesToggle />}
        flow={<p>主体</p>} sidebar={<input aria-label="属性草稿" defaultValue="保留草稿" />} />;
    try {
        const view = render(tree);
        const draft = screen.getByRole('textbox', { name: '属性草稿' });
        const handle = () => screen.getByRole('separator', { name: '调整属性面板宽度' });
        const currentWidth = () => draft.closest<HTMLElement>('.requirement-detail-surface')!.style.getPropertyValue('--requirement-properties-width');
        fireEvent.pointerDown(handle(), { button: 0, clientX: 816 });
        fireEvent.pointerMove(handle(), { clientX: 700 });
        fireEvent.pointerUp(handle(), { clientX: 700 });
        expect(currentWidth()).toBe('400px');
        expect(screen.getByRole('textbox', { name: '属性草稿' })).toBe(draft);
        fireEvent.keyDown(handle(), { key: 'End' });
        expect(currentWidth()).toBe('480px');
        expect(localStorage.getItem(storedKey)).toBe('480');
        act(() => { width = 800; observers.forEach(callback => callback()); });
        expect(currentWidth()).toBe('400px');
        expect(handle().getAttribute('aria-valuemax')).toBe('400');
        expect(localStorage.getItem(storedKey)).toBe('480');
        act(() => { width = 1100; observers.forEach(callback => callback()); });
        expect(currentWidth()).toBe('480px');
        fireEvent.keyDown(handle(), { key: 'Home' });
        expect(currentWidth()).toBe('284px');
        fireEvent.pointerDown(handle(), { button: 0, clientX: 816 });
        fireEvent.pointerUp(handle(), { clientX: 1200 });
        expect(currentWidth()).toBe('284px');
        fireEvent.keyDown(handle(), { key: 'End' });
        fireEvent.click(screen.getByRole('button', { name: '隐藏属性' }));
        expect(screen.queryByRole('separator', { name: '调整属性面板宽度' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '显示属性' }));
        expect(currentWidth()).toBe('480px');
        act(() => { width = 400; observers.forEach(callback => callback()); });
        expect(screen.queryByRole('separator', { name: '调整属性面板宽度' })).toBeNull();
        expect(currentWidth()).toBe('284px');
        act(() => { width = 1100; observers.forEach(callback => callback()); });
        view.unmount();
        render(tree);
        expect(document.querySelector<HTMLElement>('.requirement-detail-surface')!.style.getPropertyValue('--requirement-properties-width')).toBe('480px');
        fireEvent.doubleClick(handle());
        expect(localStorage.getItem(storedKey)).toBeNull();
    } finally {
        rect.mockRestore(); vi.unstubAllGlobals(); localStorage.removeItem(storedKey);
    }
});
