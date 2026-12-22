import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { InputHTMLAttributes, ReactNode, TextareaHTMLAttributes } from 'react';
import { beforeEach, expect, it, vi } from 'vitest';
import { canDeleteSkill, SkillOverviewPreparationCard, SkillUpdateModal } from './SpaceSkillManagementTab';

const mocks = vi.hoisted(() => ({ analyze: vi.fn(), notify: vi.fn(), save: vi.fn() }));

vi.mock('@/api/spaceSkillApi', () => ({
    analyzeGlobalSkillContent: mocks.analyze,
}));

vi.mock('@/ui', () => {
    const Container = ({ children }: { children?: ReactNode }) => <div>{children}</div>;
    const Dialog = Object.assign(({ open, children }: { open: boolean; children: ReactNode }) => open ? <div role="dialog">{children}</div> : null, {
        Content: Container,
        Header: Container,
        Body: Container,
        Footer: Container,
    });
    return { Dialog, EmptyState: Container };
});

vi.mock('@gate/gate-ui', () => ({
    Tooltip: ({ children }: { children?: ReactNode }) => <>{children}</>,
    Button: ({ children, onClick, disabled }: { children: ReactNode; onClick?: () => void; disabled?: boolean }) => <button type="button" disabled={disabled} onClick={onClick}>{children}</button>,
    Input: (props: InputHTMLAttributes<HTMLInputElement>) => <input {...props} />,
    Select: ({ value }: { value?: string }) => <select value={value} onChange={() => undefined}><option value={value}>{value}</option></select>,
    Tabs: () => null,
    Textarea: (props: TextareaHTMLAttributes<HTMLTextAreaElement>) => <textarea {...props} />,
    showNotification: mocks.notify,
}));

vi.mock('antd', () => ({ Alert: () => null, Avatar: () => null, Table: () => null }));

const skill = {
    skillId: 'skill-1',
    skillKey: 'prd-review',
    name: 'PRD 评审',
    displayName: 'PRD 评审',
    description: '检查 PRD 的完整性',
    category: '需求设计',
    visibility: 'PRIVATE',
    version: 'v1.0',
    overview: {
        oneLineOverview: '原概览',
        capabilities: [{ title: '原能力', description: '原能力说明' }],
        outcomes: [{ title: '原效果', description: '原效果说明' }],
        suitableScenarios: ['原适用场景'],
        unsuitableScenarios: ['原不适用场景'],
        requiredInputs: ['原输入'],
        expectedOutputs: ['原输出'],
    },
} as never;

beforeEach(() => {
    mocks.analyze.mockReset();
    mocks.notify.mockClear();
    mocks.save.mockReset().mockResolvedValue(undefined);
});

it('renders AI generated preparation titles instead of fixed template labels', () => {
    render(<SkillOverviewPreparationCard title="你需要提供" lines={['章节范围｜指定要解读的章节或主题', '表达目标｜说明希望获得的解读角度']} />);

    expect(screen.getByText(/章节范围/)).toBeTruthy();
    expect(screen.getByText('指定要解读的章节或主题')).toBeTruthy();
    expect(screen.getByText(/表达目标/)).toBeTruthy();
    expect(screen.queryByText('必需')).toBeNull();
});

it('uses legacy preparation content itself instead of inventing a fixed label', () => {
    render(<SkillOverviewPreparationCard title="你需要提供" lines={['无需提供原文或章节编号']} />);

    expect(screen.getByText(/无需提供原文或章节编号/)).toBeTruthy();
    expect(screen.queryByText('必需')).toBeNull();
});

it('edits and saves Skill overview manually without an AI entry', async () => {
    render(<SkillUpdateModal open skill={skill} canEdit mode="overview" onCancel={vi.fn()} onSave={mocks.save} />);

    expect(screen.queryByRole('button', { name: 'AI 重新生成' })).toBeNull();
    expect(screen.queryByDisplayValue('原能力')).toBeNull();
    expect(screen.getAllByRole('textbox')).toHaveLength(5);
    expect(screen.queryByRole('textbox', { name: '用途说明' })).toBeNull();
    expect(screen.queryByDisplayValue('原效果')).toBeNull();
    fireEvent.change(screen.getByDisplayValue('原概览'), { target: { value: '手动修改概览' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(mocks.save).toHaveBeenCalledWith(expect.objectContaining({
        name: 'PRD 评审',
        description: '检查 PRD 的完整性',
        category: '产品',
        overview: expect.objectContaining({
            oneLineOverview: '手动修改概览',
            capabilities: [{ title: '原能力', description: '原能力说明' }],
            outcomes: [{ title: '原效果', description: '原效果说明' }],
        }),
    }), undefined));
    expect(mocks.analyze).not.toHaveBeenCalled();
});

it.each([
    ['PUBLIC', false, [], false],
    ['PUBLIC', false, ['SPACE_ADMIN'], false],
    ['PUBLIC', true, [], true],
    ['PRIVATE', false, [], true],
] as const)('checks delete permission for %s with system=%s roles=%s', (visibility, isSuperAdmin, roles, allowed) => {
    const item = { ...({} as Parameters<typeof canDeleteSkill>[0]), visibility, createdBy: 'u1', canEdit: true };
    const visible = canDeleteSkill(item, { userId: 'u1', is_super_admin: isSuperAdmin, roles: [...roles] });
    // 详情「更多」菜单按同一判定决定是否出现「删除 Skill」。
    expect(visible).toBe(allowed);
});
