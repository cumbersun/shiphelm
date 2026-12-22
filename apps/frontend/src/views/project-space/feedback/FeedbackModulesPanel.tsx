import { Fragment, type ReactNode } from 'react';
import { Input, Radio, Select } from '@gate/gate-ui';
import { RichTextEditor } from '@/components/RichTextEditor';
import { RichTextHtmlPreview } from '@/components/RichTextHtmlPreview';
import { RICH_TEXT_HTML_PREVIEW_CLASS } from '@/components/richTextHtml';
import { previewImageFromEvent } from '@/components/richTextImagePreview';
import { EmptyState } from '@/ui/EmptyState';
import { isRichTextBlank } from '@/utils/richTextBlank';
import { SectionHeaderTitle } from '@/ui/SectionHeaderTitle';
import { Tag } from '@/ui/Tag';
import type { FeedbackDetail } from '@/api/feedbackApi';
import { formatRequirementInfoReviewRichTextOriginalValue, REQUIREMENT_REVIEW_COMPLEXITIES, REQUIREMENT_REVIEW_COMPLEXITY_LABELS, REQUIREMENT_REVIEW_PRIORITIES } from '@/views/requirement-lifecycle/work-item-execution-v5/requirementInfoReviewModel';
import { feedbackModuleViews, type FeedbackModuleData, type FeedbackModuleKey, type FeedbackModuleView } from './feedbackModules';
import styles from './FeedbackDetail.module.css';

export type FeedbackFieldOptions = { suggestionTypes: string[]; issueTypes: string[]; reviewResults: string[] };
// PRD V3.2 §2.5: keep this single-select available before the dictionary loads.
export const FEEDBACK_SUGGESTION_TYPES = ['功能优化', '交互优化', '文案优化', '新增功能', '配置修改'];
const FEEDBACK_PRIORITY_LABELS = { P0: '紧急P0', P1: '高P1', P2: '中P2', P3: '低P3' };
// PRD V3.2 §1.5: issue type is always a single select, including while dictionaries load.
export const FEEDBACK_ISSUE_TYPES = ['功能缺失问题', '交互优化问题', '文案优化问题', '开发配置问题', '运维配置问题', '运营配置问题', '代码类问题', '代码类问题-未通知测试', '网络/卡顿问题', '风控/合规问题', '性能问题', '兼容性问题', '脚本类问题'];
type Field = { key: string; label: string; kind?: 'rich' | 'boolean' | 'radio' | 'reviewDescription'; options?: Array<string | { value: string; label: string }>; required?: boolean };
const SECTION_TITLES: Record<FeedbackModuleKey, string> = {
    suggestionEvaluation: '评估', issueEvaluation: '评估', issueProcessing: '问题处理', confirmation: '确认', review: '审核',
};

function readValue(data: FeedbackModuleData, path: string): unknown {
    return path.split('.').reduce<unknown>((value, key) => typeof value === 'object' && value !== null ? (value as Record<string, unknown>)[key] : undefined, data);
}

function setValue(data: FeedbackModuleData, path: string, value: unknown): FeedbackModuleData {
    const [key, child] = path.split('.');
    if (!child) return { ...data, [key]: value };
    const current = data[key];
    return { ...data, [key]: { ...(typeof current === 'object' && current !== null ? current as Record<string, unknown> : {}), [child]: value } };
}

function reviewDescriptionInputValue(value: unknown): string {
    if (typeof value !== 'string' || isRichTextBlank(value)) return '';
    // Read old rich-text drafts without rewriting their stored value until edited.
    return /<[a-z][^>]*>/i.test(value) ? formatRequirementInfoReviewRichTextOriginalValue(value).replace(/\n/g, ' ') : value;
}

function moduleFields(kind: FeedbackDetail['feedbackType'], module: FeedbackModuleKey, data: FeedbackModuleData, options: FeedbackFieldOptions, formal: boolean): Field[] {
    switch (module) {
        case 'suggestionEvaluation': {
            const hidden = data.conclusion !== '有效建议';
            return [
                { key: 'conclusion', label: '处理结论', options: ['有效建议', '无效建议', '无法判断'], required: true },
                ...(!hidden ? [
                    { key: 'suggestionType', label: '建议类型', options: options.suggestionTypes.length ? options.suggestionTypes : FEEDBACK_SUGGESTION_TYPES, required: true },
                    { key: 'priority', label: '优先级', options: REQUIREMENT_REVIEW_PRIORITIES.map((value) => ({ value, label: FEEDBACK_PRIORITY_LABELS[value] })), required: true },
                    { key: 'complexity', label: '复杂度', options: REQUIREMENT_REVIEW_COMPLEXITIES.map((value) => ({ value, label: REQUIREMENT_REVIEW_COMPLEXITY_LABELS[value] })), required: true },
                ] : []),
                { key: 'reply', label: '回复内容', kind: 'rich', required: ['无法判断', '无效建议'].includes(String(data.conclusion)) },
            ];
        }
        case 'issueEvaluation':
            return [
                { key: 'engineeringConclusion', label: formal ? '处理结论' : '产研评估结论', options: ['确认 Bug', '非 Bug', '无法判断'], required: true },
                ...(data.engineeringConclusion === '确认 Bug' ? [{ key: 'issueType', label: '问题类型', options: options.issueTypes.length ? options.issueTypes : FEEDBACK_ISSUE_TYPES, required: true }] : []),
                { key: 'comment', label: formal ? '产研反馈' : '补充意见', kind: 'rich', required: true },
            ];
        case 'issueProcessing':
            return [
                { key: 'hasFinancialLoss', label: '是否资损', kind: 'boolean', required: true },
                ...(data.hasFinancialLoss === true ? [{ key: 'financialLossAmount', label: '资损金额 ($)', required: true }] : []),
                { key: 'needsRetrospective', label: '是否复盘', kind: 'boolean' },
                ...(data.needsRetrospective === true ? [{ key: 'retrospectiveUrl', label: '复盘文档', required: true }] : []),
                { key: 'rootCause', label: '问题根因', kind: 'rich', required: true },
            ];
        case 'confirmation':
            return [
                { key: 'completed', label: 'TS确认结果是否完成', kind: 'boolean', required: true },
                { key: 'comment', label: 'TS反馈', kind: 'rich', required: kind === 'issue' },
            ];
        case 'review':
            return [
                ...(kind === 'suggestion' ? [['timeliness', '时效性'], ['accuracy', '准确性'], ['resolutionRate', '解决率']] : [['timeliness', '时效性'], ['analysis', '分析度'], ['accuracy', '准确性'], ['reasonableness', '合理性']]).flatMap(([key, label]): Field[] => {
                    const resultKey = kind === 'suggestion' ? key : `${key}.result`;
                    const needsDescription = ['持续提升', '修正回复'].includes(String(readValue(data, resultKey)));
                    return [
                        { key: resultKey, label, kind: kind === 'issue' ? 'radio' : undefined, options: key === 'accuracy' ? ['检查通过', '修正回复', '持续提升'] : ['检查通过', '持续提升'], required: true },
                        ...(needsDescription ? [{ key: kind === 'suggestion' ? `${key}Description` : `${key}.problemDescription`, label: `${label}问题描述`, kind: 'reviewDescription' as const, required: true }] : []),
                    ];
                }),
                ...(kind === 'issue' ? [{ key: 'productSuggestion', label: '产品建议', options: ['有', '无', '补充完善'], required: true }] : []),
            ];
    }
}

function FeedbackModuleSection({ detail, view, draft, options, disabled, onChange, renderAttachments, fieldErrors, associations }: {
    detail: FeedbackDetail; view: FeedbackModuleView; draft?: FeedbackModuleData;
    options: FeedbackFieldOptions; disabled?: boolean;
    onChange: (module: FeedbackModuleKey, data: FeedbackModuleData) => void;
    renderAttachments?: (view: FeedbackModuleView) => ReactNode;
    fieldErrors?: Record<string, string>;
    associations?: ReactNode;
}) {
    const data = view.source === 'draft' ? draft ?? view.data : view.data;
    const fields = moduleFields(detail.feedbackType, view.key, data, options, view.source === 'formal').filter((field) => {
        if (view.source !== 'formal' || field.required) return true;
        const value = readValue(data, field.key);
        return field.kind === 'rich' ? !isRichTextBlank(typeof value === 'string' ? value : '') : value !== undefined && value !== '';
    });
    return <section className={view.source === 'formal' ? styles.moduleResult : styles.moduleDraft} aria-label={`${view.title}${view.source === 'formal' ? '结果' : '当前填写'}`}>
        {view.source === 'formal' ? <div className={styles.moduleResultHeader}>
                <span className={styles.moduleResultTitle}>{detail.feedbackType === 'issue'
                    ? ({ issueEvaluation: '产研评估结果', issueProcessing: '问题处理结果', confirmation: '确认结论', review: '审核结论' } as Partial<Record<FeedbackModuleKey, string>>)[view.key]
                    : `${SECTION_TITLES[view.key]}结果`}</span>
                <Tag tone={view.valid ? 'success' : 'muted'} variant="status">{view.valid ? '已提交' : '已失效'}</Tag>
                <span className="text-[12px] text-[var(--color-text-text-secondary)]">{detail.participants.find((person) => person.userId === view.submittedBy)?.name || view.submittedBy} · {view.submittedAt ? new Date(view.submittedAt).toLocaleString() : ''}</span>
        </div> : null}
        <div className={styles.moduleBody} data-editable={view.source === 'draft'} data-suggestion-form={view.key === 'suggestionEvaluation' && view.source === 'draft'} data-review-form={view.key === 'review' && view.source === 'draft'}>
            {!fields.length ? <EmptyState variant="compact" /> : null}
            {fields.map((field) => {
                const locallyRestoredSuggestionField = view.key === 'suggestionEvaluation' && ['suggestionType', 'priority', 'complexity'].includes(field.key)
                    && detail.fieldRules['suggestionEvaluation.conclusion']?.readOnly === false;
                const locallyRestoredIssueField = view.key === 'issueEvaluation' && ['issueType', 'comment'].includes(field.key)
                    && detail.fieldRules['issueEvaluation.engineeringConclusion']?.readOnly === false;
                const editable = view.source === 'draft' && detail.stage !== 'closed' && !detail.isTerminated && !detail.isSuspended && (detail.fieldRules[`${view.key}.${field.key}`]?.readOnly === false || locallyRestoredSuggestionField || locallyRestoredIssueField);
                const value = readValue(data, field.key);
                const label = `${view.title} ${field.label}`;
                const update = (value: unknown) => onChange(view.key, setValue(data, field.key, value));
                const fieldOptions = field.options?.length ? field.options.map((item) => typeof item === 'string' ? { value: item, label: item } : item) : undefined;
                const obsoleteConclusion = view.key === 'suggestionEvaluation' && field.key === 'conclusion' && typeof value === 'string' && value !== '' && !fieldOptions?.some((item) => item.value === value);
                // Existing saved values remain readable while dictionaries change.
                if (fieldOptions && !obsoleteConclusion && typeof value === 'string' && value && !fieldOptions.some((item) => item.value === value)) fieldOptions.push({ value, label: value });
                return <Fragment key={field.key}>
                    {field.key === 'reply' ? associations : null}
                    <div className={styles.moduleField} data-rich={field.kind === 'rich' || field.kind === 'reviewDescription' && view.source === 'formal'} data-editable={editable} data-review-description={field.kind === 'reviewDescription'}>
                    <label className={styles.moduleLabel}>{editable && field.required ? <span className="text-[var(--color-text-text-error)]" aria-hidden>* </span> : null}{field.label}</label>
                    <div className={styles.moduleValue}>
                    {editable && obsoleteConclusion ? <div role="alert">原处理结论已停用，请重新选择。</div> : null}
                    {editable ? field.kind === 'rich'
                        ? <RichTextEditor value={typeof value === 'string' ? value : ''} disabled={disabled} onChange={update} minHeight={160} placeholder="请输入" />
                        : field.kind === 'reviewDescription' ? <Input classNames={{ input: styles.moduleInput }} aria-label={label} aria-required aria-invalid={Boolean(fieldErrors?.[`${view.key}.${field.key}`])} disabled={disabled} size="sm" value={reviewDescriptionInputValue(value)} onChange={(event) => update(event.currentTarget.value)} placeholder="请输入问题描述" />
                        : field.kind === 'radio' && fieldOptions ? <div role="radiogroup" aria-label={label}>
                            <Radio.Group value={typeof value === 'string' ? value : null} readOnly={disabled} onChange={update}>
                                <div className={styles.reviewChoices}>
                                    {fieldOptions.map((item) => <Radio key={item.value} value={item.value} label={item.label} disabled={disabled} size={16} textSize={13} />)}
                                </div>
                            </Radio.Group>
                        </div>
                        : field.kind === 'boolean' ? <Select aria-label={label} disabled={disabled} size="sm" h={28} radius={99} withinPortal zIndex={1300} onKeyDown={(event) => { if (event.key === 'Escape') event.preventDefault(); }} classNames={{ input: styles.moduleInput, option: styles.moduleOption }} value={typeof value === 'boolean' ? String(value) : null} data={[{ value: 'true', label: '是' }, { value: 'false', label: '否' }]} onChange={(value: string | null) => update(value === 'true' ? true : value === 'false' ? false : undefined)} />
                            : fieldOptions ? <Select aria-label={label} disabled={disabled} size="sm" h={28} radius={99} withinPortal zIndex={1300} onKeyDown={(event) => { if (event.key === 'Escape') event.preventDefault(); }} classNames={{ input: styles.moduleInput, option: styles.moduleOption }} value={typeof value === 'string' ? value : null} data={fieldOptions} onChange={(value: string | null) => update(value ?? '')} placeholder="请选择" />
                                : <Input classNames={{ input: styles.moduleInput }} aria-label={label} disabled={disabled} size="sm" value={typeof value === 'string' ? value : ''} onChange={(event) => update(event.currentTarget.value)} placeholder="请输入" />
                        : (field.kind === 'rich' || field.kind === 'reviewDescription' && typeof value === 'string' && /<[a-z][^>]*>/i.test(value)) && typeof value === 'string' && value ? <RichTextHtmlPreview html={value} className={RICH_TEXT_HTML_PREVIEW_CLASS} onClick={(event) => { previewImageFromEvent(event.target); }} />
                            : value === undefined || value === '' ? <EmptyState variant="compact" /> : <span className="whitespace-pre-wrap break-words text-[13px] text-[var(--color-text-text-primary)]">{typeof value === 'boolean' ? value ? '是' : '否' : fieldOptions?.find((item) => item.value === value)?.label ?? String(value)}</span>}
                    {view.source === 'draft' && fieldErrors?.[`${view.key}.${field.key}`] ? <span role="alert" className="text-xs text-[var(--color-text-text-error)]">{fieldErrors[`${view.key}.${field.key}`]}</span> : null}
                    </div>
                </div></Fragment>;
            })}
            {view.key === 'issueEvaluation' || view.key === 'issueProcessing' ? associations : null}
            {renderAttachments?.(view)}
        </div>
    </section>;
}

/** Shares section primitives while each ticket type keeps its own module composition. */
export function FeedbackModulesPanel({ detail, draft, options, disabled, onChange, renderAttachments, fieldErrors, associations, viewStage }: {
    viewStage?: FeedbackDetail['stage'];
    detail: FeedbackDetail; draft?: FeedbackModuleData; options: FeedbackFieldOptions; disabled?: boolean;
    onChange: (module: FeedbackModuleKey, data: FeedbackModuleData) => void;
    renderAttachments?: (view: FeedbackModuleView) => ReactNode;
    fieldErrors?: Record<string, string>;
    associations?: ReactNode;
}) {
    const views = feedbackModuleViews(detail, viewStage);
    if (viewStage) detail = { ...detail, fieldRules: {} };
    // Legacy processing snapshots remain readable within the evaluation section.
    const groupKey = (key: FeedbackModuleKey): FeedbackModuleKey => key === 'issueProcessing' ? 'issueEvaluation' : key;
    const keys = [...new Set(views.map((view) => groupKey(view.key)))];
    const evaluationKey = detail.feedbackType === 'suggestion' ? 'suggestionEvaluation' : 'issueEvaluation';
    const associationKey = keys.includes(evaluationKey) ? evaluationKey : keys[0];
    const inlineAssociationView = views.find((view) => view.source === 'draft' && ['suggestionEvaluation', 'issueEvaluation', 'issueProcessing'].includes(view.key));
    return <div className="flex min-w-0 flex-col gap-6">
        {keys.map((key) => <section key={key} className={styles.section} aria-label={`${SECTION_TITLES[key]}模块`}>
            <SectionHeaderTitle title={SECTION_TITLES[key]} />
            {views.filter((view) => groupKey(view.key) === key).map((view) => <FeedbackModuleSection key={`${view.key}:${view.source}:${view.submissionId ?? detail.nodeAttempt}`} detail={detail} view={view} draft={draft} options={options} disabled={disabled} onChange={onChange} renderAttachments={renderAttachments} fieldErrors={fieldErrors} associations={view === inlineAssociationView ? associations : undefined} />)}
            {key === associationKey && !inlineAssociationView ? associations : null}
        </section>)}
    </div>;
}
