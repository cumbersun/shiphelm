import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { CSSProperties, InputHTMLAttributes, ReactNode, TextareaHTMLAttributes } from 'react';
import { beforeEach, expect, it, vi } from 'vitest';
import { CreateAgentModal } from './CreateAgentModal';

const mocks = vi.hoisted(() => ({
    analyze: vi.fn(),
    isAdmin: false,
}));

vi.mock('@/api/spaceSkillApi', () => ({ analyzeGlobalSkillContent: mocks.analyze }));
vi.mock('@/api/globalSkillApi', () => ({
    useUserSkillsQuery: () => ({ data: { list: [
        { id: 'skill-1', name: 'prd-lite', displayName: 'PRD 轻量版', description: '生成结构化 PRD' },
        { id: 'skill-2', name: 'review', displayName: '方案评审', description: '检查方案风险' },
    ] }, isLoading: false }),
}));
vi.mock('@/store/useCurrentUserStore', () => ({
    useCurrentUserStore: (selector: (state: unknown) => unknown) => selector({ user: { username: 'Abee', avatarUrl: '/avatar.png', roles: mocks.isAdmin ? ['SYSTEM_ADMIN'] : [], is_super_admin: mocks.isAdmin } }),
}));
vi.mock('@/ui', () => {
    const Container = ({ children, ...props }: { children?: ReactNode }) => <div {...props}>{children}</div>;
    const Dialog = Object.assign(({ open, children }: { open: boolean; children: ReactNode }) => open ? <div role="dialog">{children}</div> : null, {
        Content: Container,
        Header: Container,
        Body: Container,
        Footer: Container,
    });
    return { Dialog, EmptyState: ({ label }: { label: string }) => <span>{label}</span> };
});
vi.mock('@gate/gate-ui', () => ({
    Tooltip: ({ children }: { children?: ReactNode }) => <>{children}</>,
    Avatar: () => <span data-testid="avatar" />,
    Button: ({ children, onClick, disabled }: { children: ReactNode; onClick?: () => void; disabled?: boolean }) => <button type="button" disabled={disabled} onClick={onClick}>{children}</button>,
    Checkbox: ({ checked, onChange }: { checked: boolean; onChange: (event: { currentTarget: { checked: boolean } }) => void }) => <input type="checkbox" checked={checked} onChange={(event) => onChange({ currentTarget: { checked: event.currentTarget.checked } })} />,
    Input: (props: InputHTMLAttributes<HTMLInputElement>) => <input {...props} />,
    Select: ({ value, data, onChange }: { value: string; data: (string | { value: string; label: string })[]; onChange: (value: string) => void }) => <select aria-label="使用场景" value={value} onChange={(event) => onChange(event.currentTarget.value)}>{data.map((item) => <option key={typeof item === 'string' ? item : item.value} value={typeof item === 'string' ? item : item.value}>{typeof item === 'string' ? item : item.label}</option>)}</select>,
    Textarea: ({ classNames, styles, ...props }: TextareaHTMLAttributes<HTMLTextAreaElement> & { classNames?: { container?: string; input?: string }; styles?: { container?: CSSProperties } }) => <div data-testid="textarea-container" className={classNames?.container} style={styles?.container}><textarea {...props} className={classNames?.input} /></div>,
    showNotification: vi.fn(),
}));

beforeEach(() => {
    mocks.isAdmin = false;
    mocks.analyze.mockReset();
    mocks.analyze.mockResolvedValue({
        model: 'test',
        overview: {
            oneLineOverview: '生成可评审的 PRD 结果。',
            capabilities: [{ title: '识别目标', description: '提取完整的目标、范围、约束条件与业务规则，确保生成内容可直接进入后续评审。' }],
            outcomes: [{ title: '形成 PRD', description: '输出完整的结构化结果，并保留风险、缺口以及所有需要进一步确认的事项。' }],
            suitableScenarios: ['需求目标明确'],
            unsuitableScenarios: ['缺少基础材料'],
            requiredInputs: ['任务目标'],
            expectedOutputs: ['结构化 PRD'],
        },
    });
});

it.each([false, true])('submits the four-step flow as private for admin=%s', async (isAdmin) => {
    mocks.isAdmin = isAdmin;
    const onCreated = vi.fn();
    render(<CreateAgentModal open onOpenChange={vi.fn()} onCreated={onCreated} publishing={false} />);

    expect(screen.getAllByRole('combobox')).toHaveLength(1);
    expect(screen.getByText('个人级')).toBeTruthy();
    fireEvent.change(screen.getByPlaceholderText(/命名规范/), { target: { value: '竞品研究 Agent' } });
    const versionInput = screen.getByDisplayValue('0.0.1') as HTMLInputElement;
    expect(versionInput.readOnly).toBe(false);
    fireEvent.change(versionInput, { target: { value: '   ' } });
    fireEvent.click(screen.getByRole('button', { name: '下一步' }));
    expect(screen.queryByLabelText('Agent 指令')).toBeNull();
    fireEvent.change(versionInput, { target: { value: ' 1.2.3 ' } });

    fireEvent.click(screen.getByRole('button', { name: '下一步' }));
    const instructionInput = screen.getByLabelText('Agent 指令');
    const instructionContainer = screen.getByTestId('textarea-container');
    expect((instructionContainer as HTMLDivElement).style.height).toBe('108px');
    expect((instructionContainer as HTMLDivElement).style.borderStyle).toBe('none');
    expect((instructionContainer as HTMLDivElement).style.boxShadow).toBe('none');
    expect((instructionContainer as HTMLDivElement).style.background).toBe('rgb(245, 246, 247)');
    expect((instructionInput as HTMLTextAreaElement).style.height).toBe('108px');
    expect((instructionInput as HTMLTextAreaElement).style.borderStyle).toBe('none');
    expect((instructionInput as HTMLTextAreaElement).style.outline).toBe('none');
    expect((instructionInput as HTMLTextAreaElement).style.boxShadow).toBe('none');
    expect((instructionInput as HTMLTextAreaElement).style.background).toBe('transparent');

    fireEvent.change(screen.getByLabelText('Agent 指令'), { target: { value: '识别需求目标并输出结构化 PRD。' } });
    fireEvent.click(screen.getAllByRole('checkbox')[0]);
    fireEvent.click(screen.getByRole('button', { name: '下一步' }));

    expect(screen.getByText(/AI 分析中/)).toBeTruthy();
    await waitFor(() => expect(screen.getByText(/AI 已根据 Agent 内容生成概览建议/)).toBeTruthy());
    expect(screen.queryByDisplayValue('生成可评审的 PRD 结果。')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '填入 AI 建议' }));
    expect(screen.getByDisplayValue('生成可评审的 PRD 结果。')).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: '下一步' }));
    expect(screen.getByText('v1.2.3')).toBeTruthy();
    expect(screen.getByText('可以帮你完成')).toBeTruthy();
    const capabilityDescription = screen.getByText('提取完整的目标、范围、约束条件与业务规则，确保生成内容可直接进入后续评审。');
    expect(capabilityDescription.classList.contains('line-clamp-2')).toBe(false);
    expect(screen.getByText('识别目标').classList.contains('truncate')).toBe(false);
    expect(capabilityDescription.closest('article')?.classList.contains('h-[112px]')).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: '发布' }));

    expect(onCreated).toHaveBeenCalledWith(expect.objectContaining({
        name: '竞品研究 Agent',
        description: '生成可评审的 PRD 结果。',
        instruction: '识别需求目标并输出结构化 PRD。',
        skillIds: ['skill-1'],
        scopeType: 'PRIVATE',
        scene: '开发',
        version: '1.2.3',
        overview: expect.objectContaining({
            requiredInputs: ['任务目标'],
            expectedOutputs: ['结构化 PRD'],
        }),
    }));
});

it('shows analysis failure details and recovers on retry', async () => {
    mocks.analyze.mockRejectedValueOnce(new Error('AI 分析能力未配置'));
    render(<CreateAgentModal open onOpenChange={vi.fn()} onCreated={vi.fn()} publishing={false} />);
    fireEvent.change(screen.getByPlaceholderText(/命名规范/), { target: { value: 'Review' } });
    fireEvent.click(screen.getByRole('button', { name: '下一步' }));
    fireEvent.change(screen.getByLabelText('Agent 指令'), { target: { value: 'Review code' } });
    fireEvent.click(screen.getByRole('button', { name: '下一步' }));
    await waitFor(() => expect(screen.getByText('AI 分析能力未配置')).toBeTruthy());
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    await waitFor(() => expect(screen.getByText(/AI 已根据 Agent 内容生成概览建议/)).toBeTruthy());
});

it('starts the AgentHub creation flow with workflow node values and runs AI analysis', async () => {
    const onCreated = vi.fn();
    render(<CreateAgentModal open onOpenChange={vi.fn()} onCreated={onCreated} publishing={false} initialValues={{ name: '测试设计 Agent', instruction: '根据需求生成测试方案', skillIds: ['skill-1'], overview: { oneLineOverview: '为需求生成测试方案', capabilities: [], outcomes: [], suitableScenarios: [], unsuitableScenarios: [], requiredInputs: [], expectedOutputs: [] } }} />);

    expect(screen.getByDisplayValue('测试设计 Agent')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '下一步' }));
    expect(screen.getByDisplayValue('根据需求生成测试方案')).toBeTruthy();
    expect((screen.getAllByRole('checkbox')[0] as HTMLInputElement).checked).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '下一步' }));
    await waitFor(() => expect(mocks.analyze).toHaveBeenCalledWith(expect.objectContaining({ name: '测试设计 Agent', description: '根据需求生成测试方案' })));
    expect(screen.getByDisplayValue('为需求生成测试方案')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '下一步' }));
    fireEvent.click(screen.getByRole('button', { name: '发布' }));
    expect(onCreated).toHaveBeenCalledWith(expect.objectContaining({ name: '测试设计 Agent', instruction: '根据需求生成测试方案', skillIds: ['skill-1'], description: '为需求生成测试方案' }));
});

it('skips the first two steps for a confirmed workflow node and analyzes immediately', async () => {
    render(<CreateAgentModal open onOpenChange={vi.fn()} onCreated={vi.fn()} publishing={false} startAtOverview initialValues={{ name: '测试设计 Agent', instruction: '生成测试方案', skillIds: ['skill-1'] }} />);

    expect(screen.queryByPlaceholderText(/命名规范/)).toBeNull();
    expect(screen.getByText('AI 分析中...')).toBeTruthy();
    await waitFor(() => expect(mocks.analyze).toHaveBeenCalledWith(expect.objectContaining({ name: '测试设计 Agent', description: '生成测试方案', content: expect.stringContaining('PRD 轻量版') })));
    await waitFor(() => expect(screen.getByText(/AI 已根据 Agent 内容生成概览建议/)).toBeTruthy());
    fireEvent.click(screen.getByRole('button', { name: '下一步' }));
    expect(screen.getByText('测试设计 Agent')).toBeTruthy();
});


it('preserves manual overview when delayed AI suggestions arrive', async () => {
    let resolve!: (result: unknown) => void;
    mocks.analyze.mockImplementationOnce(() => new Promise(done => { resolve = done; }));
    render(<CreateAgentModal open onOpenChange={vi.fn()} onCreated={vi.fn()} publishing={false} />);
    fireEvent.change(screen.getByPlaceholderText(/命名规范/), { target: { value: 'Review' } });
    fireEvent.click(screen.getByRole('button', { name: '下一步' }));
    fireEvent.change(screen.getByLabelText('Agent 指令'), { target: { value: 'Review code' } });
    fireEvent.click(screen.getByRole('button', { name: '下一步' }));
    fireEvent.change(screen.getAllByRole('textbox')[0], { target: { value: '手动概览' } });
    resolve({ overview: { oneLineOverview: 'AI 概览', capabilities: [], outcomes: [], suitableScenarios: [], unsuitableScenarios: [], requiredInputs: [], expectedOutputs: [] } });
    await waitFor(() => expect(screen.getByRole('button', { name: '填入 AI 建议' })).toBeTruthy());
    expect(screen.getByDisplayValue('手动概览')).toBeTruthy();
    expect(screen.queryByDisplayValue('AI 概览')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '填入 AI 建议' }));
    expect(screen.getByDisplayValue('AI 概览')).toBeTruthy();
    expect(screen.getByRole('button', { name: '重新填入 AI 建议' })).toBeTruthy();
});

it("offers the seven fixed usage scenes when creating an Agent", () => {
    render(<CreateAgentModal open onOpenChange={vi.fn()} onCreated={vi.fn()} publishing={false} />);
    const select = screen.getByRole("combobox", { name: "使用场景" }) as HTMLSelectElement;
    expect(Array.from(select.options, (option) => option.text)).toEqual(["产品", "开发", "测试", "项目管理", "设计", "数据", "其他"]);
    fireEvent.change(select, { target: { value: "数据" } });
    expect(select.value).toBe("数据");
});
