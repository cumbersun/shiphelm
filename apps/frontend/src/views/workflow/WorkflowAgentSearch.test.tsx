import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ThemeProvider } from '@gate/gate-ui';
import { expect, test, vi } from 'vitest';
import { WorkflowAgentConfigurationDialog } from './WorkflowAgentConfigurationDialog';

// Exercise the actual Select: the shared lightweight mock cannot validate search.
vi.unmock('@gate/gate-ui');
const api = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: api }));

test('search filters Agent names without importing until selection and preserves the selected configuration', async () => {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    api.get.mockImplementation(async (url: string) => ({ data: url.endsWith('/skills')
        ? { list: [{ skillId: 'review-skill', enabled: true }, { skillId: 'disabled-skill', enabled: false }] }
        : { id: 'review', name: '需求审查 Agent', description: '审查说明', instruction: '审查指令', version: '2.0.0' } }));
    const save = vi.fn();
    try {
        render(<ThemeProvider><QueryClientProvider client={client}>
            <WorkflowAgentConfigurationDialog
                agent={{ id: 'member', name: '', description: '', instruction: '', capabilities: { skills: [] } }}
                sources={[{ id: 'review', name: '需求审查 Agent' }, { id: 'design', name: '方案设计 Agent' }]}
                skillOptions={[]} onSave={save} onClose={vi.fn()}
            />
        </QueryClientProvider></ThemeProvider>);
        const input = screen.getByLabelText('从 Agent 库导入') as HTMLInputElement;
        expect(input.readOnly).toBe(false);
        fireEvent.click(input);
        expect(await screen.findByRole('option', { name: '方案设计 Agent' })).toBeTruthy();
        fireEvent.change(input, { target: { value: '审查' } });
        expect(screen.getByRole('option', { name: '需求审查 Agent' })).toBeTruthy();
        expect(screen.queryByRole('option', { name: '方案设计 Agent' })).toBeNull();
        expect(api.get).not.toHaveBeenCalled();
        fireEvent.change(input, { target: { value: '不存在' } });
        expect(screen.queryAllByRole('option')).toHaveLength(0);
        fireEvent.change(input, { target: { value: '' } });
        expect(screen.getAllByRole('option')).toHaveLength(2);
        fireEvent.change(input, { target: { value: '审查' } });
        fireEvent.click(screen.getByRole('option', { name: '需求审查 Agent' }));
        await waitFor(() => expect((screen.getByLabelText('Agent 名称') as HTMLInputElement).value).toBe('需求审查 Agent'));
        expect((screen.getByLabelText('Agent 名称') as HTMLInputElement).readOnly).toBe(true);
        expect(api.get).toHaveBeenCalledWith('/api/agents/review');
        expect(api.get).toHaveBeenCalledWith('/api/agents/review/skills');
        expect(api.get).toHaveBeenCalledTimes(2);
        // Searching again without choosing must not replace the imported Agent.
        fireEvent.focus(input);
        fireEvent.change(input, { target: { value: '设计' } });
        expect(await screen.findByRole('option', { name: '方案设计 Agent' })).toBeTruthy();
        fireEvent.blur(input);
        expect(input.value).toBe('需求审查 Agent');
        expect(api.get).toHaveBeenCalledTimes(2);
        fireEvent.click(screen.getByRole('button', { name: '保存 Agent 配置' }));
        expect(save).toHaveBeenCalledWith(expect.objectContaining({
            id: 'member', sourceAgentId: 'review', sourceAgentVersion: '2.0.0',
            name: '需求审查 Agent', instruction: '审查指令',
            capabilities: { skills: [expect.objectContaining({ skillId: 'review-skill' })] },
        }));
    } finally { client.clear(); vi.unstubAllGlobals(); }
});
