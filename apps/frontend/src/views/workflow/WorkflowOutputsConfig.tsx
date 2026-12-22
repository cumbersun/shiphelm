import { resolveOutputUsage } from './outputUsage';
import { classifiesDocuments } from './documentClassification';
import { useState } from 'react';
import { Button, Input, Select, MultiSelect, Switch, Textarea } from '@gate/gate-ui';
import { Dialog } from '@/ui/Dialog';
import { request } from '@/utils/request';
import { getErrorMessage } from '@/utils/errorToast';
import { normalizeFileOutputs, newDocumentDelivery, DEFAULT_JSON_SCHEMA, changeWorkflowOutputType, getWorkflowOutputs, OUTPUT_LABELS, PRESENTATION_LABELS, outputDelivery, outputPresentation, presentationOptions, validateOutputJSONSchema, validateOutputPresentation, validateWorkflowStepGate, workflowOutputExample, workflowOutputsPatch } from './workflowOutputs';
import type { WorkflowNode, WorkflowOutputDeclaration, WorkflowOutputPresentation, WorkflowStepGate } from './workflowTypes';
import { BUSINESS_ACTION_LABELS, CONTEXT_CATEGORIES, DEFAULT_CONTEXT_CONFIG, DEFAULT_REVIEW_CONFIG } from './workflowScenario';
import type { WorkflowBusinessAction, WorkflowOutputType } from './workflowTypes';
import { WorkflowConversationPolicy } from './WorkflowConversationPolicy';
import './workflowOutputs.css';

function OutputTypeFields({ output, onChange, labelSuffix = '' }: {
    output: WorkflowOutputDeclaration;
    onChange: (patch: Partial<WorkflowOutputDeclaration>) => void;
    labelSuffix?: string;
}) {
    if (output.type === 'FILE') return <p className="workflow-form-hint">Markdown、HTML 等都属于文件。一项产物可包含多份文件，内容通过产物规则约定，文件格式在 Workflow 节点指令中指定，统一通过 MATERIALS 交付。</p>;
    if (output.type === 'LINK') return <div className="workflow-output-type-settings">
        <label className="workflow-field"><span>链接用途</span><Input
            aria-label={`链接用途${labelSuffix}`}
            size="sm"
            value={output.linkConfig?.purpose ?? ''}
            maxLength={200}
            placeholder="如：在线原型、代码仓库或部署地址"
            onChange={event => onChange({ linkConfig: { ...output.linkConfig, purpose: event.currentTarget.value } })}
        /></label>
        <label className="workflow-field"><span>地址要求</span><Textarea
            aria-label={`地址要求${labelSuffix}`}
            value={output.linkConfig?.addressRule ?? ''}
            rows={2}
            maxLength={1000}
            placeholder="如：提供可访问的原型地址，包含完整页面路径"
            onChange={event => onChange({ linkConfig: { ...output.linkConfig, addressRule: event.currentTarget.value } })}
        /></label>
    </div>;
    return null;
}

export function WorkflowOutputsConfig({ node, onChange, formConfiguredSeparately = false }: { node: WorkflowNode; onChange: (patch: Partial<WorkflowNode>) => void; formConfiguredSeparately?: boolean }) {
    const outputs = getWorkflowOutputs(normalizeFileOutputs(node));
    const isReviewNode = node.nodeCategory === 'REVIEW';
    const [editing, setEditing] = useState<WorkflowOutputDeclaration | null>(null);
    const [schemaText, setSchemaText] = useState('');
    const [schemaDirty, setSchemaDirty] = useState(false);
    const [advancedOpen, setAdvancedOpen] = useState(false);
    const [error, setError] = useState('');
    const [testing, setTesting] = useState(false);
    const [resultText, setResultText] = useState('');
    const [checking, setChecking] = useState(false);
    const [feedback, setFeedback] = useState<{ valid: boolean; message: string } | null>(null);
    const [gateDraft, setGateDraft] = useState<WorkflowStepGate | null>(null);
    const open = (output: WorkflowOutputDeclaration) => {
        setEditing({ ...output });
        setSchemaText(JSON.stringify(output.jsonSchema ?? DEFAULT_JSON_SCHEMA, null, 2));
        setSchemaDirty(false);
        setAdvancedOpen(false);
        setError('');
    };
    const changePurpose = (value: string | null) => {
        if (!editing || !value || value === outputPresentation(editing)) return;
        const presentation = value as WorkflowOutputPresentation;
        const next = { ...editing, presentation, delivery: presentation === 'STRUCTURED' ? 'INLINE' as const : 'MATERIALS' as const };
        delete next.jsonSchema;
        delete next.contextConfig;
        delete next.reviewConfig;
        if (presentation === 'STRUCTURED') next.jsonSchema = DEFAULT_JSON_SCHEMA;
        if (presentation === 'CONTEXT_LIST') next.contextConfig = { ...DEFAULT_CONTEXT_CONFIG, categories: [...DEFAULT_CONTEXT_CONFIG.categories] };
        if (presentation === 'REVIEW_MATERIALS') next.reviewConfig = { ...DEFAULT_REVIEW_CONFIG, sources: [...DEFAULT_REVIEW_CONFIG.sources] };
        setEditing(next);
        setSchemaText(JSON.stringify(next.jsonSchema ?? DEFAULT_JSON_SCHEMA, null, 2));
        setSchemaDirty(false);
        setError('');
    };
    const updateOutputs = (next: WorkflowOutputDeclaration[]) => onChange(workflowOutputsPatch(node, next));
    const updateOutput = (id: string, patch: Partial<WorkflowOutputDeclaration>) => updateOutputs(outputs.map((output) => output.id === id ? { ...output, ...patch } : output));
    const add = () => {
        if (isReviewNode || outputs.length >= 30) return;
        const type: WorkflowOutputType = 'FILE';
        let index = 2;
        while (outputs.some(output => output.id === `${type.toLowerCase()}_${index}`)) index++;
        updateOutputs([...outputs, { id: `${type.toLowerCase()}_${index}`, type, name: `${OUTPUT_LABELS[type]} 产物 ${index}`, required: false, ...newDocumentDelivery(type) }]);
    };
    const save = () => {
        if (!editing) return;
        if (!editing.name.trim() || [...editing.name].length > 80) { setError('产物名称不能为空且不能超过 80 字'); return; }
        if ([...(editing.instructions || '')].length > 4000) { setError('产物规则不能超过 4000 字'); return; }
        const saved = { ...editing, name: editing.name.trim(), ...(editing.type !== 'FORM' ? { usage: resolveOutputUsage(editing) } : {}) };
        if (editing.type === 'JSON' && outputDelivery(editing) === 'INLINE') {
            if (schemaDirty) {
                try { saved.jsonSchema = JSON.parse(schemaText); } catch { setAdvancedOpen(true); setError('JSON 结构格式不正确'); return; }
            }
            if (saved.jsonSchema !== undefined) {
                const validation = validateOutputJSONSchema(saved.jsonSchema);
                if (validation) { setAdvancedOpen(true); setError(validation); return; }
            }
        }
        const presentationError = validateOutputPresentation(saved);
        if (presentationError) { setAdvancedOpen(true); setError(presentationError); return; }
        updateOutputs(outputs.map((output) => output.id === editing.id ? saved : output));
        setEditing(null);
    };
    const verify = async () => {
        setFeedback(null);
        let body: { results?: unknown };
        try { body = JSON.parse(resultText); } catch { setFeedback({ valid: false, message: '结果 JSON 格式不正确' }); return; }
        if (!body || typeof body !== 'object' || !Array.isArray(body.results)) { setFeedback({ valid: false, message: '结果必须包含 results 数组' }); return; }
        setChecking(true);
        try {
            await request.post('/api/workflows/output-contract:validate', { node: { ...node, outputs }, results: body.results });
            setFeedback({ valid: true, message: '结构校验通过：产物与材料匹配。步骤门禁未判定，未推进步骤、设为终态或写回业务数据。文件和链接仅检查声明结构，未读取资源。' });
        } catch (err) {
            setFeedback({ valid: false, message: getErrorMessage(err, '结果校验失败') });
        } finally { setChecking(false); }
    };
    return <section className="workflow-output-declarations" aria-label="产物声明">
        <div className="workflow-output-declarations-heading">
            <strong>产物配置 <span className="workflow-output-count">{outputs.length}</span></strong>
            {!isReviewNode ? <Button type="secondary" size="xxs" disabled={outputs.length >= 30} onClick={add}>添加产物</Button> : null}
        </div>
        <p className="workflow-form-hint">{isReviewNode ? '审查节点使用字段表单，填写产物名称和规则。' : '按条添加本步需要生成的产物，每条独立设置类型、名称和规则。'}</p>
        {outputs.map((output, index) => <article key={output.id} className="workflow-output-declaration" aria-label={`产物 ${index + 1}`}>
            <div className="workflow-output-declaration-heading">
                <strong>产物 {index + 1}</strong>
                {!isReviewNode ? <Button type="text" size="xxs" aria-label={`移除产物 ${output.name || index + 1}`} disabled={outputs.length <= 1} onClick={() => updateOutputs(outputs.filter(row => row.id !== output.id))}>删除</Button> : <span>字段表单</span>}
            </div>
            <div className="workflow-output-basic-fields">
                <div className="workflow-field workflow-output-type-field"><span>产物类型</span><Select
                    aria-label={`产物类型 ${index + 1}`}
                    size="sm"
                    value={output.type}
                    allowDeselect={false}
                    disabled={isReviewNode}
                    data={isReviewNode ? [{ value: 'FORM', label: '业务表单对象' }] : [
                        ...Object.entries(OUTPUT_LABELS).filter(([value]) => ['FILE', 'JSON'].includes(value)).map(([value, label]) => ({ value, label })),
                        ...(output.type === 'FORM' ? [{ value: 'FORM', label: '字段表单（历史配置）', disabled: true }] : []),
                        ...(output.type === 'LINK' ? [{ value: 'LINK', label: '链接（历史配置）', disabled: true }] : []),
                    ]}
                    onChange={(value: string | null) => {
                        if (!value || value === output.type || isReviewNode || value === 'FORM') return;
                        updateOutputs(outputs.map(row => row.id === output.id ? changeWorkflowOutputType(row, value as WorkflowOutputType) : row));
                    }}
                /></div>
                <label className="workflow-field workflow-output-name-field"><span>产物名称</span><Input aria-label={`产物名称 ${index + 1}`} size="sm" value={output.name} maxLength={80} placeholder="填写产物名称" onChange={(event) => updateOutput(output.id, { name: event.currentTarget.value })} /></label>
            </div>
            {!isReviewNode && output.type === 'FORM' ? <span className="workflow-form-hint">此为历史表单配置，可选择其他类型，或将节点设为审查节点。</span> : null}
            <OutputTypeFields output={output} labelSuffix={` ${index + 1}`} onChange={patch => updateOutput(output.id, patch)} />
            <label className="workflow-field"><span>产物规则</span><Textarea aria-label={`产物规则 ${index + 1}`} value={output.instructions || ''} rows={3} maxLength={4000} placeholder="说明产物应包含的信息和格式要求" onChange={(event) => updateOutput(output.id, { instructions: event.currentTarget.value })} /></label>
            {output.type === 'JSON' || output.type === 'FORM' ? <span className="workflow-form-hint">{output.type === 'JSON' ? PRESENTATION_LABELS[outputPresentation(output)] : '字段与修改对象在下方配置表单中设置'}</span> : null}
            <div className="workflow-output-declaration-footer">
                <label className="workflow-output-switch-field"><span>必须交付</span><Switch role="switch" aria-label={`必须交付 ${index + 1}`} checked={output.required} onChange={event => updateOutput(output.id, { required: event.currentTarget.checked })} /></label>
                <Button type="text" size="xxs" onClick={() => open(output)} aria-label={`配置 ${OUTPUT_LABELS[output.type]} 产物${outputs.filter(row => row.type === output.type).length > 1 ? ` ${output.name}` : ''}`}>高级配置</Button>
            </div>
        </article>)}
        {!formConfiguredSeparately ? <article className="workflow-output-submit" aria-label="提交设置">
            <div><strong>提交后动作</strong><p>{node.stepGate ? BUSINESS_ACTION_LABELS[node.stepGate.action ?? 'CONFIRM_OUTPUTS'] : '未设置'}</p></div>
            <Button type="secondary" size="xxs" aria-label="配置提交动作" onClick={() => { setGateDraft(node.stepGate ? { ...node.stepGate } : { mode: 'USER_CONFIRM', action: 'CONFIRM_OUTPUTS', actionLabel: '确认并继续' }); setError(''); }}>设置</Button>
        </article> : null}
        <label className="workflow-output-switch-field"><span>重新处理时影响后续节点</span><Switch role="switch" aria-label="是否影响后续节点" checked={node.stepGate?.affectDownstream ?? false} onChange={event => onChange({ stepGate: { mode: 'USER_CONFIRM', actionLabel: '确认并继续', ...node.stepGate, affectDownstream: event.currentTarget.checked } })} /></label>
        <p className="workflow-form-hint">默认只重新确认当前节点。开启后，后续已确认节点也需要逐一重新确认，已有结果保留。</p>
        {outputs.some(output => output.type !== 'FORM') && !isReviewNode && <label className="workflow-output-switch-field"><span>是否分类</span><Switch role="switch" aria-label="是否分类" checked={classifiesDocuments(node)} onChange={event => onChange({ stepGate: { mode: 'USER_CONFIRM', actionLabel: '确认并继续', ...node.stepGate, classifyDocuments: event.currentTarget.checked } })} /></label>}
        {node.type !== 'human-check' && outputs.length > 0 && !outputs.some(output => output.type === 'FORM') && !isReviewNode ? <>
            <label className="workflow-output-switch-field"><span>无文档时允许跳过</span><Switch role="switch" aria-label="无文档时允许跳过" checked={node.stepGate?.allowEmptyDocuments ?? false} onChange={event => onChange({ stepGate: { mode: 'USER_CONFIRM', actionLabel: '确认并继续', ...node.stepGate, allowEmptyDocuments: event.currentTarget.checked } })} /></label>
            <p className="workflow-form-hint">开启后，当前节点没有任何文档时，可在确认弹窗中选择跳过。已有部分文档时仍需满足必填产物要求。</p>
        </> : null}
        <WorkflowConversationPolicy value={node.conversationPolicy?.allowMultiple ?? false} onChange={allowMultiple => onChange({ conversationPolicy: { allowMultiple } })} />
        <details className="workflow-output-advanced">
            <summary>高级设置</summary>
            <div className="workflow-output-advanced-body">
                <Button type="secondary" onClick={() => { setResultText(JSON.stringify(workflowOutputExample(node), null, 2)); setFeedback(null); setTesting(true); }}>校验输出示例</Button>
            </div>
        </details>
        <Dialog open={editing !== null} onOpenChange={(next) => { if (!next) setEditing(null); }}>
            <Dialog.Content type="md" withCloseButton title={`配置${editing ? OUTPUT_LABELS[editing.type] : ''}产物`} closeOnClickOutside={false} classNames={{ content: 'workflow-modal-content' }}>
                {editing ? <Dialog.Body className="workflow-output-config-body">
                    <label className="workflow-field"><span>产物名称</span><Input aria-label="产物名称" value={editing.name} maxLength={80} onChange={(event) => setEditing({ ...editing, name: event.currentTarget.value })} /></label>
                    {editing.type !== 'FORM' && <div className="workflow-field"><span>产物用途</span><Select aria-label="产物用途" allowDeselect={false} value={resolveOutputUsage(editing)} data={[{ value: 'DELIVERABLE', label: '交付文档' }, { value: 'REFERENCE', label: '参考资料' }]} onChange={(value: string | null) => { if (value === 'REFERENCE' || value === 'DELIVERABLE') setEditing({ ...editing, usage: value }); }} /><small>交付文档始终带入下一节点并进入最终汇总；参考资料可标记不相关，不进入最终汇总。</small></div>}
                    <label className="workflow-field"><span>产物规则</span><Textarea aria-label="产物规则" value={editing.instructions || ''} maxLength={4000} onChange={(event) => setEditing({ ...editing, instructions: event.currentTarget.value })} placeholder="说明产物应包含的信息和格式要求" /></label>
                    <OutputTypeFields output={editing} onChange={patch => setEditing({ ...editing, ...patch })} />
                    {editing.type === 'JSON' ? <div className="workflow-field"><span>展示方式</span><Select aria-label="展示方式" allowDeselect={false} value={outputPresentation(editing)} data={presentationOptions(editing.type).map((view) => ({ value: view, label: PRESENTATION_LABELS[view] }))} onChange={changePurpose} /></div> : null}
                    <details className="workflow-output-advanced workflow-output-config-advanced" open={advancedOpen} onToggle={(event) => setAdvancedOpen(event.currentTarget.open)}>
                        <summary>高级设置</summary>
                        <div className="workflow-output-advanced-body">
                            <p className="workflow-form-hint">固定结果标识：{editing.id}。执行返回时使用此标识。</p>
                            <label className="workflow-output-switch-field"><span>必须返回</span><Switch role="switch" aria-label="必须返回" checked={editing.required} onChange={(event) => setEditing({ ...editing, required: event.currentTarget.checked })} /></label>
                            {outputPresentation(editing) === 'DOCUMENT' ? <label className="workflow-field"><span>返回内容</span><Select aria-label="返回内容" allowDeselect={false} value={outputDelivery(editing)} data={[{ value: 'INLINE', label: '直接返回内容' }, { value: 'MATERIALS', label: '材料集合（多文件 / 多版本）' }]} onChange={(value: string | null) => { if (value) setEditing({ ...editing, delivery: value as 'INLINE' | 'MATERIALS' }); }} /></label> : null}
                            {outputDelivery(editing) === 'MATERIALS' ? <p className="workflow-form-hint">每份材料有独立标识、版本和来源。评审时是否设为终态由用户另行选择。</p> : null}
                            {outputPresentation(editing) === 'CONTEXT_LIST' ? <>
                                <div className="workflow-field"><span>上下文分类</span><MultiSelect aria-label="上下文分类" value={editing.contextConfig?.categories ?? [...DEFAULT_CONTEXT_CONFIG.categories]} data={CONTEXT_CATEGORIES} onChange={(values: string[]) => setEditing({ ...editing, contextConfig: { ...(editing.contextConfig ?? { ...DEFAULT_CONTEXT_CONFIG, categories: [...DEFAULT_CONTEXT_CONFIG.categories] }), categories: values as NonNullable<WorkflowOutputDeclaration['contextConfig']>['categories'] } })} /></div>
                                {(['requireReason', 'allowExclude', 'requireVerifiedForCitation'] as const).map((key, index) => <label className="workflow-output-switch-field" key={key}><span>{['必须展示检索理由', '允许排除上下文', '已读取后才可引用为依据'][index]}</span><Switch role="switch" aria-label={['必须展示检索理由', '允许排除上下文', '已读取后才可引用为依据'][index]} checked={editing.contextConfig?.[key] ?? true} onChange={event => setEditing({ ...editing, contextConfig: { ...(editing.contextConfig ?? { ...DEFAULT_CONTEXT_CONFIG, categories: [...DEFAULT_CONTEXT_CONFIG.categories] }), [key]: event.currentTarget.checked } })} /></label>)}
                                <p className="workflow-form-hint">待读取状态须单独展示。读取是否成功由执行工作台判定。</p>
                            </> : null}
                            {outputPresentation(editing) === 'REVIEW_MATERIALS' ? <>
                                <div className="workflow-field"><span>评审材料来源</span><MultiSelect aria-label="评审材料来源" value={editing.reviewConfig?.sources ?? [...DEFAULT_REVIEW_CONFIG.sources]} data={[{ value: 'GENERATED', label: '生成文件' }, { value: 'CONTEXT', label: '保留上下文' }]} onChange={(values: string[]) => setEditing({ ...editing, reviewConfig: { ...(editing.reviewConfig ?? { ...DEFAULT_REVIEW_CONFIG, sources: [...DEFAULT_REVIEW_CONFIG.sources] }), sources: values as NonNullable<WorkflowOutputDeclaration['reviewConfig']>['sources'] } })} /></div>
                                <p className="workflow-form-hint">终态材料由用户多选确认，仅所选材料同步需求文档。完成任务不代表评审通过。</p>
                                <label className="workflow-output-switch-field"><span>允许零终态材料完成</span><Switch role="switch" aria-label="允许零终态材料完成" checked={editing.reviewConfig?.allowEmptyFinalSelection ?? true} onChange={event => setEditing({ ...editing, reviewConfig: { ...(editing.reviewConfig ?? { ...DEFAULT_REVIEW_CONFIG, sources: [...DEFAULT_REVIEW_CONFIG.sources] }), allowEmptyFinalSelection: event.currentTarget.checked } })} /></label>
                            </> : null}
                            {editing.type === 'JSON' && outputDelivery(editing) === 'INLINE' ? <>
                                <label className="workflow-field"><span>JSON 结构</span><Textarea aria-label="JSON 结构" value={schemaText} onChange={(event) => { setSchemaText(event.currentTarget.value); setSchemaDirty(true); }} className="workflow-output-json-editor" autosize minRows={10} maxRows={20} /></label>
                                <p className="workflow-form-hint">根类型为 object；支持 properties、required、items、enum 和 additionalProperties。暂不支持引用、组合或外部 Schema。</p>
                            </> : null}
                            {editing.type === 'FORM' ? <p className="workflow-form-hint">字段与修改对象在「配置表单」中设置。返回字段值只作为建议，仍需人工确认。</p> : null}
                        </div>
                    </details>
                    {error ? <p role="alert">{error}</p> : null}
                </Dialog.Body> : null}
                <Dialog.Footer className="workflow-output-config-footer"><Button type="secondary" onClick={() => setEditing(null)}>取消</Button><Button type="primary" onClick={save}>保存产物配置</Button></Dialog.Footer>
            </Dialog.Content>
        </Dialog>
        <Dialog open={gateDraft !== null} onOpenChange={(next) => { if (!next) setGateDraft(null); }}>
            <Dialog.Content type="md" title="提交设置" withCloseButton closeOnClickOutside={false} classNames={{ content: 'workflow-modal-content' }}>
                <Dialog.Body className="workflow-output-config-body">
                    <p className="workflow-form-hint">执行时需要人工确认；涉及保存的操作成功后才继续。</p>
                    <div className="workflow-field"><span>提交后动作</span><Select aria-label="提交后动作" value={gateDraft?.action ?? 'CONFIRM_OUTPUTS'} allowDeselect={false} data={Object.entries(BUSINESS_ACTION_LABELS).map(([value, label]) => ({ value, label }))} onChange={(value: string | null) => { if (value && gateDraft) setGateDraft({ ...gateDraft, action: value as WorkflowBusinessAction }); }} /></div>
                    <label className="workflow-field"><span>确认按钮文案</span><Input aria-label="确认按钮文案" maxLength={80} value={gateDraft?.actionLabel ?? ''} onChange={(event) => setGateDraft({ ...gateDraft, mode: 'USER_CONFIRM', actionLabel: event.currentTarget.value })} placeholder="如：确认材料并完成" /></label>
                    {error ? <p role="alert">{error}</p> : null}
                </Dialog.Body>
                <Dialog.Footer className="workflow-output-config-footer">
                    {node.stepGate ? <Button type="secondary" onClick={() => { onChange({ stepGate: undefined }); setGateDraft(null); }}>移除提交动作</Button> : null}
                    <Button type="secondary" onClick={() => setGateDraft(null)}>取消</Button>
                    <Button type="primary" onClick={() => { const validation = validateWorkflowStepGate(gateDraft ?? undefined); if (validation) { setError(validation); return; } if (gateDraft) onChange({ stepGate: { ...gateDraft, actionLabel: gateDraft.actionLabel.trim() } }); setGateDraft(null); }}>保存提交设置</Button>
                </Dialog.Footer>
            </Dialog.Content>
        </Dialog>
        <Dialog open={testing} onOpenChange={(next) => { if (!checking) setTesting(next); }}>
            <Dialog.Content type="md" title="校验输出示例" withCloseButton={!checking} closeOnEscape={!checking} closeOnClickOutside={false} classNames={{ content: 'workflow-modal-content' }}>
                <Dialog.Body className="workflow-output-config-body">
                    <p className="workflow-form-hint">用示例结果检查标识、类型和数据结构。此操作不会运行 Agent、执行 HTML 或写入业务数据；文件引用和链接不会被读取。</p>
                    <label className="workflow-field"><span>返回结果</span><Textarea aria-label="返回结果" value={resultText} onChange={(event) => { setResultText(event.currentTarget.value); setFeedback(null); }} disabled={checking} className="workflow-output-json-editor" autosize minRows={12} maxRows={20} /></label>
                    {feedback ? <p role={feedback.valid ? 'status' : 'alert'}>{feedback.message}</p> : null}
                </Dialog.Body>
                <Dialog.Footer className="workflow-output-config-footer"><Button type="secondary" disabled={checking} onClick={() => setTesting(false)}>关闭</Button><Button type="primary" loading={checking} disabled={checking} onClick={() => void verify()}>校验结果</Button></Dialog.Footer>
            </Dialog.Content>
        </Dialog>
    </section>;
}
