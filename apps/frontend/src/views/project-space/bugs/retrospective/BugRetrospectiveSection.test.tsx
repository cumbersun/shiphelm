/**
 * @file src/views/project-space/bugs/retrospective/BugRetrospectiveSection.test.tsx
 * @module bugs/retrospective
 * @description 复盘字段显隐、排版、关闭校验与统一提交回归。
 * @owner Steve-Tools-FE
 */
import { readFileSync } from 'node:fs';
import path from 'node:path';
import { describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render as renderWithTestingLibrary, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { forwardRef, useImperativeHandle, type ReactElement } from 'react';
import type { BugDetail } from '@/types/bug';

vi.mock('@/api/requirementApi', () => ({
    useUsersQuery: () => ({ data: { list: [] }, isLoading: false, isFetching: false }),
}));
vi.mock('../BugInlineRichTextField', () => ({
    BugInlineRichTextField: forwardRef(function Field({ html, emptyText, ariaLabel, onSave }: { html: string; emptyText: string; ariaLabel: string; onSave: (next: string) => Promise<unknown> }, ref) {
        useImperativeHandle(ref, () => ({ save: async () => true }), []);
        return <button type="button" aria-label={ariaLabel} onClick={() => void onSave(html || '<p>新根因</p>')}>{html || emptyText}</button>;
    }),
}));
vi.mock('@/ui', async () => {
    const { Tag } = await import('@/ui/Tag');
    return {
        Tag,
        SectionHeaderTitle: ({ title, onToggleCollapse }: { title: string; onToggleCollapse?: () => void }) => (
            <button type="button" onClick={onToggleCollapse}>{title}</button>
        ),
        SidebarUserOptionRow: ({ label }: { label: string }) => <span>{label}</span>,
        SidebarUserMultiSelect: ({ targetComponent }: { targetComponent: (p: { onClick: () => void; dropdownOpened: boolean }) => React.ReactNode }) => (
            <>{targetComponent({ onClick: () => undefined, dropdownOpened: false })}</>
        ),
    };
});
vi.mock('@/ui/CollapsibleSectionBody', () => ({
    CollapsibleSectionBody: ({ collapsed, children }: { collapsed: boolean; children: React.ReactNode }) => (
        collapsed ? null : <div>{children}</div>
    ),
}));

import { requestRetrospectiveRequiredFields } from '@/components/bug/bugStatusTransitionPanel';
import { BugRetrospectiveSection } from './BugRetrospectiveSection';

const render = (ui: ReactElement) => renderWithTestingLibrary(ui, { wrapper: MemoryRouter });

const baseBug = {
    id: 'bug-1',
    bugNo: 'BUG-1',
    title: 't',
    severity: 'blocker',
    bugType: 'functional',
    clientType: [],
    status: 'resolved',
    discoveryPhase: 'prod',
    note: '',
    createdAt: '',
    updatedAt: '',
} as unknown as BugDetail;

const enums = {
    notMissedTestReason: [{ key: 'legacy_6m', cnValue: '6 个月前代码变更的历史问题', enValue: '' }],
    resolveResult: [{ key: 'fixed', cnValue: '已修复', enValue: '' }],
} as never;

function renderSection(bug: Partial<BugDetail>, onPatch = vi.fn(async () => undefined)) {
    const view = render(
        <BugRetrospectiveSection bug={{ ...baseBug, ...bug } as BugDetail} enums={enums} patching={false} onPatch={onPatch} />,
    );
    // PRD：默认收起，点标题展开
    fireEvent.click(screen.getByText('复盘'));
    return { ...view, onPatch };
}

const fieldKeys = () => Array.from(document.querySelectorAll('[data-retrospective-field]'))
    .map((node) => node.getAttribute('data-retrospective-field'));

describe('BUG 复盘区块', () => {
    it('P0/P1 展示完整 11 项，漏测 = 否 时含「不属于漏测的原因」', () => {
        renderSection({ severity: 'blocker', retrospective: { missedTest: false } });
        expect(fieldKeys()).toHaveLength(11);
        expect(fieldKeys()).toContain('notMissedTestReason');
        expect(screen.getAllByText('待填').length).toBeGreaterThan(0);
    });

    it('非 P0/P1 精简为 8 项，等级切换后独有字段的数据仍在', () => {
        const retro = { missedTest: false, occurrence: '<p>kept</p>', codeReviewerIds: ['u1'] };
        const { rerender } = renderSection({ severity: 'major', retrospective: retro });
        expect(fieldKeys()).toHaveLength(8);
        expect(fieldKeys()).not.toContain('occurrence');
        rerender(
            <BugRetrospectiveSection bug={{ ...baseBug, severity: 'critical', retrospective: retro } as BugDetail} enums={enums} patching={false} onPatch={vi.fn()} />,
        );
        expect(fieldKeys()).toContain('occurrence');
        expect(screen.getByText('<p>kept</p>')).toBeTruthy();
    });

    it('漏测为「是」时隐藏原因行', () => {
        renderSection({ severity: 'blocker', retrospective: { missedTest: true } });
        expect(fieldKeys()).not.toContain('notMissedTestReason');
        expect(screen.getByText('是')).toBeTruthy();
    });

    it('已填值按 tag / 文本展示，缺陷根因来自 note，解决结果来自 resolution.reason', () => {
        renderSection({
            severity: 'blocker',
            note: '根因文本',
            resolution: { reason: 'fixed' },
            retrospective: { missedReport: true, missedTest: false, notMissedTestReason: 'legacy_6m', impactScope: '<p>范围</p>' },
        });
        expect(screen.getByText('6 个月前代码变更的历史问题')).toBeTruthy();
        expect(screen.getByText('根因文本')).toBeTruthy();
        expect(screen.getByText('已修复')).toBeTruthy();
        expect(screen.getByText('<p>范围</p>')).toBeTruthy();
    });

    it('缺陷根因失焦只保留草稿，统一提交时走 note 纯文本 PATCH', async () => {
        const { onPatch } = renderSection({ severity: 'blocker', note: '' });
        fireEvent.click(screen.getByRole('button', { name: '编辑缺陷根因' }));
        const textarea = screen.getByRole('textbox', { name: '编辑缺陷根因' });
        expect(textarea.className).toContain('border-0');
        expect(textarea.className).not.toContain('focus:border-');
        fireEvent.change(textarea, { target: { value: '  新根因  ' } });
        fireEvent.blur(textarea);
        expect(onPatch).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '提交复盘' }));
        await waitFor(() => expect(onPatch).toHaveBeenCalledWith({ note: '新根因' }));
    });

    it('缺陷根因编辑显示字数，超出上限不保存', async () => {
        const { onPatch } = renderSection({ severity: 'blocker', note: '' });
        fireEvent.click(screen.getByRole('button', { name: '编辑缺陷根因' }));
        const textarea = screen.getByRole('textbox', { name: '编辑缺陷根因' });
        fireEvent.change(textarea, { target: { value: '甲' } });
        const counter = screen.getByText('1/2000');
        expect(counter.className).toContain('text-[var(--color-text-text-tertiary,#a0a3a7)]');

        fireEvent.change(textarea, { target: { value: 'x'.repeat(2001) } });
        const over = screen.getByText('2001/2000');
        expect(over.className).toContain('text-[var(--function-error,var(--app-danger))]');
        fireEvent.blur(textarea);
        await waitFor(() => expect(screen.getByRole('textbox', { name: '编辑缺陷根因' })).toBeTruthy());
        expect(onPatch).not.toHaveBeenCalled();
    });

    it('后端返回的 retrospective 为脏数据时仍能渲染', () => {
        renderSection({ severity: 'blocker', retrospective: 'garbage' as never });
        expect(fieldKeys()).toHaveLength(10);
    });

    it('复盘字段区左边距 16px，预览和编辑态不再额外错位', () => {
        renderSection({ severity: 'blocker' });
        const fields = document.querySelector('[data-testid="bug-retrospective-section"] .pl-4');
        expect(fields).toBeTruthy();
        expect(fields?.className.split(/\s+/)).not.toContain('pl-6');
        const css = readFileSync(path.join(process.cwd(), 'src/components/RichTextEditor.css'), 'utf8');
        expect(css).toMatch(/\[data-testid="bug-retrospective-section"\] \.rich-text-html-content > :first-child \{[^}]*margin-top: 0/);
        expect(css).toMatch(/\[data-testid="bug-retrospective-section"\] \.detail-description-editor \{[^}]*padding-left: 8px/);
    });

    it('下拉行展示态锁 32px 并预留下拉箭头', () => {
        renderSection({ retrospective: { missedReport: true } });
        const button = screen.getByRole('button', { name: '编辑是否漏提' });
        expect(button.className.split(/\s+/)).toContain('h-8');
        expect(button.className).not.toContain('py-[7px]');
        expect(button.querySelector('[data-testid="retrospective-select-chevron"]')).toBeTruthy();
    });

    it('代码CR人空值和有人时都锁 32px', () => {
        const { rerender, onPatch } = renderSection({ severity: 'blocker', retrospective: { codeReviewerIds: [] } });
        const emptyButton = screen.getByRole('button', { name: '编辑代码CR人' });
        expect(emptyButton.className.split(/\s+/)).toContain('h-8');
        expect(emptyButton.className).not.toContain('py-[7px]');
        rerender(
            <BugRetrospectiveSection
                bug={{ ...baseBug, severity: 'blocker', retrospective: { codeReviewerIds: ['u1'] }, codeReviewers: [{ userId: 'u1', userName: 'rock' }] } as BugDetail}
                enums={enums}
                patching={false}
                onPatch={onPatch}
            />,
        );
        const filledButton = screen.getByRole('button', { name: '编辑代码CR人' });
        expect(filledButton.className.split(/\s+/)).toContain('h-8');
        expect(filledButton.className).not.toContain('py-[7px]');
    });

    it('关闭缺项时自动展开复盘，并在未填字段下方提示必填，标题不加红星', () => {
        render(
            <BugRetrospectiveSection
                bug={{ ...baseBug, retrospective: { missedTest: false } } as BugDetail}
                enums={enums}
                patching={false}
                onPatch={vi.fn()}
            />,
        );
        expect(document.querySelector('[data-retrospective-field]')).toBeNull();

        act(() => {
            requestRetrospectiveRequiredFields(['missedReport', 'missedTest', 'notMissedTestReason', 'improvement']);
        });

        expect(fieldKeys()).toContain('missedReport');
        expect(fieldKeys()).toContain('notMissedTestReason');
        expect(fieldKeys()).toContain('improvement');
        // missedTest 已是 false，不算缺项，只提示另外三项
        expect(screen.getAllByRole('alert').map((node) => node.textContent)).toEqual(['请填写', '请填写', '请填写']);
        expect(screen.queryByText('*')).toBeNull();
        document.querySelectorAll('[data-retrospective-field] .truncate').forEach((node) => {
            expect(node.textContent).not.toContain('*');
        });
    });

    it('状态离开已解决后清掉关闭校验留下的请填写提示', () => {
        const { rerender } = render(
            <BugRetrospectiveSection
                bug={{ ...baseBug, retrospective: { missedTest: false } } as BugDetail}
                enums={enums}
                patching={false}
                onPatch={vi.fn()}
            />,
        );
        act(() => {
            requestRetrospectiveRequiredFields(['missedReport', 'notMissedTestReason', 'improvement']);
        });
        expect(screen.getAllByRole('alert')).toHaveLength(3);

        rerender(
            <BugRetrospectiveSection
                bug={{ ...baseBug, status: 'reopened', retrospective: { missedTest: false } } as BugDetail}
                enums={enums}
                patching={false}
                onPatch={vi.fn()}
            />,
        );
        expect(screen.queryByRole('alert')).toBeNull();
    });

    it('已填的关闭复盘字段不提示必填', () => {
        render(
            <BugRetrospectiveSection
                bug={{
                    ...baseBug,
                    retrospective: {
                        missedReport: true,
                        missedTest: true,
                        improvement: '<p>措施</p>',
                    },
                } as BugDetail}
                enums={enums}
                patching={false}
                onPatch={vi.fn()}
            />,
        );
        act(() => {
            requestRetrospectiveRequiredFields(['missedReport', 'missedTest', 'improvement']);
        });
        expect(screen.queryByRole('alert')).toBeNull();
    });
});
