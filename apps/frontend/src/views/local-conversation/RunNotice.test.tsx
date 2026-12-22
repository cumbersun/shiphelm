import * as clipboard from '@/utils/clipboard';
import { expect, test, vi } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { RunNotice, isRunErrorText } from './RunNotice';

test('Cursor plan restriction shows actionable guidance and preserves original diagnostic', async () => {
    const raw = 'Upgrade your plan to continue';
    const run = { id: 'cursor-plan', provider: 'cursor', status: 'failed', persisted_through_seq: 0, status_reason_code: 'provider_quota_exhausted', status_reason_message: `Cursor 在执行阶段失败：${raw}`, final_text: raw };
    const view = render(<RunNotice run={run} />);
    expect(view.container.querySelector('strong')?.textContent).toContain('Cursor 可用额度不足或套餐受限，本轮未能完成');
    expect(isRunErrorText(run, raw)).toBe(true);
    expect(isRunErrorText(run, `说明：${raw}`)).toBe(false);
    expect(isRunErrorText({ ...run, status: 'completed' }, raw)).toBe(false);
    const details = view.container.querySelector('details')!;
    details.open = true;
    fireEvent(details, new Event('toggle'));
    await waitFor(() => expect(view.container.querySelector('pre')?.textContent).toContain(raw));
    view.unmount();
});

test('Claude authentication failures show login guidance without opening technical details', () => {
    render(<RunNotice run={{ id: 'auth-failed', provider: 'claude', status: 'failed', persisted_through_seq: 0, status_reason_code: 'provider_authentication_required' }} />);
    expect(screen.getByText(/Claude Code 未登录、登录已过期或凭据无效/)).toBeTruthy();
    expect(screen.getByText(/claude auth login/)).toBeTruthy();
    expect(screen.queryByText(/本轮未能完成/)).toBeNull();
});

test('Codex authentication failure names the tool and login command', () => {
    const view = render(<RunNotice run={{ id: 'codex-auth', provider: 'codex', status: 'failed', persisted_through_seq: 0, status_reason_code: 'provider_failed', status_reason_message: '401 Unauthorized: missing authentication credentials' }} />);
    expect(view.getByText(/Codex 未登录/)).toBeTruthy();
    expect(view.getByText(/codex login/)).toBeTruthy();
});

test.each(['codex', 'cursor', 'claude'])('%s has distinct actionable provider failures', (provider) => {
    for (const [raw, expected] of [
        ['429 insufficient_quota', '可用额度已耗尽'],
        ['credit balance is too low', '账户余额或点数不足'],
        ['429 Too Many Requests', '请求触发限流'],
        ['model_not_found', '当前模型不存在'],
    ]) {
        const view = render(<RunNotice run={{ id: raw, provider, status: 'failed', persisted_through_seq: 0, status_reason_message: raw, final_text: '已完成的正常内容' }} />);
        const notice = view.container.querySelector('.cli-run-notice')!;
        expect(notice.querySelector('strong')?.textContent).toContain(expected);
        expect(notice.querySelectorAll('p')).toHaveLength(1);
        expect(notice.textContent).not.toContain(raw);
        view.unmount();
    }
});

test.each(['cursor', 'codex'])('%s explicit authentication failure takes precedence over interruption', (provider) => {
    const view = render(<RunNotice run={{ id: 'interrupted-auth', provider, status: 'failed', persisted_through_seq: 0, status_reason_code: 'provider_process_interrupted', status_reason_message: 'CLI exited: authentication failed; token=private-token' }} />);
    expect(view.container.querySelector('strong')?.textContent).toContain('登录');
    expect(view.container.textContent).not.toContain('private-token');
    view.unmount();
});

test('error details and copied diagnostic preserve useful fields but redact credentials', async () => {
    const copy = vi.spyOn(clipboard, 'copyText').mockResolvedValue(true);
    const view = render(<RunNotice run={{ id: 'run-123', provider: 'cursor', status: 'failed', persisted_through_seq: 0, status_reason_code: 'provider_quota_exhausted', status_reason_message: 'Cursor 在执行阶段失败（退出码 23）：HTTP 429 usage limit\nAuthorization: Bearer private-bearer\napi_key=private-key\nhttps://private.test/?token=private-url' }} />);
    const details = view.container.querySelector('details')!;
    expect(details.open).toBe(false);
    expect(view.container.querySelector('pre')).toBeNull();
    details.open = true;
    fireEvent(details, new Event('toggle'));
    await waitFor(() => expect(view.container.querySelector('pre')?.textContent).toContain('HTTP 429'));
    expect(view.container.querySelector('pre')?.textContent).toContain('退出码 23');
    expect(view.container.querySelector('pre')?.textContent).toContain('run-123');
    expect(view.container.textContent).not.toContain('private-');
    fireEvent.click(view.getByRole('button', { name: '复制诊断信息' }));
    await view.findByText('已复制');
    expect(copy).toHaveBeenCalledWith(view.container.querySelector('pre')?.textContent);
    copy.mockRestore();
    view.unmount();
});

test('unknown interruption reports uncertainty and completed runs have no error details', () => {
    const view = render(<RunNotice run={{ id: 'unknown', provider: 'codex', status: 'interrupted', persisted_through_seq: 0 }} />);
    expect(view.container.textContent).toContain('已产生的修改可能保留');
    view.rerender(<RunNotice run={{ id: 'ok', provider: 'codex', status: 'completed', persisted_through_seq: 0 }} />);
    expect(view.container.querySelector('details')).toBeNull();
    view.unmount();
});
