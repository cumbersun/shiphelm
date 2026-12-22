import { afterEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { PermissionPicker, ApprovalPanel } from './Permissions';
import { selectionPayload } from './RequestContextPicker';
const api = vi.hoisted(() => ({ localGet: vi.fn() }));
vi.mock('./api', () => ({ localGet: api.localGet }));
afterEach(() => { cleanup(); vi.clearAllMocks(); });
function mount(child: React.ReactNode) { vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addEventListener() {}, removeEventListener() {} })); return render(<ThemeProvider>{child}</ThemeProvider>); }
test('defaults to ask; unsupported auto cannot be selected; full is explicit', async () => {
    const change = vi.fn(); mount(<PermissionPicker onChange={change} />);
    fireEvent.click(screen.getByRole('button', { name: '执行权限：请求批准' }));
    expect(screen.getByRole('button', { name: /帮我批准/ }).hasAttribute('disabled')).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: /完全访问/ }));
    expect(change).toHaveBeenCalledWith('full');
    expect(selectionPayload({ skills: [], permissionMode: 'auto' })).toEqual({ permission_mode: 'auto' });
});
const row = { id: 'nonce', run_id: 'run', kind: 'item/commandExecution/requestApproval', details: { command: 'curl example.invalid', additionalPermissions: { network: true } } };
test('approval displays scope; denial is run-scoped and cannot be double-submitted', async () => {
    let finish!: () => void;
    api.localGet.mockImplementation((_path: string, body?: unknown) => body ? new Promise<void>(resolve => { finish = resolve; }) : Promise.resolve({ items: [row] }));
    mount(<ApprovalPanel runID="run" />);
    await screen.findByText(/curl example.invalid/);
    expect(screen.getByText(/额外权限/)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '拒绝' }));
    fireEvent.click(screen.getByRole('button', { name: '拒绝' }));
    expect(api.localGet).toHaveBeenCalledWith('/approvals', { run_id: 'run', id: 'nonce', allow: false });
    expect(api.localGet.mock.calls.filter(call => call[1]).length).toBe(1);
    finish(); await waitFor(() => expect(screen.queryByRole('button', { name: '拒绝' })).toBeNull());
});
test('switching conversation discards stale pending approvals', async () => {
    let finish!: (value: unknown) => void;
    api.localGet.mockImplementation((path: string) => path.includes('old') ? new Promise(resolve => { finish = resolve; }) : Promise.resolve({ items: [] }));
    const { rerender } = mount(<ApprovalPanel runID="old" />);
    rerender(<ThemeProvider><ApprovalPanel runID="new" /></ThemeProvider>);
    finish({ items: [row] });
    await waitFor(() => expect(api.localGet).toHaveBeenCalledWith('/approvals?run_id=new'));
    expect(screen.queryByRole('button', { name: '拒绝' })).toBeNull();
});

test('real approval hides transport metadata without hiding requested access', async () => {
    api.localGet.mockResolvedValue({items:[{...row,details:{command:'printf test',cwd:'/workspace',commandActions:[{command:'printf test'}],kind:'command',environmentId:'local',startedAtMs:123,additionalPermissions:{network:true},grantRoot:'/outside',changes:[{path:'/outside/proof',diff:'+test'}]}}]});
    mount(<ApprovalPanel runID="run"/>);
    const detail=await screen.findByText(/执行命令：printf test/);
    expect(detail.textContent).toContain('额外权限');
    expect(detail.textContent).toContain('/outside/proof');
    expect(detail.textContent).not.toMatch(/commandActions|environmentId|startedAtMs|kind：/);
});

test('Cursor disables unsupported native permission modes', () => {
    const change = vi.fn(); mount(<PermissionPicker provider="cursor" supportsAuto={false} supportsFull={false} onChange={change} />);
    fireEvent.click(screen.getByRole('button', { name: '执行权限：请求批准' }));
    for (const name of [/帮我批准/, /完全访问/]) {
        const button = screen.getByRole('button', { name });
        expect(button.hasAttribute('disabled')).toBe(true);
        fireEvent.click(button);
    }
    expect(change).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: /请求批准.*按 CLI 权限规则/ }).hasAttribute('disabled')).toBe(false);
});


test('Cursor file approval shows paths, before/after content and truncation notice', async () => {
    api.localGet.mockResolvedValue({ items: [{ ...row, details: { provider: 'cursor', action: '修改文档', locations: [{ path: '/workspace/readme.md' }], changes: [{ path: '/workspace/readme.md', oldText: 'before', newText: 'after' }], truncated: '部分变更未显示' } }] });
    mount(<ApprovalPanel runID="run" />);
    const detail = await screen.findByText(/操作：修改文档/);
    expect(detail.textContent).toContain('/workspace/readme.md');
    expect(detail.textContent).toContain('before');
    expect(detail.textContent).toContain('after');
    expect(detail.textContent).toContain('部分变更未显示');
});

test.each(['auto', 'full'] as const)('Cursor supports native %s when advertised', mode => {
    const change = vi.fn(); mount(<PermissionPicker provider="cursor" supportsAuto supportsFull onChange={change} />);
    fireEvent.click(screen.getByRole('button', { name: '执行权限：请求批准' }));
    fireEvent.click(screen.getByRole('button', { name: mode === 'auto' ? /帮我批准/ : /完全访问/ }));
    expect(change).toHaveBeenCalledWith(mode);
});
