/**
 * @file src/views/project-space/bugs/retrospective/BugRetrospectiveBatchSubmit.test.tsx
 * @module bugs/retrospective
 * @description 真实复盘草稿与富文本组件的统一提交出口；隔离编辑器、选人和 API 依赖。
 * @owner Steve-Tools-FE
 */
import { forwardRef, useImperativeHandle, useRef, useState, type ReactNode } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Link, MemoryRouter, Route, Routes } from 'react-router-dom';
import type { PatchBugInput } from '@/api/bugApi';
import type { BugDetail } from '@/types/bug';

const uploads = vi.hoisted(() => ({ read: vi.fn<(html: string) => Promise<string>>() }));
vi.mock('@/api/requirementApi', () => ({
    useUsersQuery: () => ({ data: { list: [{ id: 'u1', username: 'Alice' }] }, isLoading: false, isFetching: false }),
}));
vi.mock('@/components/RichTextEditor', () => ({
    RICH_TEXT_HTML_CONTENT_CLASS: 'rich-text-html',
    RichTextEditor: forwardRef(function Editor({ value, disabled, onChange, onBlur }: {
        value: string; disabled?: boolean; onChange: (html: string) => void; onBlur?: () => void;
    }, ref) {
        const latest = useRef(value);
        latest.current = value;
        useImperativeHandle(ref, () => ({ getHtmlAfterUploads: () => uploads.read(latest.current) }), []);
        return <textarea aria-label="富文本编辑" value={value} disabled={disabled}
            onChange={(event) => onChange(event.target.value)} onBlur={onBlur} />;
    }),
}));
vi.mock('@/ui', async () => {
    const { Tag } = await import('@/ui/Tag');
    return {
        Tag,
        SectionHeaderTitle: ({ title, onToggleCollapse }: { title: string; onToggleCollapse: () => void }) => <button onClick={onToggleCollapse}>{title}</button>,
        SidebarUserOptionRow: ({ label }: { label: string }) => <span>{label}</span>,
        SidebarUserMultiSelect: ({ value, data, onChange, targetComponent }: {
            value: string[]; data: { value: string; label: string }[]; onChange: (ids: string[]) => void;
            targetComponent: (props: { onClick: () => void; dropdownOpened: boolean }) => ReactNode;
        }) => <>{targetComponent({ onClick: () => undefined, dropdownOpened: true })}
            <select multiple aria-label="代码CR人" value={value}
                onChange={(event) => onChange(Array.from(event.target.selectedOptions, (option) => option.value))}>
                {data.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
            </select></>,
    };
});

import { BugRetrospectiveSection } from './BugRetrospectiveSection';
import { requestRetrospectiveRequiredFields } from '@/components/bug/bugStatusTransitionPanel';

const initialBug: BugDetail = {
    id: 'bug-1', bugNo: 'BUG-1', title: '线上问题', severity: 'blocker', bugType: 'functional',
    clientType: [], status: 'resolved', discoveryPhase: 'prod', note: '', createdAt: '', updatedAt: '',
    description: '', discoveryMethod: '', reproducible: '', autoSource: '', expectedResult: '', actualResult: '',
    projectId: '', primaryBusinessId: '', collaborationBusinessIds: [], collaborationBusinessNames: [],
};
const enums = {
    severity: [], bugType: [], clientType: [], discoveryMethod: [], discoveryPhase: [], autoSource: [],
    notMissedTestReason: [{ key: 'legacy_6m', cnValue: '历史问题', enValue: '' }],
    resolveResult: [{ key: 'fixed', cnValue: '已修复', enValue: '' }],
};

function renderForm(overrides: Partial<BugDetail> = {}) {
    const onPatch = vi.fn(async (_patch: PatchBugInput) => undefined);
    function Form() {
        const [bug, setBug] = useState({ ...initialBug, ...overrides });
        return <><BugRetrospectiveSection bug={bug} enums={enums} patching={false} onPatch={async (patch) => {
            await onPatch(patch);
            setBug((current) => ({ ...current, note: patch.note ?? current.note,
                resolution: { ...current.resolution, reason: patch.resolutionReason ?? current.resolution?.reason },
                retrospective: { ...current.retrospective, ...patch.retrospective } as BugDetail['retrospective'] }));
        }} /><Link to="/list">返回列表</Link></>;
    }
    render(<MemoryRouter initialEntries={['/bugs/bug-1']}><Routes>
        <Route path="/bugs/bug-1" element={<Form />} /><Route path="/list" element={<p>Bug 列表</p>} />
    </Routes></MemoryRouter>);
    fireEvent.click(screen.getByRole('button', { name: '复盘' }));
    return { onPatch, user: userEvent.setup() };
}

async function editNote(value: string) {
    fireEvent.click(screen.getByRole('button', { name: '编辑缺陷根因' }));
    fireEvent.change(screen.getByRole('textbox', { name: '编辑缺陷根因' }), { target: { value } });
}

async function editRichText(label: string, value: string) {
    fireEvent.click(screen.getByRole('button', { name: label }));
    fireEvent.change(screen.getByRole('textbox', { name: '富文本编辑' }), { target: { value } });
}

beforeEach(() => { uploads.read.mockReset().mockImplementation(async (html) => html); });

describe('复盘统一提交', () => {
    it('根因、下拉、CR 人和富文本编辑均不保存，提交时只发一次合并 PATCH', async () => {
        const { onPatch, user } = renderForm();
        await editNote('  新根因  ');
        for (const [label, value] of [['编辑是否漏提', 'yes'], ['编辑是否漏测', 'no'], ['编辑不属于漏测的原因', 'legacy_6m'], ['编辑解决结果', 'fixed']]) {
            await user.click(screen.getByRole('button', { name: label }));
            await user.selectOptions(screen.getByRole('combobox', { name: label }), value);
        }
        await user.selectOptions(screen.getByRole('listbox', { name: '代码CR人' }), 'u1');
        await editRichText('编辑影响范围', '<p>影响范围</p>');
        expect(onPatch).not.toHaveBeenCalled();
        await user.click(screen.getByRole('button', { name: '提交复盘' }));
        await waitFor(() => expect(onPatch).toHaveBeenCalledTimes(1));
        expect(onPatch).toHaveBeenCalledWith({ note: '新根因', resolutionReason: 'fixed', retrospective: {
            missedReport: true, missedTest: false, notMissedTestReason: 'legacy_6m', codeReviewerIds: ['u1'], impactScope: '<p>影响范围</p>',
        } });
        await waitFor(() => expect(screen.queryByText('未提交')).toBeNull());
        expect(screen.getByText('新根因')).toBeTruthy();
        await user.click(screen.getByRole('button', { name: '提交复盘' }));
        expect(onPatch).toHaveBeenCalledTimes(1);
    });

    it('未失焦直接提交根因时保留最后一次输入', async () => {
        const { onPatch } = renderForm();
        await editNote('最后输入');
        fireEvent.click(screen.getByRole('button', { name: '提交复盘' }));
        await waitFor(() => expect(onPatch).toHaveBeenCalledWith({ note: '最后输入' }));
    });

    it('富文本失焦只更新草稿，折叠再展开仍保留，统一提交前没有请求', async () => {
        const { onPatch, user } = renderForm();
        await editRichText('编辑改进措施', '<p>加强回归</p>');
        await user.click(screen.getByRole('button', { name: '复盘' }));
        await user.click(screen.getByRole('button', { name: '复盘' }));
        expect(onPatch).not.toHaveBeenCalled();
        expect(screen.getByText('加强回归')).toBeTruthy();
        await user.click(screen.getByRole('button', { name: '提交复盘' }));
        await waitFor(() => expect(onPatch).toHaveBeenCalledWith({ retrospective: { improvement: '<p>加强回归</p>' } }));
    });

    it('统一提交等待图片上传，并使用上传后的 HTML', async () => {
        let finish!: (html: string) => void;
        uploads.read.mockImplementation(() => new Promise((resolve) => { finish = resolve; }));
        const { onPatch } = renderForm();
        await editRichText('编辑影响范围', '<p>临时上传内容</p>');
        fireEvent.click(screen.getByRole('button', { name: '提交复盘' }));
        await waitFor(() => expect(uploads.read).toHaveBeenCalled());
        expect(onPatch).not.toHaveBeenCalled();
        expect(screen.getByRole('button', { name: '提交复盘' })).toHaveProperty('disabled', true);
        await act(async () => finish('<p>影响范围<img src="https://example.com/uploaded.png"></p>'));
        await waitFor(() => expect(onPatch).toHaveBeenCalledWith({ retrospective: { impactScope: '<p>影响范围<img src="https://example.com/uploaded.png"></p>' } }));
    });

    it('折叠前等待图片上传，编辑器卸载后重新展开仍能提交最终图片地址', async () => {
        let finish!: (html: string) => void;
        uploads.read.mockImplementation(() => new Promise((resolve) => { finish = resolve; }));
        const { onPatch, user } = renderForm();
        await editRichText('编辑引起缺陷的代码贴图', '<p>上传中</p>');
        await user.click(screen.getByRole('button', { name: '复盘' }));
        await act(async () => { await new Promise((resolve) => setTimeout(resolve, 250)); });
        expect(screen.getByRole('textbox', { name: '富文本编辑' })).toBeTruthy();
        expect(onPatch).not.toHaveBeenCalled();
        await act(async () => finish('<p>代码贴图<img src="https://example.com/code.png"></p>'));
        await waitFor(() => expect(screen.queryByRole('button', { name: '编辑引起缺陷的代码贴图' })).toBeNull());
        await user.click(screen.getByRole('button', { name: '复盘' }));
        await user.click(screen.getByRole('button', { name: '提交复盘' }));
        await waitFor(() => expect(onPatch).toHaveBeenCalledWith({ retrospective: { codeImages: '<p>代码贴图<img src="https://example.com/code.png"></p>' } }));
    });

    it('上传失败不发送 PATCH，输入保留，重试后一次提交', async () => {
        uploads.read.mockRejectedValueOnce(new Error('图片上传失败'));
        const { onPatch, user } = renderForm();
        await editRichText('编辑影响范围', '<p>待上传内容</p>');
        fireEvent.click(screen.getByRole('button', { name: '提交复盘' }));
        await screen.findByText('请检查复盘内容的字数或图片上传状态后重试');
        expect(onPatch).not.toHaveBeenCalled();
        expect(screen.getByRole('textbox', { name: '富文本编辑' })).toHaveProperty('value', '<p>待上传内容</p>');
        await user.click(screen.getByRole('button', { name: '提交复盘' }));
        await waitFor(() => expect(onPatch).toHaveBeenCalledTimes(1));
    });

    it('提交失败保留所有字段，重试发送相同合并内容', async () => {
        const { onPatch, user } = renderForm();
        onPatch.mockRejectedValueOnce(new Error('network'));
        await editNote('保留根因');
        await editRichText('编辑影响范围', '<p>保留范围</p>');
        await user.click(screen.getByRole('button', { name: '提交复盘' }));
        await screen.findByText('提交失败，修改已保留，请重试');
        expect(screen.getByText('未提交')).toBeTruthy();
        expect(screen.getByText('保留范围')).toBeTruthy();
        await user.click(screen.getByRole('button', { name: '提交复盘' }));
        await waitFor(() => expect(onPatch).toHaveBeenCalledTimes(2));
        expect(onPatch.mock.calls[0]).toEqual(onPatch.mock.calls[1]);
    });

    it('连续点击只产生一个请求，提交完成前禁止再次操作', async () => {
        let finish!: () => void;
        const { onPatch } = renderForm();
        onPatch.mockImplementation(() => new Promise((resolve) => { finish = () => resolve(undefined); }));
        await editNote('根因');
        const button = screen.getByRole('button', { name: '提交复盘' });
        fireEvent.click(button);
        fireEvent.click(button);
        await waitFor(() => expect(onPatch).toHaveBeenCalledTimes(1));
        expect(button).toHaveProperty('disabled', true);
        await act(async () => finish());
    });

    it.each(['note', 'richtext'])('%s 超长时整份复盘不提交', async (field) => {
        const { onPatch } = renderForm();
        if (field === 'note') await editNote('甲'.repeat(2001));
        else await editRichText('编辑改进措施', `<p>${'甲'.repeat(2001)}</p>`);
        fireEvent.click(screen.getByRole('button', { name: '提交复盘' }));
        await waitFor(() => expect(screen.getAllByRole('alert').length).toBeGreaterThan(0));
        expect(onPatch).not.toHaveBeenCalled();
        expect(screen.getByText('2001/2000')).toBeTruthy();
    });

    it('无改动或改回原值不会提交，避免额外通知', async () => {
        const { onPatch, user } = renderForm({ note: '原根因' });
        await user.click(screen.getByRole('button', { name: '提交复盘' }));
        await editNote('修改后');
        fireEvent.change(screen.getByRole('textbox', { name: '编辑缺陷根因' }), { target: { value: '原根因' } });
        await user.click(screen.getByRole('button', { name: '提交复盘' }));
        expect(onPatch).not.toHaveBeenCalled();
        expect(screen.queryByText('未提交')).toBeNull();
    });

    it('根因按 Escape 撤销本次编辑，不提交撤销的修改', async () => {
        const { onPatch, user } = renderForm({ note: '原根因' });
        await editNote('需要撤销');
        fireEvent.keyDown(screen.getByRole('textbox', { name: '编辑缺陷根因' }), { key: 'Escape' });
        expect(screen.getByText('原根因')).toBeTruthy();
        await user.click(screen.getByRole('button', { name: '提交复盘' }));
        expect(onPatch).not.toHaveBeenCalled();
    });

    it('服务端刷新不覆盖本地草稿，提交只携带本次修改的字段', async () => {
        const onPatch = vi.fn(async () => undefined);
        const view = render(<BugRetrospectiveSection bug={initialBug} patching={false} onPatch={onPatch} />, { wrapper: MemoryRouter });
        fireEvent.click(screen.getByRole('button', { name: '复盘' }));
        await editNote('本地根因');
        view.rerender(<BugRetrospectiveSection bug={{ ...initialBug, retrospective: { impactScope: '<p>他人更新的范围</p>' } }} patching={false} onPatch={onPatch} />);
        expect(screen.getByRole('textbox', { name: '编辑缺陷根因' })).toHaveProperty('value', '本地根因');
        expect(screen.getByText('他人更新的范围')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '提交复盘' }));
        await waitFor(() => expect(onPatch).toHaveBeenCalledWith({ note: '本地根因' }));
    });

    it('关闭 Bug 的缺项校验触发时，提醒先提交已填写的复盘草稿', async () => {
        const { onPatch } = renderForm();
        await editRichText('编辑改进措施', '<p>待提交措施</p>');
        act(() => requestRetrospectiveRequiredFields(['improvement']));
        expect(screen.getByText('复盘修改尚未提交，请先提交复盘')).toBeTruthy();
        expect(onPatch).not.toHaveBeenCalled();
    });

    it('有未提交草稿时离开需要确认，继续编辑保留输入', async () => {
        const { onPatch, user } = renderForm();
        await editRichText('编辑改进措施', '<p>未提交措施</p>');
        await user.click(screen.getByRole('link', { name: '返回列表' }));
        await screen.findByText('放弃未提交的复盘？');
        await user.click(screen.getByRole('button', { name: '继续编辑' }));
        expect(screen.getByText('未提交措施')).toBeTruthy();
        expect(onPatch).not.toHaveBeenCalled();
        await user.click(screen.getByRole('link', { name: '返回列表' }));
        await user.click(screen.getByRole('button', { name: '放弃修改并离开' }));
        expect(screen.getByText('Bug 列表')).toBeTruthy();
        expect(onPatch).not.toHaveBeenCalled();
    });
});
