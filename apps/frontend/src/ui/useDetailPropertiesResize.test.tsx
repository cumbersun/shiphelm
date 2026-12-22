import { afterEach, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { useDetailPropertiesResize } from './useDetailPropertiesResize';

function Panel({ entity, narrow = false, open = true }: { entity: string; narrow?: boolean; open?: boolean }) {
    const resize = useDetailPropertiesResize(`${entity}-properties`, open, narrow);
    return <div ref={resize.bodyRef}><aside ref={resize.propertiesRef} style={{ width: resize.width }}><input aria-label="草稿" defaultValue="保留" /></aside>{resize.handle}</div>;
}
afterEach(() => { vi.restoreAllMocks(); localStorage.clear(); });
it('keeps entity preferences independent, hides the handle in narrow/closed panels and preserves mounted drafts', () => {
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 0, 1000, 700));
    localStorage.setItem('codrive:drawer-width:project-properties', '360');
    localStorage.setItem('codrive:drawer-width:bug-properties', '400');
    const view = render(<Panel entity="project" />);
    const input = screen.getByRole('textbox');
    expect(input.closest('aside')!.style.width).toBe('360px');
    view.rerender(<Panel entity="bug" />);
    expect(input.closest('aside')!.style.width).toBe('400px');
    fireEvent.keyDown(screen.getByRole('separator'), { key: 'Home' });
    expect(localStorage.getItem('codrive:drawer-width:bug-properties')).toBe('284');
    expect(localStorage.getItem('codrive:drawer-width:project-properties')).toBe('360');
    view.rerender(<Panel entity="bug" narrow />);
    expect(screen.queryByRole('separator')).toBeNull();
    expect(screen.getByRole('textbox')).toBe(input);
    view.rerender(<Panel entity="bug" open={false} />);
    expect(screen.queryByRole('separator')).toBeNull();
});
