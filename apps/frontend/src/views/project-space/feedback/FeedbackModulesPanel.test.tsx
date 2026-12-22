import { useState } from 'react';
import { fireEvent, render, screen, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { FeedbackDetail } from '@/api/feedbackApi';
import { FeedbackModulesPanel } from './FeedbackModulesPanel';
import type { FeedbackModuleData } from './feedbackModules';

vi.mock('@/components/RichTextEditor', () => ({ RichTextEditor: ({ value, onChange, disabled }: { value: string; onChange: (value: string) => void; disabled: boolean }) => <textarea aria-label="富文本内容" value={value} disabled={disabled} onChange={(event) => onChange(event.target.value)} /> }));
vi.mock('@/components/RichTextHtmlPreview', () => ({ RichTextHtmlPreview: ({ html }: { html: string }) => <div>{html}</div> }));

const options = { suggestionTypes: ['交互优化'], issueTypes: ['交互问题'], reviewResults: ['检查通过', '持续提升'] };
function detail(kind: 'suggestion' | 'issue', step: string): FeedbackDetail {
    const stage = step === 'closed' ? 'closed' : step === 'ts_review' ? 'pending_review' : step === 'ts_confirmation' ? 'pending_confirmation' : 'processing';
    return { feedbackType: kind, stage, currentStep: step, isSuspended: false, nodeAttempt: 1, participants: [], nodeData: {}, nodeResults: {}, nodeResultValidity: {}, fieldRules: {} } as unknown as FeedbackDetail;
}

describe('type-specific feedback detail modules', () => {
    it('keeps select Escape inside the assessment without closing the detail drawer', () => {
        const value = detail('suggestion', 'suggestion_evaluation');
        value.fieldRules['suggestionEvaluation.conclusion'] = { visible: true, readOnly: false, required: true };
        const parentKeyDown = vi.fn((event) => { if (event.key === 'Escape' && !event.defaultPrevented) throw new Error('Escape would close the drawer'); });
        const onChange = vi.fn();
        render(<div onKeyDown={parentKeyDown}><FeedbackModulesPanel detail={value} options={options} onChange={onChange} /></div>);
        const select = screen.getByRole('combobox', { name: '建议评估 处理结论' });
        fireEvent.keyDown(select, { key: 'Escape' });
        expect(parentKeyDown).toHaveBeenCalledOnce();
        expect(parentKeyDown.mock.calls[0][0].defaultPrevented).toBe(true);
        expect(onChange).not.toHaveBeenCalled();
        fireEvent.keyDown(select, { key: 'ArrowDown' });
        expect(parentKeyDown).toHaveBeenCalledTimes(2);
    });

    it('shows the four PRD priority labels while preserving stored priority codes', () => {
        const value = detail('suggestion', 'suggestion_evaluation');
        value.nodeData = { suggestionEvaluation: { conclusion: '有效建议', priority: 'P2' } };
        value.fieldRules['suggestionEvaluation.priority'] = { visible: true, readOnly: false, required: true };
        const onChange = vi.fn();
        render(<FeedbackModulesPanel detail={value} options={options} onChange={onChange} />);
        const select = screen.getByRole('combobox', { name: '建议评估 优先级' }) as HTMLSelectElement;
        expect(within(select).getAllByRole('option').map((item) => item.textContent)).toEqual(['请选择', '紧急P0', '高P1', '中P2', '低P3']);
        expect(select.selectedOptions[0].textContent).toBe('中P2');
        for (const priority of ['P0', 'P1', 'P2', 'P3']) {
            fireEvent.change(select, { target: { value: priority } });
            expect(onChange).toHaveBeenLastCalledWith('suggestionEvaluation', { conclusion: '有效建议', priority });
        }
    });
    it.each(['', '计划支持', '长期规划'])('only offers the three PRD conclusions even with a stored legacy value %s', (conclusion) => {
        const value = detail('suggestion', 'suggestion_evaluation');
        value.nodeData = { suggestionEvaluation: { conclusion } };
        value.fieldRules['suggestionEvaluation.conclusion'] = { visible: true, readOnly: false, required: true };
        render(<FeedbackModulesPanel detail={value} options={options} onChange={vi.fn()} />);
        const choices = within(screen.getByRole('combobox', { name: '建议评估 处理结论' })).getAllByRole('option');
        expect(choices.map((choice) => choice.textContent)).toEqual(['请选择', '有效建议', '无效建议', '无法判断']);
        if (conclusion) expect(screen.getByRole('alert').textContent).toContain('请重新选择');
    });
    it.each(['有效建议', '无效建议', '无法判断'])('marks reply required for invalid and unknown conclusions: %s', (conclusion) => {
        const value = detail('suggestion', 'suggestion_evaluation');
        value.nodeData = { suggestionEvaluation: { conclusion } };
        value.fieldRules['suggestionEvaluation.reply'] = { visible: true, readOnly: false, required: false };
        const { container } = render(<FeedbackModulesPanel detail={value} options={options} onChange={vi.fn()} />);
        const label = [...container.querySelectorAll('label')].find((item) => item.textContent?.includes('回复内容'))!;
        expect(label.textContent?.includes('*')).toBe(['无效建议', '无法判断'].includes(conclusion));
    });
    it('keeps legacy formal conclusion readable as history', () => {
        const value = detail('suggestion', 'closed');
        value.nodeResults = { suggestionEvaluation: { submissionId: 'legacy', submittedBy: 'pd', submittedAt: '', attachmentIds: [], data: { conclusion: '长期规划' } } };
        render(<FeedbackModulesPanel detail={value} options={options} onChange={vi.fn()} />);
        expect(screen.getByText('长期规划')).toBeTruthy();
        expect(screen.queryByRole('combobox', { name: '建议评估 处理结论' })).toBeNull();
    });
    it('places requirement association inside the current suggestion assessment between complexity and reply', () => {
        const value = detail('suggestion', 'suggestion_evaluation');
        value.nodeData = { suggestionEvaluation: { conclusion: '有效建议' } };
        for (const key of ['conclusion', 'suggestionType', 'priority', 'complexity', 'reply']) value.fieldRules[`suggestionEvaluation.${key}`] = { visible: true, readOnly: false, required: true };
        const { container } = render(<FeedbackModulesPanel detail={value} options={options} onChange={vi.fn()} associations={<section aria-label="关联需求入口">关联需求</section>} />);
        const form = screen.getByRole('region', { name: '建议评估当前填写' });
        const association = within(form).getByRole('region', { name: '关联需求入口' });
        const complexity = within(form).getByRole('combobox', { name: '建议评估 复杂度' });
        const reply = within(form).getByRole('textbox', { name: '富文本内容' });
        expect(complexity.compareDocumentPosition(association) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
        expect(association.compareDocumentPosition(reply) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
        expect(container.querySelector('[data-suggestion-form="true"]')?.contains(association)).toBe(true);
        expect(screen.getAllByRole('region', { name: '关联需求入口' })).toHaveLength(1);
    });
    it('keeps requirement association outside the completed suggestion assessment', () => {
        const value = detail('suggestion', 'ts_confirmation');
        if (value.feedbackType !== 'suggestion') throw new Error('fixture');
        value.nodeResults.suggestionEvaluation = { submissionId: 'evaluation', submittedBy: 'PD', submittedAt: '', attachmentIds: [], data: { conclusion: '有效建议', reply: '已提交回复' } };
        render(<FeedbackModulesPanel detail={value} options={options} onChange={vi.fn()} associations={<section aria-label="关联需求入口">关联需求</section>} />);
        const evaluation = screen.getByRole('region', { name: '建议评估结果' });
        expect(within(evaluation).queryByRole('region', { name: '关联需求入口' })).toBeNull();
        expect(within(screen.getByRole('region', { name: '评估模块' })).getByRole('region', { name: '关联需求入口' })).toBeTruthy();
    });
    it.each([['issue_evaluation', 'QC 评估当前填写'], ['issue_processing', 'QC 评估当前填写']])('places Bug association inside the current issue form for %s, after its feedback', (step, title) => {
        const value = detail('issue', step);
        const module = 'issueEvaluation';
        const field = 'comment';
        value.fieldRules[`${module}.${field}`] = { visible: true, readOnly: false, required: true };
        render(<FeedbackModulesPanel detail={value} options={options} onChange={vi.fn()} associations={<section aria-label="关联 Bug 入口">关联 Bug</section>} />);
        const form = screen.getByRole('region', { name: title });
        const association = within(form).getByRole('region', { name: '关联 Bug 入口' });
        const feedback = within(form).getByRole('textbox', { name: '富文本内容' });
        expect(feedback.compareDocumentPosition(association) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
        expect(screen.getAllByRole('region', { name: '关联 Bug 入口' })).toHaveLength(1);
    });
    it('keeps Bug association outside the completed issue result', () => {
        const value = detail('issue', 'ts_confirmation');
        if (value.feedbackType !== 'issue') throw new Error('fixture');
        value.nodeResults.issueEvaluation = { submissionId: 'qc', submittedBy: 'QC', submittedAt: '', attachmentIds: [], data: { engineeringConclusion: '确认 Bug', issueType: '性能问题', comment: '已提交' } };
        render(<FeedbackModulesPanel detail={value} options={options} onChange={vi.fn()} associations={<section aria-label="关联 Bug 入口">关联 Bug</section>} />);
        expect(within(screen.getByRole('region', { name: 'QC 评估结果' })).queryByRole('region', { name: '关联 Bug 入口' })).toBeNull();
        expect(within(screen.getByRole('region', { name: '评估模块' })).getByRole('region', { name: '关联 Bug 入口' })).toBeTruthy();
    });
    it('uses the thirteen PRD issue type options when the dictionary is empty', () => {
        const value = detail('issue', 'issue_evaluation');
        value.nodeData = { issueEvaluation: { engineeringConclusion: '确认 Bug' } };
        value.fieldRules['issueEvaluation.issueType'] = { visible: true, readOnly: false, required: true };
        const onChange = vi.fn();
        render(<FeedbackModulesPanel detail={value} options={{ ...options, issueTypes: [] }} onChange={onChange} />);
        const select = screen.getByRole('combobox', { name: 'QC 评估 问题类型' });
        expect(within(select).getAllByRole('option').map((item) => item.textContent).filter(Boolean)).toEqual(['请选择', '功能缺失问题', '交互优化问题', '文案优化问题', '开发配置问题', '运维配置问题', '运营配置问题', '代码类问题', '代码类问题-未通知测试', '网络/卡顿问题', '风控/合规问题', '性能问题', '兼容性问题', '脚本类问题']);
        fireEvent.change(select, { target: { value: '性能问题' } });
        expect(onChange).toHaveBeenCalledWith('issueEvaluation', { engineeringConclusion: '确认 Bug', issueType: '性能问题' });
    });
    it('keeps historical issue types readable in the single select', () => {
        const value = detail('issue', 'issue_evaluation');
        value.nodeData = { issueEvaluation: { engineeringConclusion: '确认 Bug' } };
        value.fieldRules['issueEvaluation.issueType'] = { visible: true, readOnly: false, required: true };
        render(<FeedbackModulesPanel detail={value} draft={{ engineeringConclusion: '确认 Bug', issueType: '历史分类' }} options={{ ...options, issueTypes: [] }} onChange={vi.fn()} />);
        expect((screen.getByRole('combobox', { name: 'QC 评估 问题类型' }) as HTMLSelectElement).value).toBe('历史分类');
    });
    it('keeps suggestion type a five-option single select when the dictionary is empty', () => {
        const value = detail('suggestion', 'suggestion_evaluation');
        value.fieldRules['suggestionEvaluation.conclusion'] = { visible: true, readOnly: false, required: true };
        const onChange = vi.fn();
        render(<FeedbackModulesPanel detail={value} draft={{ conclusion: '有效建议' }} options={{ ...options, suggestionTypes: [] }} onChange={onChange} />);
        const select = screen.getByRole('combobox', { name: '建议评估 建议类型' });
        expect(screen.queryByRole('textbox', { name: '建议评估 建议类型' })).toBeNull();
        expect(within(select).getAllByRole('option').map((item) => item.textContent).filter(Boolean)).toEqual(['请选择', '功能优化', '交互优化', '文案优化', '新增功能', '配置修改']);
        fireEvent.change(select, { target: { value: '配置修改' } });
        expect(onChange).toHaveBeenCalledWith('suggestionEvaluation', { conclusion: '有效建议', suggestionType: '配置修改' });
    });
    it('retains a historical suggestion type without allowing free text entry', () => {
        const value = detail('suggestion', 'suggestion_evaluation');
        value.fieldRules['suggestionEvaluation.conclusion'] = { visible: true, readOnly: false, required: true };
        render(<FeedbackModulesPanel detail={value} draft={{ conclusion: '有效建议', suggestionType: '历史分类' }} options={{ ...options, suggestionTypes: [] }} onChange={vi.fn()} />);
        expect((screen.getByRole('combobox', { name: '建议评估 建议类型' }) as HTMLSelectElement).value).toBe('历史分类');
        expect(screen.queryByRole('textbox', { name: '建议评估 建议类型' })).toBeNull();
    });
    it('shows one editable QC assessment without an additional processing step', () => {
        const value = detail('issue', 'issue_evaluation');
        value.nodeData = { issueEvaluation: { engineeringConclusion: '确认 Bug' } };
        for (const key of ['engineeringConclusion', 'issueType', 'comment']) value.fieldRules[`issueEvaluation.${key}`] = { visible: true, readOnly: false, required: true };
        const onChange = vi.fn();
        render(<FeedbackModulesPanel detail={value} options={options} onChange={onChange} />);
        expect(screen.getByLabelText('QC 评估 产研评估结论')).toBeTruthy();
        expect(screen.getByLabelText('QC 评估 问题类型')).toBeTruthy();
        expect(screen.getByText('补充意见')).toBeTruthy();
        expect(screen.queryByRole('list', { name: '问题单评估步骤' })).toBeNull();
        expect(screen.queryByText('是否资损')).toBeNull();
        fireEvent.change(screen.getByLabelText('QC 评估 产研评估结论'), { target: { value: '非 Bug' } });
        expect(onChange).toHaveBeenCalledWith('issueEvaluation', { engineeringConclusion: '非 Bug' });
    });
    it.each(['非 Bug', '无法判断', '确认 Bug'])('uses conditional QC fields for %s', (conclusion) => {
        const value = detail('issue', 'issue_evaluation');
        value.nodeData = { issueEvaluation: { engineeringConclusion: conclusion } };
        for (const key of ['engineeringConclusion', 'issueType', 'comment']) value.fieldRules[`issueEvaluation.${key}`] = { visible: true, readOnly: false, required: false };
        const { container } = render(<FeedbackModulesPanel detail={value} options={options} onChange={vi.fn()} />);
        expect(screen.queryByLabelText('QC 评估 问题类型') !== null).toBe(conclusion === '确认 Bug');
        const commentLabel = [...container.querySelectorAll('label')].find((label) => label.textContent?.includes('补充意见'))!;
        expect(commentLabel.textContent?.includes('*')).toBe(true);
        expect(screen.queryByText('是否资损')).toBeNull();
    });
    it('shows completed review results without empty optional descriptions and keeps descriptions that were filled', () => {
        const value = detail('issue', 'closed');
        if (value.feedbackType !== 'issue') throw new Error('fixture');
        value.nodeResults.review = { submissionId: 'review', submittedBy: 'QC', submittedAt: '2026-10-10', attachmentIds: [], data: {
            timeliness: { result: '检查通过' }, analysis: { result: '持续提升', problemDescription: '已填写的分析意见' }, accuracy: { result: '检查通过', problemDescription: '<p></p>' }, reasonableness: { result: '检查通过' },
        } };
        value.nodeResultValidity.review = { submissionId: 'review', valid: true, submittedVersion: 1, cycleNo: 1, nodeAttempt: 1 };
        render(<FeedbackModulesPanel detail={value} options={options} onChange={vi.fn()} />);
        expect(screen.getAllByText('检查通过')).toHaveLength(3);
        expect(screen.getByText('持续提升')).toBeTruthy();
        expect(screen.getByText('分析度问题描述')).toBeTruthy();
        expect(screen.getByText('已填写的分析意见')).toBeTruthy();
        for (const label of ['时效性问题描述', '准确性问题描述', '合理性问题描述']) expect(screen.queryByText(label)).toBeNull();
    });
    it.each(['无效建议', '无法判断'])('shows only conclusion and reply for %s and restores prior assessment values after a local switch', (conclusion) => {
        const value = detail('suggestion', 'suggestion_evaluation');
        value.fieldRules = {
            'suggestionEvaluation.conclusion': { visible: true, readOnly: false, required: true },
            'suggestionEvaluation.reply': { visible: true, readOnly: false, required: true },
            'suggestionEvaluation.priority': { visible: false, readOnly: true, required: false },
        };
        const onChange = vi.fn();
        const draft = { conclusion, reply: '解释原因', priority: 'P1', complexity: 'L3', suggestionType: '交互优化' };
        const view = render(<FeedbackModulesPanel detail={value} draft={draft} options={options} onChange={onChange} />);
        expect(screen.queryByLabelText('建议评估 优先级')).toBeNull();
        expect(screen.queryByText('QC 评估')).toBeNull();
        expect(screen.getByRole('textbox', { name: '富文本内容' })).toBeTruthy();
        view.rerender(<FeedbackModulesPanel detail={value} draft={{ ...draft, conclusion: '有效建议' }} options={options} onChange={onChange} />);
        expect((screen.getByLabelText('建议评估 优先级') as HTMLSelectElement).value).toBe('P1');
        expect((screen.getByLabelText('建议评估 复杂度') as HTMLSelectElement).value).toBe('L3');
        expect((screen.getByLabelText('建议评估 建议类型') as HTMLSelectElement).value).toBe('交互优化');
    });
    it('restores the QC assessment to one editable form for a legacy returned processing step', () => {
        const value = detail('issue', 'issue_processing');
        value.nodeData = { issueEvaluation: { engineeringConclusion: '确认 Bug', issueType: '性能问题', comment: 'QC 的意见' } };
        value.nodeResults = { issueEvaluation: { submissionId: 'old', submittedBy: 'qc', submittedAt: '', attachmentIds: [], data: { comment: '旧意见' } }, issueProcessing: { submissionId: 'processing', submittedBy: 'qc', submittedAt: '', attachmentIds: [], data: { rootCause: '旧根因' } } };
        value.fieldRules['issueEvaluation.comment'] = { visible: true, readOnly: false, required: false };
        const onChange = vi.fn();
        render(<FeedbackModulesPanel detail={value} options={options} onChange={onChange} />);
        expect(screen.queryByRole('region', { name: 'QC 评估结果' })).toBeNull();
        expect(screen.queryByRole('region', { name: '问题处理结果' })).toBeNull();
        const current = screen.getByRole('region', { name: 'QC 评估当前填写' });
        const editor = within(current).getByRole('textbox', { name: '富文本内容' });
        expect((editor as HTMLTextAreaElement).value).toBe('QC 的意见');
        fireEvent.change(editor, { target: { value: '修正意见' } });
        expect(onChange).toHaveBeenCalledWith('issueEvaluation', expect.objectContaining({ comment: '修正意见' }));
    });
    it('uses four review radio groups, reveals required inputs for improvement, and retains text when switching back', () => {
        const value = detail('issue', 'ts_review');
        for (const key of ['timeliness', 'analysis', 'accuracy', 'reasonableness']) {
            value.fieldRules[`review.${key}.result`] = { visible: true, readOnly: false, required: true };
            value.fieldRules[`review.${key}.problemDescription`] = { visible: true, readOnly: false, required: false };
        }
        function Review() {
            const [draft, setDraft] = useState<FeedbackModuleData>({ timeliness: { result: '检查通过', problemDescription: '之前填写的意见' } });
            return <FeedbackModulesPanel detail={value} draft={draft} options={options} onChange={(_, next) => setDraft(next)} />;
        }
        render(<Review />);
        expect(screen.getAllByRole('radiogroup')).toHaveLength(4);
        expect(screen.queryByText('时效性问题描述')).toBeNull();
        const choices = within(screen.getByRole('radiogroup', { name: 'TS Check 审核 时效性' }));
        fireEvent.click(choices.getByRole('radio', { name: '持续提升' }));
        expect((screen.getByRole('textbox', { name: 'TS Check 审核 时效性问题描述' }) as HTMLInputElement).value).toBe('之前填写的意见');
        const input = screen.getByRole('textbox', { name: 'TS Check 审核 时效性问题描述' });
        expect(input.tagName).toBe('INPUT');
        expect(input.getAttribute('aria-required')).toBe('true');
        fireEvent.change(screen.getByRole('textbox', { name: 'TS Check 审核 时效性问题描述' }), { target: { value: '更新后的意见' } });
        fireEvent.click(choices.getByRole('radio', { name: '检查通过' }));
        expect(screen.queryByText('时效性问题描述')).toBeNull();
        fireEvent.click(choices.getByRole('radio', { name: '持续提升' }));
        expect((screen.getByRole('textbox', { name: 'TS Check 审核 时效性问题描述' }) as HTMLInputElement).value).toBe('更新后的意见');
    });
    it.each(['suggestion', 'issue'] as const)('keeps %s improvement descriptions independent and hides passing dimensions', (kind) => {
        const value = detail(kind, 'ts_review');
        const dimensions = kind === 'issue' ? ['timeliness', 'analysis', 'accuracy', 'reasonableness'] : ['timeliness', 'accuracy', 'resolutionRate'];
        const draft: FeedbackModuleData = {};
        for (const key of dimensions) {
            const resultKey = kind === 'issue' ? `${key}.result` : key;
            const descriptionKey = kind === 'issue' ? `${key}.problemDescription` : `${key}Description`;
            value.fieldRules[`review.${resultKey}`] = { visible: true, readOnly: false, required: true };
            value.fieldRules[`review.${descriptionKey}`] = { visible: true, readOnly: false, required: false };
            if (kind === 'issue') draft[key] = { result: '持续提升', problemDescription: `${key}的意见` };
            else {
                draft[key] = '持续提升';
                draft[`${key}Description`] = `${key}的意见`;
            }
        }
        function Review() {
            const [data, setData] = useState(draft);
            return <FeedbackModulesPanel detail={value} draft={data} options={options} onChange={(_, next) => setData(next)} />;
        }
        render(<Review />);
        const inputs = screen.getAllByRole('textbox');
        expect(inputs).toHaveLength(dimensions.length);
        expect(inputs.map((input) => (input as HTMLInputElement).value)).toEqual(dimensions.map((key) => `${key}的意见`));
        const choices = kind === 'issue'
            ? within(screen.getByRole('radiogroup', { name: 'TS Check 审核 时效性' })).getByRole('radio', { name: '检查通过' })
            : screen.getByRole('combobox', { name: 'TS Check 审核 时效性' });
        if (kind === 'issue') fireEvent.click(choices);
        else fireEvent.change(choices, { target: { value: '检查通过' } });
        expect(screen.queryByRole('textbox', { name: 'TS Check 审核 时效性问题描述' })).toBeNull();
        expect(screen.getAllByRole('textbox').map((input) => (input as HTMLInputElement).value)).toEqual(dimensions.slice(1).map((key) => `${key}的意见`));
    });
    it('reads legacy rich text in the review input and displays field validation without changing the saved draft', () => {
        const value = detail('issue', 'ts_review');
        value.fieldRules['review.accuracy.problemDescription'] = { visible: true, readOnly: false, required: true };
        const draft = { accuracy: { result: '修正回复', problemDescription: '<p>原始意见 &amp; 建议</p>' } };
        const onChange = vi.fn();
        const view = render(<FeedbackModulesPanel detail={value} draft={draft} options={options} onChange={onChange} fieldErrors={{ 'review.accuracy.problemDescription': '请填写问题描述' }} />);
        const input = screen.getByRole('textbox', { name: 'TS Check 审核 准确性问题描述' }) as HTMLInputElement;
        expect(input.value).toBe('原始意见 & 建议');
        expect(input.getAttribute('aria-invalid')).toBe('true');
        expect(screen.getByRole('alert').textContent).toBe('请填写问题描述');
        expect(onChange).not.toHaveBeenCalled();
        view.rerender(<FeedbackModulesPanel detail={value} draft={draft} options={options} onChange={onChange} disabled />);
        expect((screen.getByRole('textbox', { name: 'TS Check 审核 准确性问题描述' }) as HTMLInputElement).disabled).toBe(true);
        view.rerender(<FeedbackModulesPanel detail={{ ...value, isSuspended: true }} draft={draft} options={options} onChange={onChange} />);
        expect(screen.queryByRole('textbox')).toBeNull();
    });
    it('disables review choices while saving and does not render editable confirmation outcome fields', () => {
        const value = detail('issue', 'ts_review');
        value.fieldRules['review.timeliness.result'] = { visible: true, readOnly: false, required: true };
        value.nodeResults.confirmation = { submissionId: 'confirm', submittedBy: 'TS', submittedAt: '2026-10-10', attachmentIds: [], data: { completed: true, passed: true, comment: '确认意见' } };
        render(<FeedbackModulesPanel detail={value} options={options} disabled onChange={vi.fn()} />);
        const result = within(screen.getByRole('region', { name: 'TS 确认结果' }));
        expect(result.getByText('确认结论')).toBeTruthy();
        expect(result.getByText('TS确认结果是否完成')).toBeTruthy();
        expect(result.getByText('是')).toBeTruthy();
        expect(result.queryByRole('textbox')).toBeNull();
        for (const radio of screen.getAllByRole('radio')) expect((radio as HTMLInputElement).disabled).toBe(true);
        expect(screen.queryByLabelText('TS 确认 TS确认结果是否完成')).toBeNull();
    });
    it('uses three review dimensions for suggestions and four plus optional descriptions for issues', () => {
        for (const kind of ['suggestion', 'issue'] as const) {
            const value = detail(kind, 'ts_review');
            const { unmount } = render(<FeedbackModulesPanel detail={value} options={options} onChange={vi.fn()} />);
            expect(screen.queryByText('解决率') !== null).toBe(kind === 'suggestion');
            expect(screen.queryByText('分析度') !== null).toBe(kind === 'issue');
            expect(screen.queryByText('合理性') !== null).toBe(kind === 'issue');
            expect(screen.queryByText('产品建议') !== null).toBe(kind === 'issue');
            unmount();
        }
    });
});

it('reveals only the fields for the locally selected issue conclusion while the unsaved server rules are still hidden', () => {
    const value = detail('issue', 'issue_evaluation');
    value.fieldRules = {
        'issueEvaluation.engineeringConclusion': { visible: true, readOnly: false, required: true },
        'issueEvaluation.issueType': { visible: false, readOnly: true, required: false },
        'issueEvaluation.comment': { visible: true, readOnly: false, required: false },
    };
    function Assessment() {
        const [draft, setDraft] = useState<FeedbackModuleData>({});
        return <FeedbackModulesPanel detail={value} draft={draft} options={options} onChange={(_, next) => setDraft(next)} />;
    }
    render(<Assessment />);
    const conclusion = screen.getByRole('combobox', { name: 'QC 评估 产研评估结论' });
    expect(screen.queryByRole('combobox', { name: 'QC 评估 问题类型' })).toBeNull();
    for (const choice of ['非 Bug', '无法判断']) {
        fireEvent.change(conclusion, { target: { value: choice } });
        expect(screen.queryByRole('combobox', { name: 'QC 评估 问题类型' })).toBeNull();
    }
    fireEvent.change(conclusion, { target: { value: '确认 Bug' } });
    const type = screen.getByRole('combobox', { name: 'QC 评估 问题类型' });
    expect(type.hasAttribute('disabled')).toBe(false);
    fireEvent.change(type, { target: { value: '交互问题' } });
    expect((type as HTMLSelectElement).value).toBe('交互问题');
    fireEvent.change(conclusion, { target: { value: '' } });
    expect(screen.queryByRole('combobox', { name: 'QC 评估 问题类型' })).toBeNull();
});

it('reveals suggestion type, priority and complexity only after choosing a valid suggestion without a separate save', () => {
    const value = detail('suggestion', 'suggestion_evaluation');
    value.fieldRules = {
        'suggestionEvaluation.conclusion': { visible: true, readOnly: false, required: true },
        'suggestionEvaluation.suggestionType': { visible: false, readOnly: true, required: false },
        'suggestionEvaluation.priority': { visible: false, readOnly: true, required: false },
        'suggestionEvaluation.complexity': { visible: false, readOnly: true, required: false },
    };
    function Assessment() {
        const [draft, setDraft] = useState<FeedbackModuleData>({});
        return <FeedbackModulesPanel detail={value} draft={draft} options={options} onChange={(_, next) => setDraft(next)} />;
    }
    render(<Assessment />);
    const conclusion = screen.getByRole('combobox', { name: '建议评估 处理结论' });
    const fields = ['建议类型', '优先级', '复杂度'];
    for (const choice of ['', '无效建议', '无法判断']) {
        fireEvent.change(conclusion, { target: { value: choice } });
        for (const label of fields) expect(screen.queryByRole('combobox', { name: `建议评估 ${label}` })).toBeNull();
    }
    fireEvent.change(conclusion, { target: { value: '有效建议' } });
    for (const label of fields) expect(screen.getByRole('combobox', { name: `建议评估 ${label}` }).hasAttribute('disabled')).toBe(false);
    fireEvent.change(screen.getByRole('combobox', { name: '建议评估 建议类型' }), { target: { value: '交互优化' } });
    expect((screen.getByRole('combobox', { name: '建议评估 建议类型' }) as HTMLSelectElement).value).toBe('交互优化');
});
