import { useEffect, useState } from 'react';
import { Button, Input, Select, Textarea } from '@gate/gate-ui';
import { IconCopy as Copy, IconFilePlus as FilePlus2 } from '@/ui/icons';

import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { HubPublishLevelHint } from '@/components/HubPublishLevelHint';
import { Dialog } from '@/ui/Dialog';
import { EmptyState } from '@/ui/EmptyState';
import { SearchInput } from '@/ui/SearchInput';

import type { WorkflowCreationMethod, WorkflowDraft, WorkflowEditorSeed, WorkflowGraph } from './workflowTypes';
import { WORKFLOW_SCOPE_OPTIONS } from './workflowScope';

import { createAbeeWorkflow } from './workflowScenario';

import './workflowEditor.css';

const SCENES = ['需求设计', '质量测试', '研发效能', '运维发布', '项目管理', '其他'];

const TEMPLATES: Array<{ id: string; name: string; graph: WorkflowGraph }> = [{ id: 'abee-design', name: 'Abee 需求方案设计（五步）', graph: createAbeeWorkflow() }, {
    id: 'agent-review',
    name: 'Agent 执行 + 人工检查',
    graph: {
        nodes: [
            { id: 'agent-1', type: 'agent', name: 'Agent 执行', description: '选择需要执行的 Agent', position: { x: 120, y: 120 }, skillIds: [] },
            { id: 'human-check-2', type: 'human-check', name: '人工 Check', description: '等待负责人确认', position: { x: 500, y: 120 }, reviewer: 'CURRENT_OWNER', timeout: '48H', timeoutAction: 'REMIND_AND_PAUSE' },
        ],
        edges: [{ id: 'agent-1-human-check-2', source: 'agent-1', target: 'human-check-2' }],
    },
}];

function cloneGraph(graph: WorkflowGraph): WorkflowGraph {
    return JSON.parse(JSON.stringify(graph));
}

interface WorkflowCreateDialogProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    workflows: WorkflowDraft[];
    onCreate: (seed: WorkflowEditorSeed) => void;
}

const METHODS: Array<{ value: WorkflowCreationMethod; label: string; description: string; icon: typeof FilePlus2 }> = [
    { value: 'TEMPLATE', label: '使用模板', description: '基于场景模板配置步骤、表单和确认动作。', icon: FilePlus2 },
    { value: 'COPY', label: '复制现有', description: '基于已有流程创建独立副本。', icon: Copy },
    { value: 'BLANK', label: '空白流程', description: '创建空白画布，直接添加需要的执行节点。', icon: FilePlus2 },
];

export function WorkflowCreateDialog({ open, onOpenChange, workflows, onCreate }: WorkflowCreateDialogProps) {
    const currentUser = useCurrentUserStore((state) => state.user);
    const [name, setName] = useState('');
    const [description, setDescription] = useState('');
    const [scene, setScene] = useState('需求设计');
    const [method, setMethod] = useState<WorkflowCreationMethod>('BLANK');
    const [templateId, setTemplateId] = useState(TEMPLATES[0].id);
    const [copyId, setCopyId] = useState('');
    const [copySearch, setCopySearch] = useState('');
    const [error, setError] = useState('');
    const publisher = currentUser?.username || currentUser?.user_key || '当前用户';
    useEffect(() => {
        if (open) return;
        setName('');
        setDescription('');
        setScene('需求设计');
        setMethod('BLANK');
        setTemplateId(TEMPLATES[0].id);
        setCopyId('');
        setCopySearch('');
        setError('');
    }, [open]);

    const submit = () => {
        const trimmedName = name.trim();
        if (!trimmedName) {
            setError('请输入名称');
            return;
        }
        if (trimmedName.length > 30) {
            setError('名称不能超过 30 个字符');
            return;
        }
        const source = workflows.find((item) => item.id === copyId);
        if (method === 'COPY' && !source) {
            setError(workflows.length ? '请选择要复制的流程' : '暂无可复制的流程，请选择空白流程');
            return;
        }
        const template = TEMPLATES.find((item) => item.id === templateId);
        const graph = method === 'TEMPLATE' && template
            ? cloneGraph(template.graph)
            : method === 'COPY' && source
                ? cloneGraph(source.graph)
                : { nodes: [], edges: [] };
        onCreate({ name: trimmedName, description: description.trim(), scene, creationMethod: method, scopeType: 'PERSONAL', graph });
    };
    const canSubmit = name.trim().length > 0 && name.trim().length <= 30;

    const copyCandidates = workflows.filter((workflow) => {
        const term = copySearch.trim().toLocaleLowerCase();
        return !term || `${workflow.name} ${workflow.description} ${workflow.scene}`.toLocaleLowerCase().includes(term);
    });

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <Dialog.Content type="md" withCloseButton title="新建 Workflow" classNames={{ content: 'workflow-modal-content' }} styles={{ body: { padding: 0 } }}>
                <Dialog.Body className="workflow-create-dialog-body">
                    <label className="workflow-field workflow-create-name-field"><span>名称 <em>*</em><small>命名规范：业务对象 + 核心动作/产出，例如测试用例设计工作流</small></span><Input aria-label="名称" value={name} maxLength={30} onChange={(event) => { setName(event.currentTarget.value); setError(''); }} placeholder="请输入名称" /></label>
                    <div className="workflow-create-metadata">
                        <label className="workflow-field"><span>使用场景 <em>*</em></span><Select aria-label="使用场景" value={scene} allowDeselect={false} data={SCENES.map((value) => ({ value, label: value }))} onChange={(value: string | null) => setScene(value || '其他')} /></label>
                        <div className="workflow-field"><span>级别 <em>*</em> <HubPublishLevelHint label="如需升级组织级请联系管理员" /></span><Select aria-label="级别" value="PERSONAL" allowDeselect={false} disabled data={WORKFLOW_SCOPE_OPTIONS.filter((option) => option.value === 'PERSONAL')} /></div>
                        <div className="workflow-field"><span>发布人</span><div className="workflow-create-readonly">{publisher}</div></div>
                    </div>
                    <div className="workflow-field">
                        <span>创建方式</span>
                        <div className="workflow-create-methods">
                            {METHODS.map((item) => {
                                const Icon = item.icon;
                                return <label key={item.value} className={method === item.value ? 'is-selected' : ''}><input type="radio" name="workflow-creation-method" aria-label={item.label} checked={method === item.value} onChange={() => { setMethod(item.value); setError(''); }} /><Icon size={18} aria-hidden /><span><strong>{item.label}</strong><small>{item.description}</small></span></label>;
                            })}
                        </div>
                    </div>
                    {method === 'TEMPLATE' ? <label className="workflow-field"><span>选择模板</span><Select aria-label="选择模板" value={templateId} allowDeselect={false} data={TEMPLATES.map((item) => ({ value: item.id, label: item.name }))} onChange={(value: string | null) => setTemplateId(value || TEMPLATES[0].id)} /></label> : null}
                    {method === 'COPY' ? <section className="workflow-copy-source" aria-label="复制来源">
                        <div className="workflow-copy-source-header"><strong>选择要复制的流程</strong><span>将生成个人级独立副本</span></div>
                        <SearchInput aria-label="搜索要复制的流程" value={copySearch} onChange={(event) => setCopySearch(event.currentTarget.value)} placeholder="搜索名称、场景或描述" iconVariant="management-list" size="xs" h={32} />
                        <div className="workflow-copy-source-list" role="radiogroup" aria-label="选择要复制的流程">
                            {copyCandidates.map((workflow) => <label key={workflow.id} className={copyId === workflow.id ? 'is-selected' : ''}>
                                <input type="radio" name="workflow-copy-source" aria-label={workflow.name} checked={copyId === workflow.id} onChange={() => { setCopyId(workflow.id); setError(''); }} />
                                <strong className="workflow-copy-source-name" title={workflow.name}>{workflow.name}</strong>
                                <span className="workflow-copy-source-description" title={workflow.description || '暂无说明'}>{workflow.description || '暂无说明'}</span>
                                <span className="workflow-copy-source-scene">{workflow.scene}</span>
                                <span className="workflow-copy-source-meta">{workflow.nodeCount} 个节点 · {workflow.currentVersion || '草稿'}</span>
                            </label>)}
                            {!copyCandidates.length ? <div>
                                <EmptyState variant="compact" label={workflows.length ? '没有匹配的流程，请调整搜索条件' : '暂无可复制的流程，请选择空白流程'} />
                                {!workflows.length ? <Button type="text" size="xs" onClick={() => { setMethod('BLANK'); setError(''); }}>创建空白流程</Button> : null}
                            </div> : null}
                        </div>
                    </section> : null}
                    <label className="workflow-field"><span>描述</span><Textarea aria-label="描述" value={description} resize="vertical" onChange={(event) => setDescription(event.currentTarget.value)} placeholder="说明流程用途和适用任务" /></label>
                    <div className="workflow-create-binding-hint">发布时绑定流程节点；任务进入该节点后即可选择此流程。</div>
                </Dialog.Body>
                <Dialog.Footer className="flex items-center justify-end gap-3 px-8 py-5">
                    {error ? <div role="alert" className="mr-auto text-[12px] text-[var(--color-text-text-error)]">{error}</div> : null}
                    <Button type="secondary" onClick={() => onOpenChange(false)}>取消</Button>
                    <Button type="primary" disabled={!canSubmit} onClick={submit}>开始创建</Button>
                </Dialog.Footer>
            </Dialog.Content>
        </Dialog>
    );
}
