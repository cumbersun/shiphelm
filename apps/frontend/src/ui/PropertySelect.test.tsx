import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { PropertySelect, PropertyMultiSelect } from './PropertySelect';

vi.mock('@gate/gate-ui', () => ({
    Select: (p: any) => <div data-open={String(p.dropdownOpened)} onKeyDownCapture={p.onKeyDownCapture}>{p.topSection}<input aria-label="选择器" />{p.data.map((item: any) => <button key={item.value} onClick={() => p.onChange(item.value)}>{p.renderOption({ option: item, checked: p.value === item.value })}</button>)}{p.data.length === 0 && p.nothingFound}</div>,
    SearchMultiSelect: (p: any) => <div data-testid="multi" data-min-height={p.minDropdownHeight} data-width={p.popoverWidth}>{p.nothingFound}</div>,
    SearchSelect: () => null,
    Input: ({ value, onChange, placeholder, onPointerDown, onClick }: any) => <input placeholder={placeholder} value={value} onChange={onChange} onPointerDown={onPointerDown} onClick={onClick} />,
    Tooltip: ({ children }: any) => children,
}));

describe('property dropdown shared interaction', () => {
    it('search text does not select an option; selection delegates to the caller', () => {
        const search = vi.fn(); const select = vi.fn();
        render(<PropertySelect data={[{ value: 'a', label: '项目一' }]} onChange={select} renderOption={undefined} search={{ value: '', onChange: search, placeholder: '搜索项目' }} />);
        fireEvent.change(screen.getByPlaceholderText('搜索项目'), { target: { value: '项目' } });
        expect(search).toHaveBeenCalledWith('项目');
        expect(select).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '项目一' }));
        expect(select).toHaveBeenCalledWith('a');
    });
    it('Escape only dismisses the dropdown, and ignores IME composition', () => {
        const close = vi.fn(); const outer = vi.fn();
        render(<div onKeyDown={outer}><PropertySelect data={[]} onDropdownClose={close} /></div>);
        fireEvent.keyDown(screen.getByLabelText('选择器'), { key: 'Escape', isComposing: true });
        expect(close).not.toHaveBeenCalled();
        outer.mockClear();
        fireEvent.keyDown(screen.getByLabelText('选择器'), { key: 'Escape' });
        expect(close).toHaveBeenCalledTimes(1);
        expect(outer).not.toHaveBeenCalled();
    });
    it('closes an uncontrolled menu on Escape without requiring a page callback', () => {
        render(<PropertySelect defaultDropdownOpened data={[]} />);
        fireEvent.keyDown(screen.getByLabelText('选择器'), { key: 'Escape' });
        expect(screen.getByLabelText('选择器').parentElement?.getAttribute('data-open')).toBe('false');
    });
    it('uses a content-sized multi menu and shared empty feedback', () => {
        render(<PropertyMultiSelect menuKind="requirement" data={[]} value={[]} onChange={() => {}} />);
        expect(screen.getByTestId('multi').getAttribute('data-min-height')).toBe('0');
        expect(screen.getByTestId('multi').getAttribute('data-width')).toBe('min(480px, calc(100vw - 32px))');
        expect(screen.getByText('无匹配结果')).toBeTruthy();
    });
});
