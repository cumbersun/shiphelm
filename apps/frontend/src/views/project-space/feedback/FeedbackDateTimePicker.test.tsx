import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { FeedbackDetailInlineField } from './FeedbackDetailInlineField';
import { FeedbackSidebarTextField } from './FeedbackCreateSidebarFields';
import { feedbackDateTimeDisplay } from './FeedbackDateTimePicker';

vi.mock('@/ui/RightDrawer', () => ({ RightDrawer: () => null }));

const initial = '2026-10-12 09:30:15';
const selected = '2026-10-16 10:40:50';
function chooseDateAndTime() {
    fireEvent.click(screen.getByRole('gridcell', { name: '16' }));
    fireEvent.click(screen.getAllByRole('option', { name: '10' })[0]);
    fireEvent.click(screen.getAllByRole('option', { name: '40' })[0]);
    fireEvent.click(screen.getAllByRole('option', { name: '50' })[1]);
}
function detail(onSave = vi.fn().mockResolvedValue(true), value = initial, disabled = false) {
    render(<FeedbackDetailInlineField label="日期时间" dateTime value={value} display={value} disabled={disabled} onSave={onSave} />);
    return onSave;
}

describe('feedback date and time selection', () => {
    it('saves the selected local date and time together only after confirmation', async () => {
        const onSave = detail();
        fireEvent.click(screen.getByRole('button', { name: '选择日期时间' }));
        expect(screen.queryByRole('textbox', { name: '日期时间' })).toBeNull();
        chooseDateAndTime();
        expect(onSave).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '确定' }));
        await waitFor(() => expect(onSave).toHaveBeenCalledExactlyOnceWith(selected));
        expect(screen.getByRole('button', { name: '选择日期时间' })).toBeTruthy();
        expect(document.querySelector('button button')).toBeNull();
    });
    it('discards a partial selection on Escape', () => {
        const onSave = detail();
        fireEvent.click(screen.getByRole('button', { name: '选择日期时间' }));
        chooseDateAndTime();
        const parentEscape = vi.fn();
        document.addEventListener('keydown', parentEscape, true);
        try { fireEvent.keyDown(screen.getByRole('button', { name: '确定' }), { key: 'Escape' }); }
        finally { document.removeEventListener('keydown', parentEscape, true); }
        expect(parentEscape).not.toHaveBeenCalled();
        expect(onSave).not.toHaveBeenCalled();
        expect(screen.getByRole('button', { name: '选择日期时间' }).textContent).toContain(initial);
    });
    it('clears an optional date without changing other fields', async () => {
        const onSave = detail();
        fireEvent.click(screen.getByRole('button', { name: '选择日期时间' }));
        fireEvent.click(screen.getByRole('button', { name: '清除日期时间' }));
        await waitFor(() => expect(onSave).toHaveBeenCalledExactlyOnceWith(''));
    });
    it('does not save an unchanged confirmed date', () => {
        const onSave = detail();
        fireEvent.click(screen.getByRole('button', { name: '选择日期时间' }));
        fireEvent.click(screen.getByRole('button', { name: '确定' }));
        expect(onSave).not.toHaveBeenCalled();
        expect(screen.getByRole('button', { name: '选择日期时间' })).toBeTruthy();
    });
    it('keeps the selected value available when saving fails', async () => {
        const onSave = vi.fn().mockResolvedValue(false);
        detail(onSave);
        fireEvent.click(screen.getByRole('button', { name: '选择日期时间' }));
        chooseDateAndTime();
        await act(async () => fireEvent.click(screen.getByRole('button', { name: '确定' })));
        expect(onSave).toHaveBeenCalledExactlyOnceWith(selected);
        expect(screen.getByRole('button', { name: '选择日期时间' })).toBeTruthy();
        await act(async () => fireEvent.click(screen.getByRole('button', { name: '重试保存' })));
        expect(onSave).toHaveBeenNthCalledWith(2, selected);
    });
    it('respects read-only permissions', () => {
        const onSave = detail(undefined, initial, true);
        const trigger = screen.getByRole('button', { name: '选择日期时间' });
        expect(trigger.hasAttribute('disabled')).toBe(true);
        fireEvent.click(trigger);
        expect(screen.queryByRole('button', { name: '确定' })).toBeNull();
        expect(onSave).not.toHaveBeenCalled();
    });
    it('uses the same picker for creation and returns the confirmed value to the form', () => {
        const onChange = vi.fn();
        render(<FeedbackSidebarTextField label="日期时间" ariaLabel="新反馈 日期时间" dateTime value={initial} disabled={false} onChange={onChange} />);
        fireEvent.click(screen.getByRole('button', { name: '选择新反馈 日期时间' }));
        chooseDateAndTime();
        expect(onChange).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '确定' }));
        expect(onChange).toHaveBeenCalledExactlyOnceWith(selected);
    });
    it('keeps historical ISO values readable and leaves invalid historical text intact', () => {
        expect(feedbackDateTimeDisplay('2026-10-12T09:30:15')).toBe(initial);
        expect(feedbackDateTimeDisplay('历史日期待核实')).toBe('历史日期待核实');
        expect(feedbackDateTimeDisplay('')).toBe('');
    });
});
