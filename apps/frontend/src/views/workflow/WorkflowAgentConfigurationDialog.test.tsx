import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { WorkflowAgentConfigurationDialog } from './WorkflowAgentConfigurationDialog';

const requestMock = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: requestMock }));

function deferred<T>() {
    let resolve!: (value: T) => void;
    const promise = new Promise<T>((done) => { resolve = done; });
    return { promise, resolve };
}

describe('Agent library configuration import', () => {
    beforeEach(() => { requestMock.get.mockReset(); });
    it('waits for both background refreshes and imports current instructions and enabled Skills instead of cached data', async () => {
        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        client.setQueryData(['agents', 'source', 'detail'], { id: 'source', name: '缓存角色', description: '缓存说明', instruction: '缓存指令', version: '1.0.0' });
        client.setQueryData(['agents', 'source', 'skills'], [{ skillId: 'old-skill', enabled: true }]);
        const detail = deferred<{ data: object }>();
        const skills = deferred<{ data: { list: object[] } }>();
        requestMock.get.mockImplementation((url: string) => url.endsWith('/skills') ? skills.promise : detail.promise);
        const onSave = vi.fn();
        render(<QueryClientProvider client={client}>
            <WorkflowAgentConfigurationDialog
                agent={{ id: 'member', name: '', description: '', instruction: '', capabilities: { skills: [] } }}
                sourceAgentId="source" sources={[{ id: 'source', name: '库角色' }]}
                skillOptions={[
                    { id: 'old-skill', skillKey: 'old', name: '旧 Skill' },
                    { id: 'new-skill', skillKey: 'new', name: '新 Skill' },
                ]}
                onSave={onSave} onClose={vi.fn()}
            />
        </QueryClientProvider>);
        const save = screen.getByRole('button', { name: '保存 Agent 配置' }) as HTMLButtonElement;
        expect(save.disabled).toBe(true);
        await act(async () => { detail.resolve({ data: { id: 'source', name: '最新角色', description: '最新说明', instruction: '最新指令', version: '2.0.0' } }); });
        expect(save.disabled).toBe(true);
        await act(async () => { skills.resolve({ data: { list: [{ skillId: 'new-skill', enabled: true }, { skillId: 'old-skill', enabled: false }] } }); });
        await waitFor(() => expect(save.disabled).toBe(false));
        expect((screen.getByLabelText('Agent 名称') as HTMLInputElement).value).toBe('最新角色');
        fireEvent.click(screen.getByRole('tab', { name: '指令' }));
        expect((screen.getByLabelText('Agent 指令') as HTMLTextAreaElement).value).toBe('最新指令');
        fireEvent.click(screen.getByRole('tab', { name: '能力配置' }));
        expect(Array.from((screen.getByLabelText('Agent Skills') as HTMLSelectElement).selectedOptions, (item) => item.value)).toEqual(['new-skill']);
        fireEvent.click(save);
        expect(onSave).toHaveBeenCalledWith(expect.objectContaining({
            id: 'member', name: '最新角色', instruction: '最新指令', sourceAgentId: 'source', sourceAgentVersion: '2.0.0',
            capabilities: { skills: [expect.objectContaining({ skillId: 'new-skill' })] },
        }));
        client.clear();
    });

    it('refreshes existing library references on open and keeps library content read-only', async () => {
        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        requestMock.get.mockImplementation(async (url: string) => url.endsWith('/skills') ? { data: { list: [] } } : { data: {
            id: 'source', name: '库 Agent', description: '库说明', instruction: '库已更新指令', version: '9.0.0',
            usageRecords: [{ taskId: 'task-usage', taskTitle: '原有任务记录', userId: 'user', userName: '张三', createdAt: '2026-09-20T09:30:00Z' }],
        } });
        const agent = { id: 'member', name: '本地配置名称', description: '本地说明', instruction: '本地修改后的指令', sourceAgentId: 'source', sourceAgentVersion: '1.0.0', capabilities: { skills: [] } };
        const onSave = vi.fn();
        render(<QueryClientProvider client={client}>
            <WorkflowAgentConfigurationDialog agent={agent} sources={[{ id: 'source', name: '库 Agent' }]} skillOptions={[]} onSave={onSave} onClose={vi.fn()} />
        </QueryClientProvider>);
        await waitFor(() => expect((screen.getByLabelText('Agent 名称') as HTMLInputElement).value).toBe('库 Agent'));
        expect((screen.getByLabelText('Agent 名称') as HTMLInputElement).readOnly).toBe(true);
        fireEvent.click(screen.getByRole('tab', { name: '使用记录' }));
        expect(await screen.findByText('原有任务记录')).toBeTruthy();
        expect(screen.getByText(/张三 · .*2026/)).toBeTruthy();
        expect(requestMock.get).toHaveBeenCalledWith('/api/agents/source');
        expect(requestMock.get).toHaveBeenCalledWith('/api/agents/source/skills');
        fireEvent.click(screen.getByRole('tab', { name: '基本信息' }));
        expect((screen.getByLabelText('Agent 名称') as HTMLInputElement).value).toBe('库 Agent');
        fireEvent.click(screen.getByRole('tab', { name: '指令' }));
        expect((screen.getByLabelText('Agent 指令') as HTMLTextAreaElement).value).toBe('库已更新指令');
        fireEvent.click(screen.getByRole('button', { name: '保存 Agent 配置' }));
        expect((screen.getByLabelText('Agent 指令') as HTMLTextAreaElement).readOnly).toBe(true);
        expect(onSave).toHaveBeenCalledWith(expect.objectContaining({ id: agent.id, sourceAgentId: 'source', sourceAgentVersion: '9.0.0', instruction: '库已更新指令' }));
        client.clear();
    });

    it('keeps list history when the detail request fails and refreshes records on retry', async () => {
        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        let attempts = 0;
        requestMock.get.mockImplementation(async (url: string) => {
            if (url.endsWith('/skills')) return { data: { list: [] } };
            if (++attempts === 1) throw new Error('unavailable');
            return { data: {
            id: 'source', name: '库 Agent', description: '', instruction: '最新指令', version: '2', usageRecords: [{ taskId: 'new-task', taskTitle: '最新任务记录', userId: 'user', createdAt: 1_760_000_000 }],
        } }; });
        render(<QueryClientProvider client={client}>
            <WorkflowAgentConfigurationDialog
                agent={{ id: 'member', name: '本地副本', description: '', sourceAgentId: 'source', capabilities: { skills: [] } }}
                sources={[{ id: 'source', name: '库 Agent', usageRecords: [{ taskId: 'old-task', taskTitle: '已有列表记录', userId: 'user', createdAt: 1_760_000_000_000 }] }]}
                skillOptions={[]} onSave={vi.fn()} onClose={vi.fn()}
            />
        </QueryClientProvider>);
        fireEvent.click(screen.getByRole('tab', { name: '使用记录' }));
        expect(screen.getByText('已有列表记录')).toBeTruthy();
        expect(await screen.findByText(/使用记录加载失败/)).toBeTruthy();
        const retryButtons = screen.getAllByRole('button', { name: '重试' });
        fireEvent.click(retryButtons[retryButtons.length - 1]);
        expect(await screen.findByText('最新任务记录')).toBeTruthy();
        expect(screen.queryByText('已有列表记录')).toBeNull();
        expect(attempts).toBe(2);
        client.clear();
    });
});
