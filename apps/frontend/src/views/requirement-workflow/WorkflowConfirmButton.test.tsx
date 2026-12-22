import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { WorkflowConfirmButton } from './WorkflowConfirmButton';
import { get } from '../local-conversation/api';
vi.mock('../local-conversation/api', () => ({ get: vi.fn() }));
beforeEach(() => vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} })));
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.unstubAllGlobals(); });
function mount() { const confirm = vi.fn().mockResolvedValue(undefined); render(<ThemeProvider><WorkflowConfirmButton stepId="step" onClick={confirm}>完成并继续</WorkflowConfirmButton></ThemeProvider>); return confirm; }
test('running and queued work requires a choice; staying never auto advances', async () => {
    vi.mocked(get).mockResolvedValue({ pending: { running: 1, queued: 2 } });
    const confirm = mount(); fireEvent.click(screen.getByRole('button', { name: '完成并继续' }));
    await screen.findByRole('dialog', { name: '仍有任务未结束' });
    expect(screen.getByText(/1 个任务正在运行、2 个任务等待执行/)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '留在当前节点' }));
    expect(confirm).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '完成并继续' }));
    fireEvent.click(await screen.findByRole('button', { name: '继续下一步' }));
    await waitFor(() => expect(confirm).toHaveBeenCalledTimes(1));
});
test('no pending work confirms directly; status failure stays retryable', async () => {
    vi.mocked(get).mockRejectedValueOnce(new Error('状态读取失败')).mockResolvedValue({ pending: { running: 0, queued: 0 } });
    const confirm = mount(); fireEvent.click(screen.getByRole('button', { name: '完成并继续' }));
    await screen.findByRole('alert'); expect(confirm).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '完成并继续' }));
    await waitFor(() => expect(confirm).toHaveBeenCalledTimes(1));
});
