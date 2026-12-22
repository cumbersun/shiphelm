import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { TaskEstimateCell } from './TaskEstimateCell';
const mocks = vi.hoisted(() => ({ patch: vi.fn(), error: vi.fn() }));
vi.mock('@/api/workItemsApi', () => ({ usePatchWorkItemMutation: () => ({ mutateAsync: mocks.patch, isPending: false }) }));
vi.mock('@/utils/errorToast', () => ({ showErrorToast: mocks.error }));
afterEach(cleanup);
beforeEach(() => { mocks.patch.mockReset().mockResolvedValue({}); mocks.error.mockReset(); });
const mount = (readOnly = false) => { render(<TaskEstimateCell id="work-1" estimateDays={1.5} readOnly={readOnly} />); return screen.getByRole('textbox', { name: '预估工时（人天）' }) as HTMLInputElement; };
test('回显预估工时，失焦提交数值，支持一位小数和零', async () => {
    const input = mount(); expect(input.value).toBe('1.5');
    fireEvent.change(input, { target: { value: '2.3' } }); fireEvent.blur(input);
    await waitFor(() => expect(mocks.patch).toHaveBeenCalledWith({ id: 'work-1', patch: { estimate_days: 2.3 } }));
    fireEvent.change(input, { target: { value: '0' } }); fireEvent.blur(input);
    await waitFor(() => expect(mocks.patch).toHaveBeenCalledWith({ id: 'work-1', patch: { estimate_days: 0 } }));
});

test('在预估工时数值后展示人天单位', () => {
    mount();
    expect(screen.getByText('人天')).toBeTruthy();
});
test('不接受负数或超过一位小数，清空提交 null', async () => {
    const input = mount();
    for (const value of ['-1', '1.23']) { fireEvent.change(input, { target: { value } }); expect(input.value).toBe('1.5'); }
    fireEvent.change(input, { target: { value: '' } }); fireEvent.blur(input);
    await waitFor(() => expect(mocks.patch).toHaveBeenCalledWith({ id: 'work-1', patch: { estimate_days: null } }));
    expect(input.value).toBe('');
});
test('编辑中服务端回流不覆盖草稿，切换任务重新回显', () => {
    const { rerender } = render(<TaskEstimateCell id="work-1" estimateDays={1.5} />);
    const input = screen.getByRole('textbox', { name: '预估工时（人天）' }) as HTMLInputElement;
    fireEvent.focus(input); fireEvent.change(input, { target: { value: '2.5' } });
    rerender(<TaskEstimateCell id="work-1" estimateDays={1.5} />);
    expect(input.value).toBe('2.5');
    rerender(<TaskEstimateCell id="work-2" estimateDays={3} />);
    expect(input.value).toBe('3');
});
test('只读时禁用编辑', () => { expect(mount(true).disabled).toBe(true); });
test('保存失败保留输入并允许重试', async () => {
    mocks.patch.mockRejectedValueOnce(new Error('失败'));
    const input = mount(); fireEvent.change(input, { target: { value: '2' } }); fireEvent.blur(input);
    await waitFor(() => expect(mocks.error).toHaveBeenCalled()); expect(input.value).toBe('2');
    fireEvent.blur(input); await waitFor(() => expect(mocks.patch).toHaveBeenCalledTimes(2));
});
