import { act, fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it, vi } from 'vitest';
import { showNotification } from '@gate/gate-ui';
import { copyText } from '@/utils/clipboard';
import { ListNumberCell, getListEntityNumber } from './ListNumberCell';
import { RequirementNumberCell } from './RequirementNumberCell';

vi.mock('@/utils/clipboard', () => ({ copyText: vi.fn() }));
vi.mock('@gate/gate-ui', () => ({ showNotification: vi.fn() }));
afterEach(() => { vi.clearAllMocks(); vi.useRealTimers(); });

it('copies the public number without opening details and preserves its text during feedback', async () => {
    vi.useFakeTimers();
    vi.mocked(copyText).mockResolvedValue(true);
    const openDetails = vi.fn();
    render(<div onClick={openDetails}><RequirementNumberCell value="REQ-42" /></div>);
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: '复制需求编号：REQ-42' })); });
    expect(copyText).toHaveBeenCalledWith('REQ-42');
    expect(openDetails).not.toHaveBeenCalled();
    expect(screen.getByText('REQ-42')).toBeTruthy();
    expect(screen.getByRole('status').textContent).toBe('已复制需求编号');
    act(() => { vi.advanceTimersByTime(2000); });
    expect(screen.getByRole('status').textContent).toBe('');
});

it('supports Enter and Space without triggering the row', async () => {
    vi.mocked(copyText).mockResolvedValue(true);
    const user = userEvent.setup();
    const openDetails = vi.fn();
    render(<div onClick={openDetails}><RequirementNumberCell value="REQ-42" /></div>);
    await user.tab();
    expect(document.activeElement).toBe(screen.getByRole('button'));
    await user.keyboard('{Enter}');
    await user.keyboard(' ');
    expect(copyText).toHaveBeenCalledTimes(2);
    expect(openDetails).not.toHaveBeenCalled();
});

it('keeps the number and permits retry after a copy failure', async () => {
    vi.mocked(copyText).mockResolvedValueOnce(false).mockResolvedValueOnce(true);
    render(<RequirementNumberCell value="REQ-42" />);
    await act(async () => { fireEvent.click(screen.getByRole('button')); });
    expect(showNotification).toHaveBeenCalledWith({ type: 'error', message: '复制失败，请重试' });
    expect(screen.getByRole('status').textContent).toBe('');
    await act(async () => { fireEvent.click(screen.getByRole('button')); });
    expect(screen.getByRole('status').textContent).toBe('已复制需求编号');
});

it('does not offer copying for a missing number', () => {
    render(<RequirementNumberCell />);
    expect(screen.queryByRole('button')).toBeNull();
    expect(screen.getByText('-')).toBeTruthy();
});

it('ignores stale copy results when the row changes', async () => {
    let resolveCopy!: (ok: boolean) => void;
    vi.mocked(copyText).mockReturnValue(new Promise(resolve => { resolveCopy = resolve; }));
    const { rerender } = render(<RequirementNumberCell value="REQ-42" />);
    fireEvent.click(screen.getByRole('button'));
    rerender(<RequirementNumberCell value="REQ-43" />);
    await act(async () => { resolveCopy(true); });
    expect(screen.getByText('REQ-43')).toBeTruthy();
    expect(screen.getByRole('status').textContent).toBe('');
});

it('copies a BUG number with the correct object label', async () => {
    vi.mocked(copyText).mockResolvedValue(true);
    render(<ListNumberCell value="BUG-42" entityLabel="BUG" />);
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: '复制BUG编号：BUG-42' })); });
    expect(copyText).toHaveBeenCalledWith('BUG-42');
    expect(screen.getByRole('status').textContent).toBe('已复制BUG编号');
});

it('never presents a linked requirement number as the current BUG or task number', () => {
    expect(getListEntityNumber({ requirementNo: 'REQ-1', bugNo: 'BUG-2' }, 'bugs')).toBe('BUG-2');
    expect(getListEntityNumber({ requirementNo: 'REQ-1', missionNo: 'TASK-2' }, 'tasks')).toBe('TASK-2');
    expect(getListEntityNumber({ requirementNo: 'REQ-1' }, 'bugs')).toBeUndefined();
});
