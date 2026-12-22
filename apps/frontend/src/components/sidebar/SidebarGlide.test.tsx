import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { SidebarGlide } from './SidebarGlide';

function setup() {
    const onSelect = vi.fn();
    const view = render(<SidebarGlide>
        <button data-sidebar-glide-row onClick={onSelect}><span>项目</span></button>
        <button data-sidebar-glide-row aria-current="page">需求</button>
    </SidebarGlide>);
    const group = view.container.firstElementChild as HTMLElement;
    const project = screen.getByRole('button', { name: '项目' });
    const requirement = screen.getByRole('button', { name: '需求' });
    vi.spyOn(group, 'getBoundingClientRect').mockReturnValue({ left: 10, top: 20 } as DOMRect);
    vi.spyOn(project, 'getBoundingClientRect').mockReturnValue({ left: 18, top: 24, width: 184, height: 32 } as DOMRect);
    vi.spyOn(requirement, 'getBoundingClientRect').mockReturnValue({ left: 18, top: 60, width: 184, height: 32 } as DOMRect);
    return { ...view, group, project, requirement, onSelect, layer: group.querySelector('[data-sidebar-glide-layer]') as HTMLElement };
}

describe('shared sidebar hover background', () => {
    it('appears at the first row, then moves the same layer between rows without changing selection or clicks', () => {
        const { project, requirement, layer, onSelect } = setup();
        fireEvent.pointerOver(screen.getByText('项目'), { pointerType: 'mouse' });
        expect(layer.style.transform).toBe('translate(8px, 4px)');
        expect(layer.style.width).toBe('184px');
        expect(layer.style.height).toBe('32px');
        expect(layer.dataset.travel).toBe('false');
        fireEvent.pointerOver(requirement, { pointerType: 'mouse' });
        expect(layer.style.transform).toBe('translate(8px, 40px)');
        expect(layer.dataset.travel).toBe('true');
        fireEvent.pointerOver(project, { pointerType: 'mouse' });
        expect(layer.style.transform).toBe('translate(8px, 4px)');
        expect(requirement.getAttribute('aria-current')).toBe('page');
        fireEvent.click(project);
        expect(onSelect).toHaveBeenCalledOnce();
    });

    it('fades on leaving and reappears at the new target without travelling from the old position', () => {
        const { group, project, requirement, layer } = setup();
        fireEvent.pointerOver(project, { pointerType: 'mouse' });
        fireEvent.pointerLeave(group);
        expect(layer.style.opacity).toBe('0');
        expect(project.hasAttribute('data-glide-target')).toBe(false);
        fireEvent.pointerOver(requirement, { pointerType: 'mouse' });
        expect(layer.dataset.travel).toBe('false');
        expect(layer.style.opacity).toBe('1');
    });

    it('follows keyboard focus and clears stale geometry on scroll or resize', () => {
        const { project, requirement, layer } = setup();
        fireEvent.focus(project);
        fireEvent.focus(requirement, { relatedTarget: project });
        expect(layer.style.transform).toBe('translate(8px, 40px)');
        fireEvent.scroll(window);
        expect(layer.style.opacity).toBe('0');
        fireEvent.focus(project);
        fireEvent.resize(window);
        expect(layer.style.opacity).toBe('0');
    });

    it('ignores touch and clears the background when its group closes', () => {
        const { group, project, layer, rerender } = setup();
        fireEvent.pointerOver(project, { pointerType: 'touch' });
        expect(layer.style.opacity).toBe('0');
        fireEvent.pointerOver(project, { pointerType: 'mouse' });
        rerender(<SidebarGlide disabled><button data-sidebar-glide-row>项目</button></SidebarGlide>);
        expect(group.querySelector<HTMLElement>('[data-sidebar-glide-layer]')?.style.opacity).toBe('0');
    });

    it('does not jump to the first row over gaps and resumes tracking after scrolling', () => {
        const { group, requirement, layer } = setup();
        fireEvent.pointerOver(requirement, { pointerType: 'mouse' });
        fireEvent.pointerOver(group, { pointerType: 'mouse' });
        expect(layer.style.transform).toBe('translate(8px, 40px)');
        fireEvent.scroll(window);
        fireEvent.pointerMove(requirement, { pointerType: 'mouse' });
        expect(layer.style.opacity).toBe('1');
        expect(layer.dataset.travel).toBe('false');
    });
});
