import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Plus, Trash2 } from 'lucide-react';
import { Button, Input, MultiSelect, Select, Textarea } from '@gate/gate-ui';
import { Tag } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import type { CaseData, CaseFieldDefItem, CaseLifecycle, CaseStep, CaseTagItem } from '@/api/testCase';
import { isCaseComplete } from './caseDraft';

/**
 * RightDrawer「编辑」tab：选中用例节点的属性表单。
 * 标题/前置/步骤表格（行内增删改，保持 sid）/等级/对象/类型/自定义字段（按 field-defs
 * 渲染 text/select/multi/date，必填星标，disabled 置灰）/标签（已有标签选择 + 自由输入）。
 * 所有改动经 onChange 写入草稿 ops（autosave 负责推送）。
 */

export interface CaseEditSelection {
    key: string;
    isTemp: boolean;
    data: CaseData;
    displayNo: number;
    lifecycle: CaseLifecycle;
    baseVersion?: number;
}

interface CaseEditPanelProps {
    selection: CaseEditSelection | null;
    fieldDefs: CaseFieldDefItem[];
    tagOptions: CaseTagItem[];
    onChange: (selection: CaseEditSelection, data: CaseData) => void;
    /** 当前选中用例是否有未提交的草稿 op（控制「放弃本条草稿」入口显隐）。 */
    hasDraftOp?: boolean;
    /** 放弃本条草稿：仅回退该用例的 ops 项。 */
    onDiscardDraft?: (selection: CaseEditSelection) => void;
}

const LEVEL_OPTIONS = ['P0', 'P1', 'P2', 'P3'];
/** 多选自定义字段的取值连接符（与后端 casefield/casehash 归一口径一致）。 */
const MULTI_VALUE_SEPARATOR = '\u001f';

let stepSeq = 0;
function newStepSid(): string {
    stepSeq += 1;
    return `s${Date.now().toString(36)}${stepSeq.toString(36)}`;
}

function FieldLabel({ label, required }: { label: string; required?: boolean }) {
    return (
        <div className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
            {required ? <span className="text-[var(--color-function-error,var(--app-danger))]">* </span> : null}
            {label}
        </div>
    );
}

function CustomFieldControl({ def, value, onValueChange }: { def: CaseFieldDefItem; value: string; onValueChange: (value: string) => void }) {
    const { t } = useTranslation();
    if (def.field_type === 'select') {
        const data = [...def.options];
        if (value && !data.includes(value)) data.push(value);
        return (
            <Select
                size="xs"
                data={data.map((option) => ({ value: option, label: option }))}
                value={value || null}
                onChange={(next: string | null) => onValueChange(next ?? '')}
                disabled={def.disabled}
                placeholder={def.fill_guide || undefined}
                className="w-full"
            />
        );
    }
    if (def.field_type === 'multi') {
        const selected = value ? value.split(MULTI_VALUE_SEPARATOR) : [];
        const data = Array.from(new Set([...def.options, ...selected]));
        return (
            <MultiSelect
                size="xs"
                data={data.map((option) => ({ value: option, label: option }))}
                value={selected}
                onChange={(next: string[]) => onValueChange(next.join(MULTI_VALUE_SEPARATOR))}
                disabled={def.disabled}
                className="w-full"
            />
        );
    }
    return (
        <Input
            size="xs"
            value={value}
            onChange={(event) => onValueChange(event.currentTarget.value)}
            disabled={def.disabled}
            placeholder={def.field_type === 'date' ? t('caseManagement.editPanel.datePlaceholder') : def.fill_guide || undefined}
            className="w-full"
        />
    );
}

export function CaseEditPanel({ selection, fieldDefs, tagOptions, onChange, hasDraftOp, onDiscardDraft }: CaseEditPanelProps) {
    const { t } = useTranslation();
    const [tagInput, setTagInput] = useState('');

    if (!selection) {
        return (
            <div className="flex h-full items-center justify-center">
                <EmptyState label={t('caseManagement.editPanel.noSelection')} />
            </div>
        );
    }

    const data = selection.data;
    // 与服务端判 DRAFT 同规则实时算：缺步骤 / 预期 / 必填字段时提示，否则保存后是草稿、列表用例数不计
    const draftByRule = !isCaseComplete(data, fieldDefs);
    const patch = (partial: Partial<CaseData>) => onChange(selection, { ...data, ...partial });

    const patchStep = (index: number, partial: Partial<CaseStep>) => {
        const steps = data.steps.map((step, i) => (i === index ? { ...step, ...partial } : step));
        patch({ steps });
    };
    const removeStep = (index: number) => patch({ steps: data.steps.filter((_, i) => i !== index) });
    const addStep = () => patch({ steps: [...data.steps, { sid: newStepSid(), step: '', expected: '' }] });

    const addTag = (tag: string) => {
        const normalized = tag.trim();
        if (!normalized || data.tags.includes(normalized)) return;
        patch({ tags: [...data.tags, normalized] });
    };
    const removeTag = (tag: string) => patch({ tags: data.tags.filter((item) => item !== tag) });

    const levelData = [...LEVEL_OPTIONS];
    if (data.level && !levelData.includes(data.level)) levelData.push(data.level);
    const knownKeys = new Set(fieldDefs.map((def) => def.field_key));
    const extraCustomKeys = Object.keys(data.custom_fields ?? {}).filter((key) => !knownKeys.has(key));
    const tagSelectData = tagOptions
        .filter((tag) => tag.status === 'ACTIVE' && !data.tags.includes(tag.name))
        .map((tag) => ({ value: tag.name, label: tag.name }));

    return (
        <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-5 py-4">
            {draftByRule ? (
                <div className="rounded-[6px] bg-[var(--color-bg-secondary,rgba(0,0,0,0.04))] px-3 py-2 text-[12px] leading-[1.6] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                    {t('caseManagement.editPanel.draftHint')}
                </div>
            ) : null}
            {selection.isTemp || (hasDraftOp && onDiscardDraft) ? (
                <div className="flex items-center justify-between gap-2">
                    <span className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                        {selection.isTemp ? t('caseManagement.editPanel.tempCaseHint') : ''}
                    </span>
                    {hasDraftOp && onDiscardDraft ? (
                        <button
                            type="button"
                            className="inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-full border-0 bg-transparent px-2 py-0.5 text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))] hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.05))] hover:text-[var(--color-function-error,var(--app-danger))]"
                            onClick={() => onDiscardDraft(selection)}
                        >
                            <Trash2 size={12} aria-hidden />
                            {t('caseManagement.editPanel.discardOne')}
                        </button>
                    ) : null}
                </div>
            ) : null}
            <div className="flex flex-col gap-1">
                <FieldLabel label={t('caseManagement.mindmap.fieldTitle')} required />
                <Input
                    size="xs"
                    value={data.title}
                    maxLength={256}
                    onChange={(event) => patch({ title: event.currentTarget.value })}
                    className="w-full"
                />
            </div>
            <div className="flex flex-col gap-1">
                <FieldLabel label={t('caseManagement.mindmap.fieldPrecondition')} />
                <Textarea
                    value={data.precondition}
                    autosize
                    minRows={2}
                    maxRows={6}
                    onChange={(event) => patch({ precondition: event.currentTarget.value })}
                    className="w-full"
                />
            </div>
            <div className="flex flex-col gap-1">
                <FieldLabel label={t('caseManagement.mindmap.fieldSteps')} />
                {data.steps.length === 0 ? (
                    <EmptyState variant="compact" label={t('caseManagement.mindmap.emptySteps')} />
                ) : (
                    <div className="overflow-x-auto rounded-[8px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))]">
                        <table className="w-full border-collapse text-[13px]">
                            <thead>
                                <tr className="text-left text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                    <th className="w-8 px-2 py-2 font-normal">#</th>
                                    <th className="px-2 py-2 font-normal">{t('caseManagement.mindmap.fieldStep')}</th>
                                    <th className="px-2 py-2 font-normal">{t('caseManagement.mindmap.fieldExpected')}</th>
                                    <th className="w-9 px-2 py-2 font-normal" aria-label={t('caseManagement.list.colActions')} />
                                </tr>
                            </thead>
                            <tbody>
                                {data.steps.map((step, index) => (
                                    <tr key={step.sid || index} className="border-0 border-t border-solid border-[var(--color-line-divider-strong,var(--app-border))] align-top">
                                        <td className="px-2 py-2 text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{index + 1}</td>
                                        <td className="px-1 py-1">
                                            <Textarea
                                                value={step.step}
                                                autosize
                                                minRows={1}
                                                maxRows={4}
                                                onChange={(event) => patchStep(index, { step: event.currentTarget.value })}
                                                className="w-full"
                                            />
                                        </td>
                                        <td className="px-1 py-1">
                                            <Textarea
                                                value={step.expected}
                                                autosize
                                                minRows={1}
                                                maxRows={4}
                                                onChange={(event) => patchStep(index, { expected: event.currentTarget.value })}
                                                className="w-full"
                                            />
                                        </td>
                                        <td className="px-1 py-2">
                                            <button
                                                type="button"
                                                aria-label={t('caseManagement.editPanel.removeStep')}
                                                className="flex size-[24px] cursor-pointer items-center justify-center rounded-[6px] border-0 bg-transparent p-0 text-[var(--color-text-text-tertiary,var(--app-text-muted))] hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.05))] hover:text-[var(--color-function-error,var(--app-danger))]"
                                                onClick={() => removeStep(index)}
                                            >
                                                <Trash2 size={13} aria-hidden />
                                            </button>
                                        </td>
                                    </tr>
                                ))}
                            </tbody>
                        </table>
                    </div>
                )}
                <div>
                    <Button type="secondary" size="xs" h={26} px={10} radius={99} onClick={addStep}>
                        <span className="inline-flex items-center gap-1"><Plus size={12} aria-hidden />{t('caseManagement.editPanel.addStep')}</span>
                    </Button>
                </div>
            </div>
            <div className="grid grid-cols-2 gap-3">
                <div className="flex flex-col gap-1">
                    <FieldLabel label={t('caseManagement.mindmap.fieldLevel')} />
                    <Select
                        size="xs"
                        data={levelData.map((level) => ({ value: level, label: level }))}
                        value={data.level || null}
                        onChange={(next: string | null) => patch({ level: next ?? '' })}
                        placeholder={t('caseManagement.editPanel.levelPlaceholder')}
                        className="w-full"
                    />
                </div>
                <div className="flex flex-col gap-1">
                    <FieldLabel label={t('caseManagement.mindmap.fieldTestObject')} />
                    <Input
                        size="xs"
                        value={data.test_object}
                        onChange={(event) => patch({ test_object: event.currentTarget.value })}
                        className="w-full"
                    />
                </div>
                <div className="flex flex-col gap-1">
                    <FieldLabel label={t('caseManagement.mindmap.fieldTestType')} />
                    <Input
                        size="xs"
                        value={data.test_type}
                        onChange={(event) => patch({ test_type: event.currentTarget.value })}
                        className="w-full"
                    />
                </div>
            </div>
            <div className="flex flex-col gap-2">
                <FieldLabel label={t('caseManagement.mindmap.fieldCustomFields')} />
                {fieldDefs.length === 0 && extraCustomKeys.length === 0 ? (
                    <span className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{t('caseManagement.common.none')}</span>
                ) : (
                    <div className="flex flex-col gap-2">
                        {fieldDefs.map((def) => (
                            <div key={def.id} className="flex flex-col gap-1">
                                <div className="flex items-center gap-2">
                                    <FieldLabel label={def.field_key} required={def.required} />
                                    {def.disabled ? (
                                        <span className="text-[11px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                            {t('caseManagement.editPanel.customFieldDisabled')}
                                        </span>
                                    ) : null}
                                </div>
                                <CustomFieldControl
                                    def={def}
                                    value={data.custom_fields?.[def.field_key] ?? ''}
                                    onValueChange={(value) => {
                                        const customFields = { ...data.custom_fields };
                                        if (value) customFields[def.field_key] = value;
                                        else delete customFields[def.field_key];
                                        patch({ custom_fields: customFields });
                                    }}
                                />
                            </div>
                        ))}
                        {extraCustomKeys.map((key) => (
                            <div key={key} className="flex flex-col gap-1">
                                <FieldLabel label={key} />
                                <Input
                                    size="xs"
                                    value={data.custom_fields?.[key] ?? ''}
                                    onChange={(event) => {
                                        const customFields = { ...data.custom_fields, [key]: event.currentTarget.value };
                                        patch({ custom_fields: customFields });
                                    }}
                                    className="w-full"
                                />
                            </div>
                        ))}
                    </div>
                )}
            </div>
            <div className="flex flex-col gap-2">
                <FieldLabel label={t('caseManagement.mindmap.fieldTags')} />
                {data.tags.length > 0 ? (
                    <div className="flex flex-wrap gap-1">
                        {data.tags.map((tag) => (
                            <span key={tag} className="inline-flex items-center gap-1">
                                <Tag variant="category" tone="slate">
                                    <span className="inline-flex items-center gap-1">
                                        {tag}
                                        <button
                                            type="button"
                                            aria-label={`${t('caseManagement.editPanel.removeTag')} ${tag}`}
                                            className="flex size-[12px] cursor-pointer items-center justify-center border-0 bg-transparent p-0 text-current opacity-70 hover:opacity-100"
                                            onClick={() => removeTag(tag)}
                                        >
                                            ×
                                        </button>
                                    </span>
                                </Tag>
                            </span>
                        ))}
                    </div>
                ) : null}
                {tagSelectData.length > 0 ? (
                    <Select
                        size="xs"
                        data={tagSelectData}
                        value={null}
                        searchable
                        onChange={(next: string | null) => {
                            if (next) addTag(next);
                        }}
                        placeholder={t('caseManagement.editPanel.tagSelectPlaceholder')}
                        className="w-full"
                    />
                ) : null}
                <Input
                    size="xs"
                    value={tagInput}
                    onChange={(event) => setTagInput(event.currentTarget.value)}
                    onKeyDown={(event) => {
                        if (event.key === 'Enter' && !event.nativeEvent.isComposing) {
                            event.preventDefault();
                            addTag(tagInput);
                            setTagInput('');
                        }
                    }}
                    placeholder={t('caseManagement.editPanel.tagsPlaceholder')}
                    className="w-full"
                />
            </div>
        </div>
    );
}
