import { showNotification } from '@gate/gate-ui';
import { beforeEach, afterEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, act } from '@testing-library/react';
import { ResearchStepPanel } from './ResearchStepPanel';
import { request } from '@/utils/request';
import type { StepDetail } from './runtimeApi';
vi.mock('@/utils/request', () => ({ request: { post: vi.fn(), get: vi.fn() } }));
vi.mock('@gate/gate-ui', () => ({ showNotification: vi.fn() }));
const production = { name: 'Cosignal', scheme: 'cosignal' };
let configuredApp = production;
const pollGet = vi.fn();
const launch = { appConfig: production, launchId: 'one', launchUrl: 'cosignal://workflow/open?ticket=short', downloadPageUrl: 'https://download.example/cosignal', expiresAt: '2099-01-01' };
async function mount() {
    await act(async () => { render(<ResearchStepPanel detail={{ config: { name: '竞品调研' }, step: { inputRevision: 1 } } as StepDetail} url="/step" editable refetch={vi.fn().mockResolvedValue(undefined)} />); });
}
beforeEach(() => { configuredApp = production; vi.mocked(request.get).mockImplementation((path: string) => path.endsWith('/app-config') ? Promise.resolve({ data: configuredApp }) : pollGet()); });
afterEach(() => { cleanup(); vi.resetAllMocks(); vi.unstubAllGlobals(); vi.unstubAllEnvs(); vi.useRealTimers(); });
test.each(['reject', 'not-ok'])('native launch %s shows safe help, download and a fresh-ticket retry', async mode => {
    const openExternal = vi.fn();
    if (mode === 'reject') openExternal.mockRejectedValueOnce(Error('OS ERROR /private/secret ticket=short'));
    else openExternal.mockResolvedValueOnce({ ok: false });
    openExternal.mockResolvedValue({ ok: true });
    vi.stubGlobal('aicpDesktop', { openExternal });
    vi.mocked(request.post).mockResolvedValue({ data: launch });
    await mount(); fireEvent.click(screen.getByRole('button', { name: '打开 Cosignal' }));
    await waitFor(() => expect(showNotification).toHaveBeenCalledWith({ type: 'error', message: '未能打开 Cosignal，请重试或在应用中查看提示。' }));
    expect(screen.queryByRole('alert')).toBeNull();
    expect(document.body.textContent).not.toContain('OS ERROR');
    expect(screen.getByRole('link', { name: '下载 Cosignal' }).getAttribute('href')).toBe('/api/cosignal/releases/download');
    fireEvent.click(screen.getByRole('button', { name: '重新打开' }));
    await waitFor(() => expect(openExternal).toHaveBeenCalledTimes(2));
    expect(request.post).toHaveBeenCalledTimes(2);
    expect(screen.queryByRole('alert')).toBeNull();
});
test('launch API failure is distinct, suppresses generic toast and never calls OS', async () => {
    const openExternal = vi.fn(); vi.stubGlobal('aicpDesktop', { openExternal });
    vi.mocked(request.post).mockRejectedValue(Error('SQL private detail'));
    await mount(); fireEvent.click(screen.getByRole('button', { name: '打开 Cosignal' }));
    await waitFor(() => expect(showNotification).toHaveBeenCalledWith({ type: 'error', message: '获取 Cosignal 启动信息失败，请稍后重试。' }));
    expect(openExternal).not.toHaveBeenCalled();
    expect(request.post).toHaveBeenCalledWith('/step/research-launches', { expectedInputRevision: 1 }, { skipErrorToast: true });
    expect(document.body.textContent).not.toContain('SQL');
});
test.each([undefined, 'javascript:alert(1)', 'not a URL'])('missing or unsafe download %s does not block app launch', async downloadPageUrl => {
    const openExternal = vi.fn().mockResolvedValue({ ok: true }); vi.stubGlobal('aicpDesktop', { openExternal });
    vi.mocked(request.post).mockResolvedValue({ data: { ...launch, downloadPageUrl } });
    await mount(); fireEvent.click(screen.getByRole('button', { name: '打开 Cosignal' }));
    await waitFor(() => expect(openExternal).toHaveBeenCalledOnce());
    expect(screen.getByRole('link', { name: '下载 Cosignal' }).getAttribute('href')).toBe('/api/cosignal/releases/download');
    expect(showNotification).not.toHaveBeenCalled();

    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.getByRole('status').textContent).toContain('等待 Cosignal 确认');
});
test('connection confirmation clears launch failure and preserves download after polling stops', async () => {
    vi.useFakeTimers();
    vi.stubGlobal('aicpDesktop', { openExternal: vi.fn().mockRejectedValue(Error('native failure')) });
    vi.mocked(request.post).mockResolvedValue({ data: launch });
    pollGet.mockResolvedValue({ data: { status: 'redeemed' } });
    await mount(); await act(async () => { fireEvent.click(screen.getByRole('button', { name: '打开 Cosignal' })); });
    await act(async () => { await vi.advanceTimersByTimeAsync(2500); });
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.getByRole('status').textContent).toContain('打开请求已确认');
    expect(screen.getByRole('link', { name: '下载 Cosignal' })).toBeTruthy();
});

test('initial entry uses configured branding and explains first-time installation', async () => {
    await mount();
    expect(screen.getByRole('img', { name: 'Cosignal' }).getAttribute('src')).toBe('/cosignal-icon.png');
    expect(screen.getByText('首次使用？请下载并安装到「应用程序」，启动一次后再点击打开。')).toBeTruthy();
    expect(screen.queryByText(/COSIGNAL ·/)).toBeNull();
    expect(screen.queryByText('完成竞品分析，回传报告与截图')).toBeNull();
    expect(screen.queryByText(/暂无下载地址/)).toBeNull();
    expect(showNotification).not.toHaveBeenCalled();
});
test('poll errors notify once during an outage; expiry notifies and removes waiting state', async () => {
    vi.useFakeTimers();
    vi.stubGlobal('aicpDesktop', { openExternal: vi.fn().mockResolvedValue({ ok: true }) });
    vi.mocked(request.post).mockResolvedValue({ data: launch });
    pollGet.mockRejectedValue(Error('private network error'));
    await mount(); await act(async () => { fireEvent.click(screen.getByRole('button', { name: '打开 Cosignal' })); });
    await act(async () => { await vi.advanceTimersByTimeAsync(7500); });
    expect(showNotification).toHaveBeenCalledTimes(1);
    pollGet.mockResolvedValue({ data: { status: 'expired' } });
    await act(async () => { await vi.advanceTimersByTimeAsync(2500); });
    expect(showNotification).toHaveBeenLastCalledWith({ type: 'warning', message: '打开请求已过期，请重新打开。' });
    expect(screen.queryByRole('status')).toBeNull();
});

test('development launch uses the dedicated scheme and displays CosignalDev', async () => {
    configuredApp = { ...production, name: 'ConfiguredLab', scheme: 'configured-lab' };
    const openExternal = vi.fn().mockResolvedValue({ ok: true }); vi.stubGlobal('aicpDesktop', { openExternal });
    vi.mocked(request.post).mockResolvedValue({ data: { ...launch, appConfig: configuredApp, launchUrl: 'configured-lab://workflow/open?ticket=short' } });
    await mount(); fireEvent.click(screen.getByRole('button', { name: '打开 ConfiguredLab' }));
    await waitFor(() => expect(openExternal).toHaveBeenCalledWith('configured-lab://workflow/open?ticket=short'));
    expect(screen.getByRole('heading').textContent).toContain('ConfiguredLab');
});

test('missing config disables launch and offers retry', async () => {
    vi.mocked(request.get).mockRejectedValue(Error('missing config'));
    await mount(); expect(screen.getByRole('button', { name: '打开 调研应用' })).toHaveProperty('disabled', true);
    expect(screen.getByRole('alert').textContent).toContain('配置未就绪');
    expect(request.post).not.toHaveBeenCalled();
});
test('mismatched configured protocol never opens another application', async () => {
    const openExternal = vi.fn(); vi.stubGlobal('aicpDesktop', { openExternal });
    vi.mocked(request.post).mockResolvedValue({ data: { ...launch, launchUrl: 'other-app://workflow/open?ticket=short' } });
    await mount(); fireEvent.click(screen.getByRole('button', { name: '打开 Cosignal' }));
    await waitFor(() => expect(showNotification).toHaveBeenCalled()); expect(openExternal).not.toHaveBeenCalled();
});

test('download is available before launching and uses the fixed backend proxy', async () => {
    await mount();
    expect(screen.getByRole('link', { name: '下载 Cosignal' }).getAttribute('href')).toBe('/api/cosignal/releases/download');
    expect(request.post).not.toHaveBeenCalled();
});

async function startPendingLaunch() {
    vi.useFakeTimers();
    vi.stubGlobal('aicpDesktop', { openExternal: vi.fn().mockResolvedValue({ ok: true }) });
    vi.mocked(request.post).mockResolvedValue({ data: launch });
    pollGet.mockResolvedValue({ data: { status: 'pending' } });
    await mount();
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: '打开 Cosignal' })); });
}
function downloadIsPrimary() {
    return screen.getByRole('link', { name: '下载 Cosignal' }).parentElement?.getAttribute('data-download-primary') === 'true';
}
test('no confirmation after eight seconds keeps retry primary without suggesting installation', async () => {
    await startPendingLaunch();
    expect(screen.getByRole('status').textContent).toContain('请在浏览器提示中允许打开应用');
    await act(async () => { await vi.advanceTimersByTimeAsync(7999); });
    expect(downloadIsPrimary()).toBe(false);
    await act(async () => { await vi.advanceTimersByTimeAsync(1); });
    expect(screen.getByRole('status').textContent).toContain('尚未收到 Cosignal 确认');
    expect(screen.getByRole('status').textContent).toContain('若应用已打开，请查看应用内的任务或登录提示');
    expect(screen.queryByText(/未安装 Cosignal/)).toBeNull();
    expect(downloadIsPrimary()).toBe(false);
    expect(screen.getByRole('button', { name: '重新打开' })).toHaveProperty('disabled', false);
    expect(showNotification).not.toHaveBeenCalled();
});
test.each([2500, 10000])('connection at %i ms removes install help and cannot be overwritten by timeout', async delay => {
    await startPendingLaunch();
    await act(async () => { await vi.advanceTimersByTimeAsync(delay - 2500); });
    pollGet.mockResolvedValue({ data: { status: 'redeemed' } });
    await act(async () => { await vi.advanceTimersByTimeAsync(2500); });
    expect(screen.getByRole('status').textContent).toContain('打开请求已确认');
    expect(screen.getByRole('status').textContent).not.toContain('下载安装');
    expect(downloadIsPrimary()).toBe(false);
    const calls = pollGet.mock.calls.length;
    await act(async () => { await vi.advanceTimersByTimeAsync(10000); });
    expect(screen.getByRole('status').textContent).toContain('打开请求已确认');
    expect(pollGet).toHaveBeenCalledTimes(calls);
});
test('retry requests a new ticket and restarts the eight-second guidance timer', async () => {
    await startPendingLaunch();
    await act(async () => { await vi.advanceTimersByTimeAsync(8000); });
    expect(downloadIsPrimary()).toBe(false);
    vi.mocked(request.post).mockResolvedValue({ data: { ...launch, launchId: 'two' } });
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: '重新打开' })); });
    expect(request.post).toHaveBeenCalledTimes(2);
    expect(downloadIsPrimary()).toBe(false);
    await act(async () => { await vi.advanceTimersByTimeAsync(7999); });
    expect(screen.getByRole('status').textContent).toContain('等待 Cosignal 确认');
    await act(async () => { await vi.advanceTimersByTimeAsync(1); });
    expect(downloadIsPrimary()).toBe(false);
});
test('unmount clears polling and guidance timers', async () => {
    await startPendingLaunch();
    cleanup();
    const calls = pollGet.mock.calls.length;
    await act(async () => { await vi.advanceTimersByTimeAsync(10000); });
    expect(pollGet).toHaveBeenCalledTimes(calls);
    expect(vi.getTimerCount()).toBe(0);
});


test('returning from the app immediately checks confirmation without waiting for the next interval', async () => {
    await startPendingLaunch();
    pollGet.mockResolvedValue({ data: { status: 'redeemed' } });
    await act(async () => { window.dispatchEvent(new Event('focus')); });
    expect(screen.getByRole('status').textContent).toContain('打开请求已确认');
    expect(pollGet).toHaveBeenCalledOnce();
});
test('slow status request does not overlap or let focus create another request', async () => {
    await startPendingLaunch();
    let resolve!: (value: unknown) => void;
    pollGet.mockImplementation(() => new Promise(done => { resolve = done; }));
    await act(async () => { await vi.advanceTimersByTimeAsync(10000); window.dispatchEvent(new Event('focus')); });
    expect(pollGet).toHaveBeenCalledOnce();
    await act(async () => { resolve({ data: { status: 'redeemed' } }); });
    expect(screen.getByRole('status').textContent).toContain('打开请求已确认');
});
test('parent refresh callback changes do not reset the status polling interval', async () => {
    vi.useFakeTimers();
    vi.stubGlobal('aicpDesktop', { openExternal: vi.fn().mockResolvedValue({ ok: true }) });
    vi.mocked(request.post).mockResolvedValue({ data: launch });
    pollGet.mockResolvedValue({ data: { status: 'redeemed' } });
    const detail = { step: { inputRevision: 1 } } as StepDetail;
    const refetch = vi.fn().mockResolvedValue(undefined);
    let view!: ReturnType<typeof render>;
    await act(async () => { view = render(<ResearchStepPanel detail={detail} url="/step" editable refetch={vi.fn()} />); });
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: '打开 Cosignal' })); });
    await act(async () => { await vi.advanceTimersByTimeAsync(2000); });
    view.rerender(<ResearchStepPanel detail={detail} url="/step" editable refetch={refetch} />);
    await act(async () => { await vi.advanceTimersByTimeAsync(500); });
    expect(screen.getByRole('status').textContent).toContain('打开请求已确认');
    expect(refetch).toHaveBeenCalledOnce();
});
