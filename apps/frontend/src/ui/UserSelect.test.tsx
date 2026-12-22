import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { UserSelect } from './UserSelect';

describe('UserSelect', () => {
    it('uses the Gate UI dropdown target and rotates the shared arrow', () => {
        render(
            <UserSelect
                options={[{ value: 'user-1', label: '测试用户' }]}
                selectedIds={[]}
                onSelectedIdsChange={vi.fn()}
                placeholder="请选择人员"
            />,
        );

        const trigger = screen.getByRole('combobox');
        const arrow = screen.getByTestId('user-select-arrow');
        expect(arrow.classList.contains('rotate-180')).toBe(false);

        fireEvent.click(trigger);
        expect(arrow.classList.contains('rotate-180')).toBe(true);
        expect(screen.getAllByText('测试用户').length).toBeGreaterThan(0);
    });

    it('closes the personnel dropdown before Escape reaches its containing dialog', () => {
        const outerKeyDown = vi.fn();
        render(<div onKeyDown={outerKeyDown}><UserSelect options={[{ value: 'user-1', label: '测试用户' }]}
            placeholder="请选择人员" /></div>);
        const trigger = screen.getByRole('combobox');
        fireEvent.click(trigger);
        expect(trigger.getAttribute('aria-expanded')).toBe('true');
        expect(trigger.getAttribute('data-mantine-stop-propagation')).toBe('true');
        fireEvent.keyDown(trigger, { key: 'Escape' });
        expect(trigger.getAttribute('aria-expanded')).toBe('false');
        expect(trigger.hasAttribute('data-mantine-stop-propagation')).toBe(false);
        expect(outerKeyDown).not.toHaveBeenCalled();
        expect(document.activeElement).toBe(trigger);
        fireEvent.keyDown(trigger, { key: 'Escape' });
        expect(outerKeyDown).toHaveBeenCalledTimes(1);
    });

    it('does not remove selected users while disabled', () => {
        const onChange = vi.fn();
        render(<UserSelect options={[{ value: 'user-1', label: '测试用户' }]} selectedIds={['user-1']}
            onSelectedIdsChange={onChange} placeholder="请选择人员" disabled />);
        const remove = screen.getByRole('button', { name: '移除 测试用户' });
        expect((remove as HTMLButtonElement).disabled).toBe(true);
        fireEvent.click(remove);
        expect(onChange).not.toHaveBeenCalled();
    });
});

it('opens above without scrolling the modal or reserving form space', () => {
    const view = render(<div className="mantine-Modal-body"><UserSelect dropdownPosition="top-start"
        options={[{ value: 'user-1', label: '测试用户' }]} placeholder="请选择人员" /></div>);
    const body = view.container.firstElementChild as HTMLElement;
    const trigger = screen.getByRole('combobox');
    vi.spyOn(body, 'getBoundingClientRect').mockImplementation(() => ({ bottom: 600 } as DOMRect));
    vi.spyOn(trigger, 'getBoundingClientRect').mockImplementation(() => ({ bottom: 500 - body.scrollTop } as DOMRect));
    fireEvent.click(trigger);
    expect(body.scrollTop).toBe(0);
    expect((body.firstElementChild as HTMLElement).style.paddingBottom).toBe('');
    fireEvent.keyDown(trigger, { key: 'Escape' });
    expect((body.firstElementChild as HTMLElement).style.paddingBottom).toBe('');
    expect(trigger.getAttribute('aria-expanded')).toBe('false');
});

it('aligns form field dimensions while retaining the compact dropdown and selected people', () => {
    const onChange = vi.fn();
    render(<UserSelect compact options={[{ value: 'user-1', label: '测试用户' }]} selectedIds={['user-1']}
        onSelectedIdsChange={onChange} placeholder="请选择人员" />);
    const trigger = screen.getByRole('combobox');
    expect(trigger.classList.contains('min-h-10')).toBe(true);
    expect(trigger.classList.contains('rounded-[8px]')).toBe(true);
    expect(trigger.classList.contains('px-3')).toBe(true);
    expect(trigger.classList.contains('min-h-8')).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: '移除 测试用户' }));
    expect(onChange).toHaveBeenCalledWith([]);
});

it('reuses the shared search input in compact dropdowns and filters without losing selections', () => {
    const onChange = vi.fn();
    render(<UserSelect compact options={[{ value: 'one', label: '成员甲' }, { value: 'two', label: '成员乙' }]}
        selectedIds={['one']} onSelectedIdsChange={onChange} placeholder="搜索协作者" />);
    fireEvent.click(screen.getByRole('combobox'));
    const input = screen.getByLabelText('搜索协作者', { selector: 'input' });
    expect(input.closest('.management-search-input')).toBeTruthy();
    fireEvent.change(input, { target: { value: '成员乙' } });
    expect(screen.queryByRole('option', { name: '成员甲' })).toBeNull();
    expect(screen.getByRole('option', { name: '成员乙' })).toBeTruthy();
    expect(screen.getByRole('button', { name: '移除 成员甲' })).toBeTruthy();
    fireEvent.keyDown(input, { key: 'Escape' });
    fireEvent.click(screen.getByRole('combobox'));
    expect((screen.getByLabelText('搜索协作者', { selector: 'input' }) as HTMLInputElement).value).toBe('');
    expect(onChange).not.toHaveBeenCalled();
});
