import { useEffect, useState } from 'react';
import { Button, Input, Select, Tabs, Textarea } from '@gate/gate-ui';
import { useAgentDetailQuery, useAgentSkillsQuery, type AgentSkillOptionDTO } from '@/api/agentApi';
import { Dialog } from '@/ui/Dialog';
import { SectionLoading } from '@/ui/SectionLoading';
import { selectWorkflowSkillBindings } from './workflowConfiguration';
import { WorkflowSkillsSelect } from './WorkflowSkillsSelect';
import { WorkflowAgentUsageRecords, type WorkflowAgentUsageSource } from './WorkflowAgentUsageRecords';
import type { WorkflowAgentConfiguration } from './workflowTypes';

interface WorkflowAgentConfigurationDialogProps {
    agent: WorkflowAgentConfiguration;
    sourceAgentId?: string;
    sources: WorkflowAgentUsageSource[];
    skillOptions: AgentSkillOptionDTO[];
    skillsLoading?: boolean;
    skillsError?: boolean;
    onSave: (agent: WorkflowAgentConfiguration) => void;
    onClose: () => void;
}

export function WorkflowAgentConfigurationDialog({ agent, sourceAgentId, sources, skillOptions, skillsLoading, skillsError, onSave, onClose }: WorkflowAgentConfigurationDialogProps) {
    const [draft, setDraft] = useState<WorkflowAgentConfiguration>(() => JSON.parse(JSON.stringify(agent)));
    const [tab, setTab] = useState<string | null>('basic');
    const [requestedSourceId, setRequestedSourceId] = useState(sourceAgentId || agent.sourceAgentId);
    const [loadedSourceId, setLoadedSourceId] = useState<string>();
    const source = useAgentDetailQuery(requestedSourceId);
    const sourceSkills = useAgentSkillsQuery(requestedSourceId);
    const sourceRefreshing = source.isFetching || sourceSkills.isFetching;
    const importPending = Boolean(requestedSourceId && loadedSourceId !== requestedSourceId);
    const completeSource = source.data && source.data.id === requestedSourceId
        && typeof source.data.name === 'string' && typeof source.data.description === 'string'
        && typeof source.data.instruction === 'string' && typeof source.data.version === 'string';
    const importError = importPending && !sourceRefreshing && (source.isError || sourceSkills.isError
        || (!source.isPending && !sourceSkills.isPending && (!completeSource || !Array.isArray(sourceSkills.data))));

    useEffect(() => {
        if (!requestedSourceId || sourceRefreshing || loadedSourceId === requestedSourceId || !completeSource || !Array.isArray(sourceSkills.data) || source.isError || sourceSkills.isError) return;
        const detail = source.data!;
        const enabledSkillIds = sourceSkills.data.filter((skill) => skill.enabled !== false).map((skill) => skill.skillId);
        setDraft((current) => ({
            id: current.id,
            name: detail.name,
            description: detail.description,
            instruction: detail.instruction,
            sourceAgentId: detail.id,
            sourceAgentVersion: detail.version,
            capabilities: { skills: selectWorkflowSkillBindings([], enabledSkillIds) },
        }));
        setLoadedSourceId(requestedSourceId);
    }, [requestedSourceId, sourceRefreshing, loadedSourceId, completeSource, source.data, source.isError, sourceSkills.data, sourceSkills.isError]);

    return <Dialog open onOpenChange={(open) => { if (!open) onClose(); }}>
        <Dialog.Content type="md" title="Agent 配置" withCloseButton classNames={{ content: 'workflow-agent-config-dialog', header: 'workflow-agent-config-header', title: 'workflow-agent-config-title', body: 'workflow-agent-config-modal-body', close: 'workflow-agent-config-close' }}>
            <Dialog.Body className="workflow-agent-config-body">
                <p className="workflow-agent-config-hint">引用 AgentHub 时，每次执行读取最新指令和 Skills；请在 AgentHub 中修改内容。未引用的 Agent 可在此编辑。</p>
                <div className="workflow-field"><span>从 Agent 库导入（可选）</span><Select aria-label="从 Agent 库导入" size="sm" value={requestedSourceId ?? null} data={sources.map((item) => ({ value: item.id, label: item.name }))} inlineSearchable placeholder="选择要引用的 Agent" onChange={(id: string | null) => { if (id) setRequestedSourceId(id); }} /></div>
                {importError ? <div role="alert" className="workflow-publish-error">Agent 配置加载失败，未导入配置。<Button type="text" size="xs" onClick={() => { void source.refetch(); void sourceSkills.refetch(); }}>重试</Button></div> : importPending ? <SectionLoading /> : null}
                {draft.sourceAgentId ? <p className="workflow-agent-source">来源 AgentHub · {draft.sourceAgentVersion || '版本未知'} · 执行时使用库中最新内容</p> : null}
                <fieldset disabled={importPending} className="workflow-agent-config-fields">
                    <Tabs className="workflow-agent-config-tabs" value={tab} onChange={setTab} type="primary" size="sm" removeTabsPx removeAnimation>
                        <Tabs.List><Tabs.Tab value="basic">基本信息</Tabs.Tab><Tabs.Tab value="instruction">指令</Tabs.Tab><Tabs.Tab value="capabilities">能力配置</Tabs.Tab><Tabs.Tab value="usage">使用记录</Tabs.Tab></Tabs.List>
                        <Tabs.Panel value="basic"><div className="workflow-inspector-form">
                            <label className="workflow-field"><span>Agent 名称</span><Input aria-label="Agent 名称" readOnly={!!draft.sourceAgentId} size="sm" value={draft.name} onChange={(event) => setDraft({ ...draft, name: event.currentTarget.value })} /></label>
                            <label className="workflow-field"><span>Agent 说明</span><Textarea aria-label="Agent 说明" readOnly={!!draft.sourceAgentId} value={draft.description} onChange={(event) => setDraft({ ...draft, description: event.currentTarget.value })} rows={3} resize="vertical" /></label>
                        </div></Tabs.Panel>
                        <Tabs.Panel value="instruction"><label className="workflow-field"><span>Agent 指令</span><Textarea aria-label="Agent 指令" readOnly={!!draft.sourceAgentId} value={draft.instruction || ''} onChange={(event) => setDraft({ ...draft, instruction: event.currentTarget.value })} rows={8} resize="vertical" /></label></Tabs.Panel>
                        <Tabs.Panel value="capabilities"><WorkflowSkillsSelect readOnly={!!draft.sourceAgentId} label="Agent Skills" bindings={draft.capabilities.skills} options={skillOptions} loading={skillsLoading} error={skillsError} onChange={(skills) => setDraft({ ...draft, capabilities: { skills } })} /></Tabs.Panel>
                        <Tabs.Panel value="usage"><WorkflowAgentUsageRecords sources={draft.sourceAgentId ? [{ id: draft.sourceAgentId, name: sources.find((item) => item.id === draft.sourceAgentId)?.name || '名称不可用', usageRecords: sources.find((item) => item.id === draft.sourceAgentId)?.usageRecords }] : []} active={tab === 'usage'} /></Tabs.Panel>
                    </Tabs>
                </fieldset>
            </Dialog.Body>
            <Dialog.Footer className="workflow-agent-config-footer">
                <Button type="secondary" size="sm" onClick={onClose}>取消</Button>
                <Button type="primary" size="sm" disabled={importPending} onClick={() => onSave(draft)}>保存 Agent 配置</Button>
            </Dialog.Footer>
        </Dialog.Content>
    </Dialog>;
}
