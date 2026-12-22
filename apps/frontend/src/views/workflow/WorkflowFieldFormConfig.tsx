import { useState } from 'react';
import { Button, Input, Select, MultiSelect, Switch, Textarea } from '@gate/gate-ui';
import { EmptyState } from '@/ui/EmptyState';
import { Dialog } from '@/ui/Dialog';
import { Tag } from '@/ui/Tag';
import { useWorkflowFormFieldsQuery } from './workflowApi';
import type { WorkflowBusinessAction, WorkflowFormField, WorkflowFormTargetType, WorkflowNode, WorkflowOutputDeclaration, WorkflowOutputSchema, WorkflowStepGate } from './workflowTypes';
import { BUSINESS_ACTION_LABELS, SCENARIO_CATALOG, createScenarioForm, getScenarioVersion, upgradeScenarioForm, validateScenarioForm } from './workflowScenario';
import { workflowFieldAISuggestionsEnabled } from './workflowFormAISuggestions';
import { getWorkflowOutputs, validateWorkflowStepGate } from './workflowOutputs';
import './workflowFieldForm.css';

type PreviewValue = string | boolean | string[];

const FIELD_TYPE_LABELS: Record<WorkflowFormField['type'], string> = {
    TEXT: '单行文本',
    TEXTAREA: '多行文本',
    SINGLE_SELECT: '单选',
    MULTI_SELECT: '多选',
    NUMBER: '数值',
    DATE: '日期',
    BOOLEAN: '是 / 否',
};

const FORM_ACTION_LABELS: Record<WorkflowBusinessAction, string> = {
    ...BUSINESS_ACTION_LABELS,
    CONFIRM_OUTPUTS: '确认表单并继续',
};

const FORM_TYPE_OPTIONS = [
    { value: 'ENTITY_FIELDS', label: '业务字段表单' },
    { value: 'ABEE_COLLABORATION', label: '角色协同确认' },
];
type SelectableFormType = 'ENTITY_FIELDS' | 'ABEE_COLLABORATION';

function exampleValue(field: WorkflowFormField, suggestion = false): PreviewValue {
    if (field.type === 'MULTI_SELECT') return field.options?.length ? [field.options[suggestion ? Math.min(1, field.options.length - 1) : 0]] : field.optionsSource ? ['example_id'] : [];
    if (field.optionsSource) return 'example_id';
    if (field.type === 'BOOLEAN') return suggestion;
    if (field.type === 'NUMBER') return suggestion ? '3' : '2';
    if (field.type === 'DATE') return suggestion ? '2026-10-02' : '2026-10-01';
    if (field.options?.length) return field.options[suggestion ? Math.min(1, field.options.length - 1) : 0];
    return suggestion ? `建议的${field.label}（示例）` : `${field.label}预填内容（示例）`;
}

// 配置期交互预览只维护本地草稿，不产生业务写请求。
function FieldFormPreview({ schema }: { schema: WorkflowOutputSchema }) {
    const [values, setValues] = useState<Record<string, PreviewValue>>({});
    const [submitted, setSubmitted] = useState(false);
    const [error, setError] = useState('');
    const change = (key: string, value: PreviewValue) => {
        setValues((current) => ({ ...current, [key]: value }));
        setSubmitted(false);
        setError('');
    };
    return <section className="workflow-field-preview" aria-label="字段表单预览">
        <h3>{schema.title || '字段表单'}</h3>
        <p>{schema.description}</p>
        <p className="workflow-form-hint">示例预览 · 未运行 Skill，不会修改真实数据。接入执行链路后，确认提交才会写回。</p>
        {schema.fields.map((storedField) => {
            const field = storedField.label === '需求实际提出人' && storedField.key === 'actual_proposer' ? { ...storedField, label: '需求提出人' } : storedField;
            const value = values[field.key] ?? exampleValue(field);
            const suggestion = exampleValue(field, true);
            return <div className="workflow-preview-field" key={field.key}>
                <div className="workflow-field"><span>{field.required ? '* ' : ''}{field.label}</span>
                    {field.type === 'BOOLEAN' ? <Select aria-label={`预览 ${field.label}`} value={String(value)} data={[{ value: 'true', label: '是' }, { value: 'false', label: '否' }]} allowDeselect={false} onChange={(next: string | null) => change(field.key, next === 'true')} />
                        : field.type === 'MULTI_SELECT' ? <MultiSelect aria-label={`预览 ${field.label}`} value={Array.isArray(value) ? value : []} data={field.optionsSource ? [{ value: 'example_id', label: `${field.label}示例选项` }] : (field.options ?? []).map(value => ({ value, label: field.optionLabels?.[value] ?? value }))} onChange={(next: string[]) => {
                            const exclusive = field.exclusiveOption;
                            const previous = Array.isArray(value) ? value : [];
                            change(field.key, exclusive && next.includes(exclusive) && next.length > 1 ? previous.includes(exclusive) ? next.filter(item => item !== exclusive) : [exclusive] : next);
                        }} />
                        : field.type === 'SINGLE_SELECT' ? <Select aria-label={`预览 ${field.label}`} value={String(value)} data={(field.optionsSource ? ['example_id'] : field.options ?? []).map(value => ({ value, label: field.optionsSource ? `${field.label}示例选项` : field.optionLabels?.[value] ?? value }))} allowDeselect={false} onChange={(next: string | null) => change(field.key, next || '')} />
                            : field.type === 'TEXTAREA' ? <Textarea aria-label={`预览 ${field.label}`} value={String(value)} onChange={(event) => change(field.key, event.currentTarget.value)} />
                                : <Input aria-label={`预览 ${field.label}`} htmlType={field.type === 'NUMBER' ? 'number' : field.type === 'DATE' ? 'date' : 'text'} value={String(value)} onChange={(event) => change(field.key, event.currentTarget.value)} />}
                </div>
                {field.optionsSource ? <small>动态目录：{field.optionsSource} · 预览使用示例选项，真实目录在执行时加载</small> : null}
                {workflowFieldAISuggestionsEnabled(schema, field) ? <div className="workflow-field-suggestion">
                    <div><strong>AI 建议（示例）</strong><div>{typeof suggestion === 'boolean' ? suggestion ? '是' : '否' : Array.isArray(suggestion) ? suggestion.map(value => field.optionLabels?.[value] ?? value).join('、') : field.optionLabels?.[suggestion] ?? suggestion}</div><small>示例理由：结合当前对象上下文补充此字段，实际建议由 Skill 生成。</small></div>
                    <Button type="secondary" size="xxs" onClick={() => change(field.key, suggestion)}>采纳建议</Button>
                </div> : null}
            </div>;
        })}
        {schema.fields.length === 0 ? <EmptyState label="暂无配置字段" /> : null}
        <Button type="primary" disabled={!schema.fields.length} onClick={() => {
            if (schema.fields.some((field) => field.required && String(values[field.key] ?? exampleValue(field)).trim() === '')) {
                setError('请填写必填字段'); return;
            }
            setSubmitted(true); setError('');
        }}>模拟确认提交</Button>
        {error ? <p role="alert">{error}</p> : null}
        {submitted ? <p role="status">预览提交成功，未修改任何业务数据。</p> : null}
    </section>;
}

function FieldFormEditor({ schema, onChange }: { schema: WorkflowOutputSchema; onChange: (patch: Partial<WorkflowOutputSchema>) => void }) {
    const catalog = useWorkflowFormFieldsQuery();
    const [pendingTarget, setPendingTarget] = useState<WorkflowFormTargetType | null>(null);
    const [pendingFormType, setPendingFormType] = useState<SelectableFormType | null>(null);
    const [formTypeDropdownOpen, setFormTypeDropdownOpen] = useState(false);
    const [pendingScenarioVersion, setPendingScenarioVersion] = useState<number | null>(null);
    const [versionDropdownOpen, setVersionDropdownOpen] = useState(false);
    const [fieldDropdownOpen, setFieldDropdownOpen] = useState(false);
    const isScenario = schema.mode === 'SCENARIO_FIELDS';
    const scenarioCatalog = isScenario && schema.profile ? SCENARIO_CATALOG[schema.profile] : undefined;
    const scenarioVersionNumber = schema.profileVersion ?? scenarioCatalog?.legacyVersion;
    const scenarioVersion = isScenario && schema.profile ? getScenarioVersion(schema.profile, schema.profileVersion) : undefined;
    const scenarioProfile = scenarioVersion?.schema;
    const requiredFieldKeys = new Set(scenarioVersion?.requiredFieldKeys ?? []);
    const versions = Object.keys(scenarioCatalog?.versions ?? {}).map(Number).sort((a, b) => a - b);
    const versionOptions = versions.map((version) => ({ value: String(version), label: `v${version}`, disabled: version < (scenarioVersionNumber ?? 0) }));
    if (scenarioVersionNumber !== undefined && !versions.includes(scenarioVersionNumber)) versionOptions.push({ value: String(scenarioVersionNumber), label: `v${scenarioVersionNumber}（不可用）`, disabled: true });
    const formType = isScenario ? schema.profile ?? null : 'ENTITY_FIELDS';
    const formTypeOptions = schema.profile === 'ABEE_BASIC_INFO' && scenarioCatalog
        ? [...FORM_TYPE_OPTIONS, { value: 'ABEE_BASIC_INFO', label: '需求基本信息（场景）', disabled: true }]
        : FORM_TYPE_OPTIONS;
    const definitions = isScenario ? scenarioProfile?.fields ?? [] : catalog.data?.find((item) => item.value === schema.targetType)?.fields || [];
    const available = definitions.filter((field) => !schema.fields.some((selected) => selected.key === field.key));
    const applyFormType = (next: SelectableFormType) => {
        setPendingFormType(null);
        setPendingTarget(null);
        setPendingScenarioVersion(null);
        if (next === 'ENTITY_FIELDS') {
            onChange({ mode: 'ENTITY_FIELDS', profile: undefined, profileVersion: undefined, targetType: 'REQUIREMENT', submitMode: 'USER_CONFIRM', aiSuggestions: undefined, fields: [] });
            return;
        }
        onChange(createScenarioForm('ABEE_COLLABORATION'));
    };
    const move = (index: number, delta: number) => {
        const fields = [...schema.fields];
        [fields[index], fields[index + delta]] = [fields[index + delta], fields[index]];
        onChange({ fields });
    };
    return <section className="workflow-output-form-config" aria-label="字段表单配置">
        <div className="workflow-field"><span>表单类型</span><Select aria-label="表单类型" value={formType} allowDeselect={false} data={formTypeOptions} dropdownOpened={formTypeDropdownOpen} onDropdownOpen={() => setFormTypeDropdownOpen(true)} onDropdownClose={() => setFormTypeDropdownOpen(false)} onChange={(value: string | null) => {
            setFormTypeDropdownOpen(false);
            if ((value !== 'ENTITY_FIELDS' && value !== 'ABEE_COLLABORATION') || value === formType) return;
            setPendingTarget(null);
            setPendingScenarioVersion(null);
            if (schema.fields.length) setPendingFormType(value);
            else applyFormType(value);
        }} /></div>
        {pendingFormType ? <div className="workflow-form-target-confirm" role="alert">
            <p>切换为{FORM_TYPE_OPTIONS.find((item) => item.value === pendingFormType)?.label}将替换当前 {schema.fields.length} 个字段，并应用对应表单配置。保存配置后才更新节点。</p>
            <div className="workflow-form-actions">
                <Button type="secondary" size="xxs" onClick={() => setPendingFormType(null)}>取消切换</Button>
                <Button type="primary" size="xxs" onClick={() => applyFormType(pendingFormType)}>切换并替换字段</Button>
            </div>
        </div> : null}
        {isScenario ? <>
            <div className="workflow-field"><span>场景版本</span><Select aria-label="场景版本" value={scenarioVersionNumber === undefined ? null : String(scenarioVersionNumber)} allowDeselect={false} data={versionOptions} disabled={!scenarioVersion || versions.filter((version) => version >= (scenarioVersionNumber ?? 0)).length < 2} dropdownOpened={versionDropdownOpen} onDropdownOpen={() => setVersionDropdownOpen(true)} onDropdownClose={() => setVersionDropdownOpen(false)} onChange={(value: string | null) => {
                setVersionDropdownOpen(false);
                const next = Number(value);
                if (!schema.profile || !value || next <= (scenarioVersionNumber ?? 0) || !getScenarioVersion(schema.profile, next)) return;
                setPendingTarget(null);
                setPendingFormType(null);
                setPendingScenarioVersion(next);
            }} /></div>
            {!scenarioVersion ? <p role="alert">当前场景版本不可用，请检查场景字段目录。原配置已保留。</p> : <p className="workflow-form-hint">{schema.profileVersion === undefined ? `历史配置按 v${scenarioVersionNumber} 读取，不会自动升级。` : `当前使用 v${scenarioVersionNumber} 字段目录。`}新字段在新版本目录中登记，选择版本并确认升级后可添加。</p>}
            {pendingScenarioVersion !== null ? <div className="workflow-form-target-confirm" role="alert">
                <p>升级到 v{pendingScenarioVersion} 将更新字段定义，保留该版本仍支持的已选字段、顺序和 AI 设置，并补齐新增必需字段。其他字段可从目录添加；保存配置后才更新节点。</p>
                <div className="workflow-form-actions">
                    <Button type="secondary" size="xxs" onClick={() => setPendingScenarioVersion(null)}>取消升级</Button>
                    <Button type="primary" size="xxs" onClick={() => {
                        onChange(upgradeScenarioForm(schema, pendingScenarioVersion));
                        setPendingScenarioVersion(null);
                    }}>升级版本</Button>
                </div>
            </div> : null}
        </> : null}
        <p className="workflow-form-hint">{schema.profile === 'ABEE_COLLABORATION' && isScenario ? '角色协同确认按所选版本配置字段，可调整顺序和 AI 建议。此处仅配置和预览，不会提交协同确认。' : '选择已有业务字段并调整顺序。当前支持配置和示例预览。'}</p>
        <label className="workflow-field"><span>表单标题</span><Input aria-label="表单标题" value={schema.title} onChange={(event) => onChange({ title: event.currentTarget.value })} /></label>
        <label className="workflow-field"><span>表单说明</span><Textarea aria-label="表单说明" value={schema.description || ''} onChange={(event) => onChange({ description: event.currentTarget.value })} /></label>
        <label className="workflow-field"><span>修改对象</span><Select aria-label="修改对象" value={schema.targetType} data={isScenario ? [{ value: 'REQUIREMENT', label: '需求' }] : catalog.data?.map(({ value, label }) => ({ value, label })) || []} disabled={isScenario || catalog.isPending || catalog.isError} allowDeselect={false} onChange={(value: string | null) => {
            const target = catalog.data?.find((item) => item.value === value);
            if (!target || target.value === schema.targetType) return;
            setPendingFormType(null);
            setPendingScenarioVersion(null);
            if (schema.fields.length) setPendingTarget(target.value);
            else onChange({ targetType: target.value, fields: [] });
        }} /></label>
        <p className="workflow-form-hint">{isScenario ? '场景表单固定为需求对象，必需字段必须保留，其余字段可从所选版本目录添加。' : '切换对象将清空已选字段，需要重新选择。'}</p>
        {pendingTarget ? <div className="workflow-form-target-confirm" role="alert">
            <p>切换为{catalog.data?.find((item) => item.value === pendingTarget)?.label}将清空当前 {schema.fields.length} 个字段。</p>
            <div className="workflow-form-actions">
                <Button type="secondary" size="xxs" onClick={() => setPendingTarget(null)}>取消切换</Button>
                <Button type="primary" size="xxs" onClick={() => { onChange({ targetType: pendingTarget, fields: [] }); setPendingTarget(null); }}>切换并清空字段</Button>
            </div>
        </div> : null}
        {!isScenario && catalog.isPending ? <p role="status">正在加载字段目录…</p> : null}
        {!isScenario && catalog.isError ? <div role="alert">字段目录加载失败<Button type="text" onClick={() => void catalog.refetch()}>重试</Button></div> : null}
        <p className="workflow-form-hint">按字段开启 AI 建议，开启的字段在预览中展示模拟建议；采纳只修改草稿，真实 Agent 暂未接入。</p>
        <div className="workflow-field"><span>{isScenario ? '添加场景字段' : '添加已有字段'}</span><Select aria-label={isScenario ? '添加场景字段' : '添加已有字段'} value={null} placeholder={isScenario && !available.length ? '当前版本暂无可添加字段' : '选择要配置的字段'} disabled={!available.length || (!isScenario && (catalog.isError || catalog.isPending)) || schema.fields.length >= 30} data={available.map((field) => ({ value: field.key, label: field.label }))} dropdownOpened={fieldDropdownOpen} onDropdownOpen={() => setFieldDropdownOpen(true)} onDropdownClose={() => setFieldDropdownOpen(false)} onChange={(key: string | null) => {
            setFieldDropdownOpen(false);
            const field = available.find((item) => item.key === key);
            if (field) onChange({ fields: [...schema.fields, { ...structuredClone(field), aiSuggestions: isScenario && scenarioProfile ? workflowFieldAISuggestionsEnabled(scenarioProfile, field) : false }] });
        }} /></div>
        <div className="workflow-output-form-fields">
            {schema.fields.map((field, index) => <article className="workflow-form-field-card" key={field.key}>
                <div className="workflow-form-field-header">
                    <strong className="workflow-form-field-title">{field.key === 'actual_proposer' && field.label === '需求实际提出人' ? '需求提出人' : field.label}{field.required ? <span className="workflow-form-field-required">必填</span> : null}</strong>
                    <label className="workflow-form-field-ai"><span>AI 建议</span><Switch role="switch" aria-label={`AI 建议：${field.label}`} checked={workflowFieldAISuggestionsEnabled(schema, field)} disabled={field.aiReview === false} onChange={(event) => onChange({ fields: schema.fields.map((item, i) => i === index ? { ...item, aiSuggestions: event.currentTarget.checked } : item) })} /></label>
                </div>
                <div className="workflow-form-field-footer">
                    <small className="workflow-form-field-meta">{FIELD_TYPE_LABELS[field.type]}{field.aiReview === false ? ' · 人工填写' : ''}{field.exclusiveOption ? ' · 无需通知与其他选项互斥' : ''}</small>
                    <div className="workflow-form-actions">
                        <Button type="text" size="xxs" aria-label={`上移 ${field.label}`} disabled={index === 0} onClick={() => move(index, -1)}>上移</Button>
                        <Button type="text" size="xxs" aria-label={`下移 ${field.label}`} disabled={index === schema.fields.length - 1} onClick={() => move(index, 1)}>下移</Button>
                        <Button type="text" size="xxs" aria-label={`删除字段 ${field.label}`} disabled={isScenario && (!scenarioVersion || requiredFieldKeys.has(field.key))} onClick={() => onChange({ fields: schema.fields.filter((_, i) => i !== index) })}>删除字段</Button>
                    </div>
                </div>
            </article>)}
        </div>
    </section>;
}

// 弹窗草稿独立于节点配置；只有保存才向编辑器提交一次完整补丁。
export function WorkflowFieldFormConfig({ schema, onChange, node, onNodeChange }: {
    schema: WorkflowOutputSchema;
    onChange: (patch: Partial<WorkflowOutputSchema>) => void;
    node?: WorkflowNode;
    onNodeChange?: (patch: Partial<WorkflowNode>) => void;
}) {
    const catalog = useWorkflowFormFieldsQuery();
    const [draft, setDraft] = useState<WorkflowOutputSchema | null>(null);
    const [outputDraft, setOutputDraft] = useState<WorkflowOutputDeclaration | null>(null);
    const [gateDraft, setGateDraft] = useState<WorkflowStepGate | undefined>();
    const [error, setError] = useState('');
    const targetLabel = catalog.data?.find((item) => item.value === schema.targetType)?.label || schema.targetType;
    const open = () => {
        setDraft({ ...schema, fields: schema.fields.map((field) => ({ ...field, label: field.key === 'actual_proposer' && field.label === '需求实际提出人' ? '需求提出人' : field.label, aiSuggestions: workflowFieldAISuggestionsEnabled(schema, field), options: field.options ? [...field.options] : undefined, optionLabels: field.optionLabels ? { ...field.optionLabels } : undefined })) });
        const output = node && getWorkflowOutputs(node).find((item) => item.type === 'FORM');
        setOutputDraft(output ? { ...output } : null);
        setGateDraft(node?.stepGate ? { ...node.stepGate } : undefined);
        setError('');
    };
    const save = () => {
        if (!draft) return;
        const scenarioError = validateScenarioForm(draft);
        if (scenarioError) { setError(scenarioError); return; }
        if (node && onNodeChange) {
            const gateError = validateWorkflowStepGate(gateDraft);
            if (gateError) { setError(gateError); return; }
            if (outputDraft && (!outputDraft.name.trim() || [...outputDraft.name].length > 80)) { setError('产物名称不能为空且不能超过 80 字'); return; }
            if (outputDraft && [...(outputDraft.instructions || '')].length > 4000) { setError('内容要求不能超过 4000 字'); return; }
            onNodeChange({
                outputSchema: draft,
                outputs: getWorkflowOutputs(node).map((output) => output.id === outputDraft?.id ? { ...outputDraft, name: outputDraft.name.trim() } : output),
                stepGate: gateDraft ? { ...gateDraft, actionLabel: gateDraft.actionLabel.trim() } : undefined,
            });
        } else onChange(draft);
        setDraft(null);
    };
    return <section className="workflow-output-form-config workflow-field-form-summary" aria-label="字段表单配置">
        <div className="workflow-field-form-summary-header">
            <strong className="workflow-field-form-summary-title">{schema.title || '字段表单'}</strong>
            <Button type="secondary" size="xxs" onClick={open}>配置表单</Button>
        </div>
        <p className="workflow-field-form-summary-meta">{targetLabel || '未选择对象'} · 已选 {schema.fields.length} 个字段</p>
        {schema.fields.length ? <div className="workflow-field-form-summary-fields" aria-label="已选表单字段">
            {schema.fields.map((field) => <Tag key={field.key} variant="status" tone="muted" className="workflow-field-form-summary-tag">{field.key === 'actual_proposer' && field.label === '需求实际提出人' ? '需求提出人' : field.label}</Tag>)}
        </div> : <p className="workflow-form-hint">请打开配置弹窗选择字段</p>}
        {node && onNodeChange ? <p className="workflow-field-form-summary-action"><span>提交后：</span>{node.stepGate ? FORM_ACTION_LABELS[node.stepGate.action ?? 'CONFIRM_OUTPUTS'] : '未设置提交动作'}</p> : null}
        <Dialog open={draft !== null} onOpenChange={(next) => { if (!next) setDraft(null); }}>
            <Dialog.Content type="lg" title="配置字段表单" withCloseButton closeOnClickOutside={false} classNames={{ content: 'workflow-field-form-dialog' }} styles={{ body: { padding: 0 } }}>
                {draft ? <Dialog.Body className="workflow-field-form-dialog-body">
                    <div className="workflow-field-form-layout">
                        <div className="workflow-field-form-settings">
                            <FieldFormEditor schema={draft} onChange={(patch) => setDraft((current) => current ? { ...current, ...patch } : null)} />
                            {node && onNodeChange ? <>
                                <section className="workflow-form-submit-settings" aria-label="表单提交设置">
                                    <h4>提交设置</h4>
                                    <div className="workflow-field"><span>提交后动作</span><Select aria-label="提交后动作" value={gateDraft?.action ?? (gateDraft ? 'CONFIRM_OUTPUTS' : 'NONE')} allowDeselect={false} data={[
                                        { value: 'NONE', label: '不设置提交动作' },
                                        ...Object.entries(FORM_ACTION_LABELS).map(([value, label]) => ({ value, label })),
                                    ]} onChange={(value: string | null) => {
                                        if (!value) return;
                                        setGateDraft(value === 'NONE' ? undefined : { mode: 'USER_CONFIRM', action: value as WorkflowBusinessAction, actionLabel: gateDraft?.actionLabel || FORM_ACTION_LABELS[value as WorkflowBusinessAction] });
                                    }} /></div>
                                    {gateDraft ? <label className="workflow-field"><span>确认按钮文案</span><Input aria-label="确认按钮文案" maxLength={80} value={gateDraft.actionLabel} onChange={(event) => setGateDraft({ ...gateDraft, actionLabel: event.currentTarget.value })} /></label> : null}
                                    <p className="workflow-form-hint">执行时需要人工确认；涉及保存的操作成功后才继续。</p>
                                </section>
                                {outputDraft ? <details className="workflow-form-advanced-settings">
                                    <summary>高级设置</summary>
                                    <div className="workflow-form-advanced-body">
                                        <label className="workflow-field"><span>产物名称</span><Input aria-label="产物名称" maxLength={80} value={outputDraft.name} onChange={(event) => setOutputDraft({ ...outputDraft, name: event.currentTarget.value })} /></label>
                                        <label className="workflow-field"><span>内容要求</span><Textarea aria-label="内容要求" maxLength={4000} value={outputDraft.instructions || ''} onChange={(event) => setOutputDraft({ ...outputDraft, instructions: event.currentTarget.value })} /></label>
                                        <label className="workflow-form-field-ai"><span>必须返回</span><Switch role="switch" aria-label="必须返回" checked={outputDraft.required} onChange={(event) => setOutputDraft({ ...outputDraft, required: event.currentTarget.checked })} /></label>
                                        <p className="workflow-form-hint">结果标识：<code>{outputDraft.id}</code>。表单格式由系统管理。</p>
                                    </div>
                                </details> : null}
                            </> : null}
                            {error ? <p role="alert">{error}</p> : null}
                        </div>
                        <div className="workflow-field-form-preview-pane">
                            <h4>实时预览</h4>
                            <FieldFormPreview key={JSON.stringify(draft)} schema={draft} />
                        </div>
                    </div>
                </Dialog.Body> : null}
                <Dialog.Footer className="workflow-field-form-dialog-footer">
                    <Button type="secondary" onClick={() => setDraft(null)}>取消</Button>
                    <Button type="primary" onClick={save}>保存配置</Button>
                </Dialog.Footer>
            </Dialog.Content>
        </Dialog>
    </section>;
}
