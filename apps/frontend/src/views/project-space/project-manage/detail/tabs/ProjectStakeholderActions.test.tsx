import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ButtonHTMLAttributes } from 'react';
import { expect, it, vi } from 'vitest';
import { analyzeProjectStakeholders, applyProjectStakeholders, fetchStakeholderConclusion, type ProjectStakeholderAnalysis } from '@/api/projectCollaborationApi';
import { ProjectStakeholderActions, type StakeholderDraftRow } from './ProjectStakeholderActions';

vi.mock('@/api/projectCollaborationApi', () => ({
    analyzeProjectStakeholders: vi.fn(),
    applyProjectStakeholders: vi.fn(),
    fetchStakeholderConclusion: vi.fn().mockResolvedValue(null),
}));

vi.mock('@gate/gate-ui', () => ({
    Button: ({ children, onClick, disabled, 'aria-label': label }: ButtonHTMLAttributes<HTMLButtonElement>) => (
        <button type="button" onClick={onClick} disabled={disabled} aria-label={label}>{children}</button>
    ),
}));

vi.mock('@/api/attachmentApi', () => ({ useAttachmentsQuery: () => ({ data: { list: [{ fileUrl: '/fixture', fileName: '联调范围.md' }] } }) }));
vi.mock('../components/ProjectDocumentsPanel', () => ({ PROJECT_DOCUMENT_ENTITY_TYPE: 'project-document' }));

function renderDraftRow({ business, disabled, onRemove, onRoleChange }: StakeholderDraftRow) {
    return (
        <div key={business.businessId}>
            <button type="button" disabled={disabled} onClick={onRemove}>移除 {business.name}</button>
            <button type="button" onClick={() => onRoleChange('QA', ['reviewer'])}>新增 QA 角色</button>
            {business.roles.map((role) => (
                <button key={role.roleKey} type="button" disabled={disabled} onClick={() => onRoleChange(role.roleKey, ['replacement'])}>
                    更换 {role.roleKey} 人员
                </button>
            ))}
        </div>
    );
}

it('only submits edited people and roles after confirming the inline draft', async () => {
    vi.mocked(analyzeProjectStakeholders).mockResolvedValue({
        completedAt: '2026-11-24T00:00:00Z',
        documents: 2,
        readable: 1,
        skipped: 1,
        aiFailed: false,
        larkReadFailures: 1,
        suggested: 2,
        businesses: [
            { businessId: 'first', name: '交易', roles: [{ roleKey: 'RD', users: ['owner'], userDetails: [{ userId: 'owner', name: '交易负责人' }] }] },
            { businessId: 'second', name: '钱包', roles: [] },
        ],
    });
    vi.mocked(applyProjectStakeholders).mockResolvedValue(undefined);
    const queryClient = new QueryClient();
    render(<QueryClientProvider client={queryClient}><ProjectStakeholderActions projectId="project" reviewFooter={document.body} renderDraftRow={renderDraftRow} /></QueryClientProvider>);

    fireEvent.click(screen.getByRole('button', { name: 'AI 智能分析项目相关方' }));
    expect(await screen.findByText('应用未能读取 1 份 Lark 文档，请检查应用的文档访问权限。')).toBeTruthy();
    expect(screen.queryByText(/建议来自关联需求/)).toBeNull();
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(screen.getByRole('group', { name: '待确认协作业务线及成员' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '授权读取 Lark 文档' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '更换 RD 人员' }));
    fireEvent.click(screen.getByRole('button', { name: '移除 钱包' }));
    fireEvent.click(screen.getByRole('button', { name: '新增 QA 角色' }));
    expect(applyProjectStakeholders).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: '保存协作成员' }));
    await waitFor(() => expect(applyProjectStakeholders).toHaveBeenCalledExactlyOnceWith('project', [
        { businessId: 'first', name: '交易', roles: [{ roleKey: 'RD', users: ['replacement'] }, { roleKey: 'QA', users: ['reviewer'] }] },
    ]));
    await waitFor(() => expect(screen.queryByRole('status')).toBeNull());
    expect(screen.queryByRole('group', { name: '待确认协作业务线及成员' })).toBeNull();
    expect(screen.queryByRole('button', { name: '保存协作成员' })).toBeNull();
});

it.each([
    { businesses: [{ businessId: 'lead', name: '关联业务线', roles: [] }], message: '建议来自关联需求的主导业务线。' },
    { businesses: [], message: '可先上传文件或添加 Lark 链接。' },
])('shows the expected no-document note when there are $businesses', async ({ businesses, message }) => {
    vi.mocked(analyzeProjectStakeholders).mockResolvedValue({
        completedAt: '2026-11-24T00:00:00Z',
        documents: 0,
        readable: 0,
        skipped: 0,
        aiFailed: false,
        larkReadFailures: 0,
        suggested: businesses.length,
        businesses,
    });
    const queryClient = new QueryClient();
    render(<QueryClientProvider client={queryClient}><ProjectStakeholderActions projectId="project" reviewFooter={document.body} renderDraftRow={renderDraftRow} /></QueryClientProvider>);

    fireEvent.click(screen.getByRole('button', { name: 'AI 智能分析项目相关方' }));
    expect(await screen.findByText(message)).toBeTruthy();
});

it('shows document names during analysis and reads skip reasons and review items from history', async () => {
    const diagnostics = {
        completedAt: '2026-11-24T00:00:00Z',
        documents: 2,
        readable: 1,
        skipped: 1,
        aiFailed: false,
        suggested: 0,
        skippedDocuments: [{ name: '不可读的规格.pdf', reason: 'unsupported_format' }],
        reviewItems: [{ name: '未入库业务线', reason: 'unmatched_business' }],
    };
    let resolveAnalysis!: (result: ProjectStakeholderAnalysis) => void;
    vi.mocked(analyzeProjectStakeholders).mockReturnValueOnce(new Promise((resolve) => { resolveAnalysis = resolve; }));
    vi.mocked(fetchStakeholderConclusion).mockResolvedValueOnce(null).mockResolvedValueOnce(diagnostics);
    const queryClient = new QueryClient();
    render(<QueryClientProvider client={queryClient}><ProjectStakeholderActions projectId="project" reviewFooter={document.body} renderDraftRow={renderDraftRow} /></QueryClientProvider>);

    fireEvent.click(screen.getByRole('button', { name: 'AI 智能分析项目相关方' }));
    expect(await screen.findByText('联调范围.md')).toBeTruthy();
    expect(screen.getByRole<HTMLButtonElement>('button', { name: '分析中…' }).disabled).toBe(true);
    resolveAnalysis({ ...diagnostics, businesses: [] });
    fireEvent.click(await screen.findByRole('button', { name: '最近一次分析结论' }));
    const history = screen.getByText('最近一次分析结论', { selector: 'p' }).parentElement;
    expect(history?.textContent).toContain('不可读的规格.pdf · 文件格式暂不支持分析');
    expect(history?.textContent).toContain('未入库业务线 · 未找到唯一匹配的业务线');
});
