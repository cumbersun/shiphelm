import { fireEvent, render, screen, within } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { AgentHubDetail } from './AgentHubDetail';
const agent = {
    id: 'a1',
    name: '需求检查 Agent',
    description: '核对业务规则',
    owner: '测试用户',
    scopeType: 'PRIVATE' as const,
    version: '1.8.0',
    callCount: 12,
    favoriteCount: 4,
    isFavorited: false,
    updatedAt: '2026-09-08 10:00:00',
    changeLogs: [
        { version: '1.8.0', note: '补充跨服务依赖检查', createdAt: '2026-09-08 10:00:00' },
        { version: '1.7.0', note: '优化执行指令', createdAt: '2026-09-01 10:00:00' },
    ],
    usageRecords: [
        { taskId: 'task-1', taskTitle: 'REQ-3281 · 能力中心基础体验统一', userId: 'user-1', userName: 'Mikin-UI', createdAt: '2026-09-08 10:00:00' },
    ],
    overview: {
        oneLineOverview: '核对需求中的业务规则与缺口',
        capabilities: [{ title: '识别规则冲突', description: '根据需求材料定位互相冲突的约束。' }],
        outcomes: [{ title: '形成评审结论', description: '输出可追踪的缺口与确认项。' }],
        suitableScenarios: ['需求材料已齐备'],
        unsuitableScenarios: ['业务目标尚未明确'],
        requiredInputs: ['需求文档', '验收标准'],
        expectedOutputs: ['规则冲突清单', '待确认事项'],
    },
};
function setup(readonly = false) {
    const props = { agent, tab: 'overview' as const, onTabChange: vi.fn(), onEdit: readonly ? undefined : vi.fn(), onClose: vi.fn(), onExpand: vi.fn(), onCopy: vi.fn(), onUseInTask: vi.fn(), onFavorite: vi.fn(), expanded: false, instructionPanel: <div>实际指令编辑器</div>, skillPanel: <div>实际 Skill 配置</div>, onSave: readonly ? undefined : vi.fn(), menuItems: readonly ? undefined : [{ key: 'delete', label: '删除 Agent', onClick: vi.fn() }] };
    return { ...render(<AgentHubDetail {...props} />), props };
}
it('shows real data in the new layout without fabricated metrics', () => {
    setup();
    expect(screen.getByRole('heading', { name: agent.name })).toBeTruthy();
    expect(screen.getByText(agent.overview.oneLineOverview)).toBeTruthy();
    expect(screen.getAllByRole('tab').map(e => e.textContent)).toEqual(['概览', '指令', '能力配置', '版本说明', '使用记录']);
    expect(screen.getByText('使用前需要准备')).toBeTruthy();
    expect(screen.getByText('需求文档')).toBeTruthy();
    expect(screen.getByText('规则冲突清单')).toBeTruthy();
    expect(screen.queryByText('明确的任务目标')).toBeNull();
    expect(screen.getByText('12')).toBeTruthy();
    expect(screen.getByText('4')).toBeTruthy();
    expect(screen.queryByText('148')).toBeNull();
});

it('does not fabricate an overview for legacy agents without AI profile data', () => {
    const s = setup();
    s.rerender(<AgentHubDetail {...s.props} agent={{ ...agent, overview: undefined }} />);
    expect(screen.getByText('暂无 AI 概览')).toBeTruthy();
    expect(screen.queryByText('明确的任务目标')).toBeNull();
});
it('dispatches tabs and the shared detail header actions', () => {
    const { props } = setup();
    fireEvent.click(screen.getByRole('tab', { name: '指令' }));
    expect(props.onTabChange).toHaveBeenCalledWith('instruction');
    for (const [name, fn] of [['复制链接', props.onCopy], ['全屏', props.onExpand], ['关闭详情', props.onClose], ['在任务中使用', props.onUseInTask]] as const) {
        fireEvent.click(screen.getByRole('button', { name })); expect(fn).toHaveBeenCalledOnce();
    }
    expect(document.querySelector('[data-detail-header]')).toBeTruthy();
});
it('moves edit and management actions into the header more menu', async () => {
    const { props } = setup();
    expect(screen.queryByRole('button', { name: '编辑 Agent 概览' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '更多' }));
    fireEvent.click(await screen.findByText('编辑 Agent 概览'));
    expect(props.onEdit).toHaveBeenCalledOnce();
    fireEvent.click(screen.getByRole('button', { name: '更多' }));
    fireEvent.click(await screen.findByText('删除 Agent'));
    expect(props.menuItems?.[0].onClick).toHaveBeenCalledOnce();
});
it('shows readonly agents without a more menu', () => {
    setup(true);
    expect(screen.queryByRole('button', { name: '更多' })).toBeNull();
});
it('allows readonly platform agents to be favorited', () => {
    const { props } = setup(true);
    fireEvent.click(screen.getByRole('button', { name: '收藏' }));
    expect(props.onFavorite).toHaveBeenCalledOnce();
});
it('keeps saving attached to editable panels', () => {
    const s = setup();
    expect(screen.queryByRole('button', { name: '保存' })).toBeNull();
    s.rerender(<AgentHubDetail {...s.props} tab="instruction" />);
    expect(screen.getByText('实际指令编辑器')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    expect(s.props.onSave).toHaveBeenCalledOnce();
    s.rerender(<AgentHubDetail {...s.props} tab="skill" />);
    expect(screen.getByText('实际 Skill 配置')).toBeTruthy();
});
it('preserves readonly restrictions and distinguishes unavailable histories', () => {
    const s = setup(true);
    s.rerender(<AgentHubDetail {...s.props} tab="instruction" />);
    expect(screen.queryByRole('button', { name: '编辑' })).toBeNull();
    expect(screen.queryByRole('button', { name: '保存' })).toBeNull();
    expect((screen.getByRole('button', { name: '收藏' }) as HTMLButtonElement).disabled).toBe(false);
    s.rerender(<AgentHubDetail {...s.props} agent={{ ...agent, version: undefined, changeLogs: undefined }} tab="versions" />);
    expect(screen.getByText('暂无版本记录')).toBeTruthy();
    s.rerender(<AgentHubDetail {...s.props} agent={{ ...agent, usageRecords: undefined }} tab="usage" />);
    expect(screen.getByText('暂无使用记录')).toBeTruthy();
});

it('matches SkillHub version cards and usage timeline', () => {
    const s = setup();
    s.rerender(<AgentHubDetail {...s.props} tab="versions" />);
    const history = screen.getByTestId('agent-version-history');
    expect(within(history).getByText('v1.8.0')).toBeTruthy();
    expect(within(history).getByText('当前')).toBeTruthy();
    expect(screen.getByText(/\u8865\u5145\u8de8\u670d\u52a1\u4f9d\u8d56\u68c0\u67e5/)).toBeTruthy();
    expect(screen.getByTestId('agent-version-history').className).not.toContain('max-w-[616px]');

    s.rerender(<AgentHubDetail {...s.props} tab="usage" />);
    expect(screen.getByText('Mikin-UI')).toBeTruthy();
    expect(screen.getByText('REQ-3281 · 能力中心基础体验统一')).toBeTruthy();
    expect(screen.getByTestId('agent-usage-records').className).not.toContain('max-w-[616px]');
});
