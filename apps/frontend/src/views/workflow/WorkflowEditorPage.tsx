import { IconSearch } from '@/ui/icons';
import { ResearchNodeConfig } from './ResearchNodeConfig';
import { WorkflowConversationPolicy } from './WorkflowConversationPolicy';
import { useEffect, useMemo, useRef, useState } from 'react';
import { Button, Input, Select, Tabs, Textarea, Tooltip, Switch, Skeleton, showNotification } from '@gate/gate-ui';
import { IconArrowLeft as ArrowLeft, IconRobot as Bot, IconGitBranch as GitBranch, IconSettings as Settings2, IconTrash as Trash2, IconUserCheck as UserCheck, IconWand as WandSparkles } from '@/ui/icons';
import { useLocation, useNavigate, useParams } from 'react-router-dom';

import { useAgentsQuery, useAgentSkillOptionsQuery, usePlatformAgentsQuery, type AgentUsageRecordItem } from '@/api/agentApi';
import { HubPublishLevelHint } from '@/components/HubPublishLevelHint';
import { EmptyState } from '@/ui/EmptyState';
import { UserSelect } from '@/ui/UserSelect';
import { useUsersQuery } from '@/api/requirementApi';
import { DangerConfirmDialog } from '@/ui/DangerConfirmDialog';
import { Dialog } from '@/ui/Dialog';
import { PageHeader } from '@/ui/PageHeader';
import { Tag } from '@/ui/Tag';
import { getErrorMessage } from '@/utils/errorToast';

import { WorkflowAgentConfigurationDialog } from './WorkflowAgentConfigurationDialog';
import { WorkflowAgentUsageRecords } from './WorkflowAgentUsageRecords';
import { WorkflowSkillsSelect } from './WorkflowSkillsSelect';
import { normalizeWorkflowGraphConfiguration, toWorkflowConfigurationGraph } from './workflowConfiguration';
import { WorkflowOutputsConfig } from './WorkflowOutputsConfig';
import { normalizeFileOutputs, newDocumentDelivery, changeWorkflowOutputType, defaultWorkflowFormSchema, getWorkflowOutputs, hasWorkflowFormOutput, selectWorkflowOutputs, workflowOutputsPatch } from './workflowOutputs';
import { WorkflowFieldFormConfig } from './WorkflowFieldFormConfig';
import { WorkflowEditorLayout } from './WorkflowEditorLayout';
import { WorkflowCanvas } from './WorkflowCanvas';
import { WorkflowPublishDialog } from './WorkflowPublishDialog';
import { createAutoEdge, layoutWorkflowNodes, replaceWorkflowConnection } from './workflowGraph';
import { validateWorkflowForPublish, workflowPublishErrorMessage } from './workflowValidation';
import { useCreateWorkflowMutation, useDeleteWorkflowMutation, usePublishWorkflowMutation, useUpdateWorkflowMutation, useWorkflowDetailQuery } from './workflowApi';
import type { WorkflowAgentConfiguration, WorkflowDraft, WorkflowEdge, WorkflowEditorSeed, WorkflowFormField, WorkflowFormFieldType, WorkflowNode, WorkflowNodeType, WorkflowOutputSchema, WorkflowPublishPayload, WorkflowWritePayload } from './workflowTypes';
import { canConfigureSharedWorkflowScope, WORKFLOW_SCOPE_OPTIONS, type WorkflowScopeType } from './workflowScope';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';

import './workflowEditor.css';

type InspectorTab = 'basic' | 'advanced' | 'instruction' | 'skill' | 'usage';

interface AgentReference {
    id: string;
    name: string;
    usageRecords?: AgentUsageRecordItem[];
}

const NODE_META: Record<WorkflowNodeType, { label: string; description: string; icon: typeof Bot }> = {
    agent: { label: '业务节点', description: '配置节点指令、Skills 和 Agents', icon: Bot },
    condition: { label: '条件判断', description: '根据上游结果选择后续路径', icon: GitBranch },
    'competitive-research': { label: '竞品调研', description: '在 Cosignal 中调研并登记报告与证据图片', icon: IconSearch },
    'human-check': { label: '人工 Check', description: '暂停流程，等待指定人员确认', icon: UserCheck },
};

const AUTHORING_NODE_TYPES: WorkflowNodeType[] = ['agent', 'human-check', 'competitive-research'];
const SCENES = ['需求设计', '质量测试', '研发效能', '运维发布', '项目管理', '其他'];
const ROOT_INPUT_MAPPING = '任务上下文 → input';
const UPSTREAM_INPUT_MAPPING = '上游节点输出 → input';
const DEFAULT_OUTPUT_NAME = '当前节点输出';
const FORM_FIELD_TYPE_OPTIONS: Array<{ value: WorkflowFormFieldType; label: string }> = [
    { value: 'TEXT', label: '单行文本' },
    { value: 'TEXTAREA', label: '长文本' },
    { value: 'SINGLE_SELECT', label: '单选' },
    { value: 'MULTI_SELECT', label: '多选' },
    { value: 'NUMBER', label: '数字' },
    { value: 'DATE', label: '日期' },
    { value: 'BOOLEAN', label: '开关' },
];
const INSTRUCTION_VARIABLE_GROUPS = [
    {
        label: '任务变量',
        variables: [
            { label: '任务 ID', token: '{{task.id}}' },
            { label: '任务名称', token: '{{task.title}}' },
            { label: '任务描述', token: '{{task.description}}' },
            { label: '任务状态', token: '{{task.status}}' },
            { label: '任务优先级', token: '{{task.priority}}' },
            { label: '任务负责人', token: '{{task.assigneeName}}' },
            { label: '计划开始时间', token: '{{task.plannedStartAt}}' },
            { label: '计划结束时间', token: '{{task.plannedEndAt}}' },
        ],
    },
    {
        label: '节点变量',
        variables: [
            { label: '节点 ID', token: '{{node.id}}' },
            { label: '节点编码', token: '{{node.code}}' },
            { label: '节点名称', token: '{{node.title}}' },
            { label: '节点状态', token: '{{node.status}}' },
            { label: '节点状态文案', token: '{{node.statusText}}' },
        ],
    },
    {
        label: '需求变量',
        variables: [
            { label: '需求 ID', token: '{{requirement.id}}' },
            { label: '需求编号', token: '{{requirement.requirementNo}}' },
            { label: '需求名称', token: '{{requirement.title}}' },
            { label: '需求描述', token: '{{requirement.description}}' },
            { label: '需求状态', token: '{{requirement.status}}' },
            { label: '需求状态文案', token: '{{requirement.statusText}}' },
            { label: '需求优先级', token: '{{requirement.priority}}' },
            { label: '预计上线时间', token: '{{requirement.expectedGoLive}}' },
            { label: '所属项目', token: '{{requirement.projectName}}' },
            { label: '所属业务线', token: '{{requirement.businessName}}' },
        ],
    },
] as const;

function nextGraphNodeID(nodes: WorkflowNode[]) {
    return nodes.reduce((highest, node) => {
        const suffix = Number.parseInt(node.id.split('-').pop() || '0', 10);
        return Number.isFinite(suffix) ? Math.max(highest, suffix) : highest;
    }, 0) + 1;
}

function defaultInputMapping(hasUpstream: boolean) {
    return hasUpstream ? UPSTREAM_INPUT_MAPPING : ROOT_INPUT_MAPPING;
}

function editorStateSnapshot(state: { name: string; description: string; scope: WorkflowScopeType; scene: string; nodes: WorkflowNode[]; edges: WorkflowEdge[] }) {
    return JSON.stringify([state.name, state.description, state.scope, state.scene, state.nodes, state.edges]);
}

function withDefaultDataPassing(nodes: WorkflowNode[], edges: WorkflowEdge[]) {
    const nodeIDsWithInput = new Set(edges.map((edge) => edge.target));
    return nodes.map((node) => node.type !== 'agent' ? node : {
        ...node,
        inputMapping: node.inputMapping?.trim() || defaultInputMapping(nodeIDsWithInput.has(node.id)),
        outputName: node.outputName?.trim() || DEFAULT_OUTPUT_NAME,
        outputType: node.outputType || node.outputTypes?.[0] || 'TEXT',
    });
}

export function WorkflowEditorPage() {
    const navigate = useNavigate();
    const location = useLocation();
    const { workflowId } = useParams();
    const routeSeed = workflowId === 'new' ? (location.state as { workflowSeed?: WorkflowEditorSeed } | null)?.workflowSeed : undefined;
    const initialGraph = useMemo(() => normalizeWorkflowGraphConfiguration(routeSeed?.graph ?? { nodes: [], edges: [] }), [routeSeed]);
    const nextNodeId = useRef(nextGraphNodeID(initialGraph.nodes));
    const hydratedWorkflowId = useRef<string>();
    const appliedCopySeed = useRef<WorkflowEditorSeed>();
    const agentsQuery = useAgentsQuery();
    const platformAgentsQuery = usePlatformAgentsQuery();
    const skillOptionsQuery = useAgentSkillOptionsQuery();
    const [nodes, setNodes] = useState<WorkflowNode[]>(() => initialGraph.nodes);
    const [edges, setEdges] = useState<WorkflowEdge[]>(() => initialGraph.edges);
    const [layoutVersion, setLayoutVersion] = useState(0);
    const [selectedNodeId, setSelectedNodeId] = useState<string>();
    const [inspectorTab, setInspectorTab] = useState<InspectorTab>('basic');
    const [workflowName, setWorkflowName] = useState(routeSeed?.name ?? (workflowId === 'new' ? '' : 'Workflow'));
    const workflowNameInputRef = useRef<HTMLInputElement>(null);
    const [workflowDescription, setWorkflowDescription] = useState(routeSeed?.description ?? '');
    const currentUser = useCurrentUserStore((state) => state.user);
    const canConfigureSharedScope = canConfigureSharedWorkflowScope(currentUser);
    const [scope, setScope] = useState<WorkflowScopeType>(routeSeed?.scopeType ?? 'PERSONAL');
    const [scopeDropdownOpen, setScopeDropdownOpen] = useState(false);
    const [scene, setScene] = useState(routeSeed?.scene ?? '需求设计');
    const [reviewerSearch, setReviewerSearch] = useState('');
    const [agentEditor, setAgentEditor] = useState<{ nodeId: string; value: WorkflowAgentConfiguration }>();
    const [nameError, setNameError] = useState('');
    const [publishOpen, setPublishOpen] = useState(false);
    const [deleteOpen, setDeleteOpen] = useState(false);
    const [publishError, setPublishError] = useState('');
    const [publishedState, setPublishedState] = useState<Pick<WorkflowDraft, 'status' | 'currentVersion' | 'binding'>>({ status: 'DRAFT' });

    const initialEditorState = useRef<string>();
    const publishedEditorState = useRef<string>();
    const savedGraphState = useRef<string>();
    const savedGraph = useRef<WorkflowWritePayload['graph']>();
    const [leaveDialogOpen, setLeaveDialogOpen] = useState(false);
    const [leavingWithSave, setLeavingWithSave] = useState(false);
    const [deletingWorkflow, setDeletingWorkflow] = useState(false);
    const persistedWorkflowId = workflowId && workflowId !== 'new' ? workflowId : undefined;
    const canEditWorkflowScope = Boolean(persistedWorkflowId) && canConfigureSharedScope;
    const workflowQuery = useWorkflowDetailQuery(persistedWorkflowId, !deletingWorkflow);
    const canModifyWorkflow = !persistedWorkflowId || canConfigureSharedScope || (scope === 'PERSONAL' && Boolean(workflowQuery.data?.isOwned));
    const createWorkflow = useCreateWorkflowMutation();
    const updateWorkflow = useUpdateWorkflowMutation();
    const publishWorkflow = usePublishWorkflowMutation();
    const deleteWorkflow = useDeleteWorkflowMutation();
    const reviewersQuery = useUsersQuery(reviewerSearch.trim() ? { status: 'ACTIVE', keyword: reviewerSearch.trim(), page: 1, pageSize: 100 } : { status: 'ACTIVE', page: 1, pageSize: 100 });

    useEffect(() => {
        if (nameError && !selectedNodeId && !leaveDialogOpen) workflowNameInputRef.current?.focus();
    }, [nameError, selectedNodeId, leaveDialogOpen]);

    useEffect(() => {
        if (workflowId !== 'new' || !routeSeed || appliedCopySeed.current === routeSeed) return;
        appliedCopySeed.current = routeSeed;
        setWorkflowName(routeSeed.name);
        setWorkflowDescription(routeSeed.description);
        setScope('PERSONAL');
        setScene(routeSeed.scene);
        const graph = normalizeWorkflowGraphConfiguration(routeSeed.graph);
        setNodes(graph.nodes);
        setEdges(graph.edges);
        setSelectedNodeId(undefined);
        setPublishedState({ status: 'DRAFT' });
        initialEditorState.current = editorStateSnapshot({ name: routeSeed.name, description: routeSeed.description, scope: 'PERSONAL', scene: routeSeed.scene, nodes: graph.nodes, edges: graph.edges });
        publishedEditorState.current = undefined;
        savedGraphState.current = undefined;
        savedGraph.current = undefined;
        nextNodeId.current = nextGraphNodeID(routeSeed.graph.nodes);
    }, [routeSeed, workflowId]);

    useEffect(() => {
        const workflow = workflowQuery.data;
        if (!workflow || hydratedWorkflowId.current === workflow.id) return;
        hydratedWorkflowId.current = workflow.id;
        setWorkflowName(workflow.name);
        setWorkflowDescription(workflow.description);
        setScope(workflow.scopeType);
        setScene(workflow.scene);
        const graph = normalizeWorkflowGraphConfiguration(workflow.graph);
        setNodes(graph.nodes);
        setEdges(graph.edges);
        setPublishedState({ status: workflow.status, currentVersion: workflow.currentVersion, binding: workflow.binding });
        initialEditorState.current = editorStateSnapshot({ name: workflow.name, description: workflow.description, scope: workflow.scopeType, scene: workflow.scene, nodes: graph.nodes, edges: graph.edges });
        savedGraphState.current = JSON.stringify([graph.nodes, graph.edges]);
        savedGraph.current = workflow.graph;
        publishedEditorState.current = workflow.status === 'PUBLISHED' ? savedGraphState.current : undefined;
        nextNodeId.current = nextGraphNodeID(workflow.graph.nodes);
    }, [workflowQuery.data]);

    useEffect(() => {
        if (workflowQuery.data || initialEditorState.current) return;
        initialEditorState.current = editorStateSnapshot({ name: workflowName, description: workflowDescription, scope, scene, nodes, edges });
    }, [edges, nodes, scope, scene, workflowDescription, workflowName, workflowQuery.data]);

    const agents = useMemo<AgentReference[]>(() => {
        const unique = new Map<string, AgentReference>();
        [...(agentsQuery.data ?? []), ...(platformAgentsQuery.data ?? [])].forEach((agent) => {
            if (!unique.has(agent.id)) unique.set(agent.id, { id: agent.id, name: agent.name, usageRecords: agent.usageRecords });
        });
        return [...unique.values()];
    }, [agentsQuery.data, platformAgentsQuery.data]);

    const selectedNode = nodes.find((node) => node.id === selectedNodeId);
    const selectedUsageSources = [...new Set((selectedNode?.capabilities?.agents ?? []).map((agent) => agent.sourceAgentId).filter((id): id is string => Boolean(id)))].map((id) => ({
        id,
        name: agents.find((agent) => agent.id === id)?.name || '名称不可用',
        usageRecords: agents.find((agent) => agent.id === id)?.usageRecords,
    }));
    const formConfiguredSeparately = Boolean(selectedNode && (selectedNode.outputTypes ?? [selectedNode.outputType || 'TEXT']).includes('FORM') && selectedNode.outputSchema && ['ENTITY_FIELDS', 'SCENARIO_FIELDS'].includes(selectedNode.outputSchema.mode || ''));
    const hasUnclassifiedForm = Boolean(selectedNode && !selectedNode.nodeCategory && hasWorkflowFormOutput(selectedNode));
    const conditionBranchTarget = (branch: 'matched' | 'fallback') => edges.find((edge) => edge.source === selectedNodeId && edge.sourceHandle === branch)?.target ?? null;
    const conditionBranchOptions = (branch: 'matched' | 'fallback') => nodes
        .filter((node) => node.id !== selectedNodeId && replaceWorkflowConnection({ source: selectedNodeId ?? null, sourceHandle: branch, target: node.id }, edges))
        .map((node) => ({ value: node.id, label: node.name }));
    const newAgentConfiguration = (): WorkflowAgentConfiguration => ({
        id: crypto.randomUUID(), name: '', description: '', instruction: '', capabilities: { skills: [] },
    });

    const addNode = (type: WorkflowNodeType) => {
        const meta = NODE_META[type];
        const availableBranch = selectedNode?.type === 'condition'
            ? (['matched', 'fallback'] as const).find((branch) => !edges.some((edge) => edge.source === selectedNode.id && edge.sourceHandle === branch))
            : undefined;
        const node: WorkflowNode = {
            id: `${type}-${nextNodeId.current++}`,
            type,
            name: type === 'agent' ? '执行节点' : meta.label,
            description: meta.description,
            position: availableBranch && selectedNode
                ? { x: selectedNode.position.x + (availableBranch === 'matched' ? -186 : 186), y: selectedNode.position.y + 180 }
                : { x: 160, y: 72 + nodes.length * 140 },
            ...(type === 'competitive-research' ? { outputTypes: ['FILE' as const], outputs: [{ id: 'report', type: 'FILE' as const, name: '竞品报告', required: true, ...newDocumentDelivery('FILE') }, { id: 'evidence-images', type: 'FILE' as const, name: '证据图片', required: true, ...newDocumentDelivery('FILE') }], stepGate: { mode: 'USER_CONFIRM' as const, action: 'CONFIRM_OUTPUTS' as const, actionLabel: '确认产物' } } : {}),
            instruction: '',
            ...(type === 'agent' ? { nodeCategory: 'EXECUTION' as const, capabilities: { skills: [], agents: [] }, outputs: [{ id: 'text', type: 'FILE' as const, name: DEFAULT_OUTPUT_NAME, required: true, ...newDocumentDelivery('FILE') }] } : {}),
            inputMapping: defaultInputMapping(nodes.length > 0),
            outputName: DEFAULT_OUTPUT_NAME,
            outputType: 'FILE',
            conditionSource: 'UPSTREAM_OUTPUT',
            missingBehavior: 'PAUSE',
            reviewer: 'CURRENT_OWNER',
            timeout: '48H',
            timeoutAction: 'REMIND_AND_PAUSE',
        };
        const autoEdge = availableBranch
            ? { id: `${selectedNode!.id}-${node.id}`, source: selectedNode!.id, target: node.id }
            : createAutoEdge(nodes.map((item) => item.id), node.id);
        if (autoEdge) {
            const sourceNode = nodes.find((item) => item.id === autoEdge.source);
            const sourceHandle = availableBranch ?? (sourceNode?.type === 'condition' ? 'matched' : null);
            setEdges((current) => [...current, {
                id: autoEdge.id,
                source: autoEdge.source,
                sourceHandle,
                target: autoEdge.target,
            }]);
        }
        setNodes((current) => [...current, node]);
        if (availableBranch) setLayoutVersion((current) => current + 1);
        setSelectedNodeId(node.id);
        setInspectorTab('basic');
    };

    const updateSelectedNode = (patch: Partial<WorkflowNode>) => {
        setNodes((current) => current.map((node) => node.id === selectedNodeId ? { ...node, ...patch } : node));
    };

    const selectConditionBranchTarget = (branch: 'matched' | 'fallback', target: string | null) => {
        if (!selectedNodeId) return;
        setEdges((current) => {
            if (!target) return current.filter((edge) => edge.source !== selectedNodeId || edge.sourceHandle !== branch);
            return replaceWorkflowConnection({ source: selectedNodeId, sourceHandle: branch, target }, current) ?? current;
        });
    };

    const selectNodeCategory = (value: string | null) => {
        if (selectedNode?.type !== 'agent' || (value !== 'REVIEW' && value !== 'EXECUTION')) return;
        updateSelectedNode(value === 'REVIEW' ? {
            nodeCategory: value,
            name: '审查节点',
            ...workflowOutputsPatch(selectedNode, selectWorkflowOutputs(selectedNode, ['FORM'])),
        } : {
            nodeCategory: value,
            name: '执行节点',
            ...workflowOutputsPatch(selectedNode, getWorkflowOutputs(selectedNode).map((output) => output.type === 'FORM' ? changeWorkflowOutputType(output, 'FILE') : output)),
        });
    };

    const updateOutputSchema = (patch: Partial<WorkflowOutputSchema>) => {
        if (selectedNode?.type !== 'agent') return;
        updateSelectedNode({ outputSchema: { ...(selectedNode.outputSchema || defaultWorkflowFormSchema()), ...patch } });
    };

    const updateFormField = (index: number, patch: Partial<WorkflowFormField>) => {
        const schema = selectedNode?.outputSchema || defaultWorkflowFormSchema();
        updateOutputSchema({ fields: schema.fields.map((field, fieldIndex) => fieldIndex === index ? { ...field, ...patch } : field) });
    };

    const addFormField = () => {
        const schema = selectedNode?.outputSchema || defaultWorkflowFormSchema();
        updateOutputSchema({ fields: [...schema.fields, { key: `field${schema.fields.length + 1}`, label: '新字段', type: 'TEXT', required: false }] });
    };

    const removeFormField = (index: number) => {
        const schema = selectedNode?.outputSchema || defaultWorkflowFormSchema();
        updateOutputSchema({ fields: schema.fields.filter((_, fieldIndex) => fieldIndex !== index) });
    };

    const insertInstructionVariable = (token: string) => {
        const instruction = selectedNode?.instruction || '';
        updateSelectedNode({ instruction: `${instruction}${instruction && !instruction.endsWith('\n') ? '\n' : ''}${token}` });
    };

    const saveAgentConfiguration = (agent: WorkflowAgentConfiguration) => {
        if (!agentEditor) return;
        setNodes((current) => current.map((node) => {
            if (node.id !== agentEditor.nodeId || node.type !== 'agent') return node;
            const capabilities = node.capabilities ?? { skills: [], agents: [] };
            const exists = capabilities.agents.some((item) => item.id === agent.id);
            return { ...node, capabilities: { ...capabilities, agents: exists ? capabilities.agents.map((item) => item.id === agent.id ? agent : item) : [...capabilities.agents, agent] } };
        }));
        setAgentEditor(undefined);
    };

    const removeSelectedNode = () => {
        if (!selectedNode) return;
        const remaining = nodes.filter((node) => node.id !== selectedNode.id);
        setNodes(remaining);
        setEdges((current) => current.filter((edge) => edge.source !== selectedNode.id && edge.target !== selectedNode.id));
        const nextSelected = remaining[remaining.length - 1];
        setSelectedNodeId(nextSelected?.id);
        setInspectorTab('basic');
    };

    const removeWorkflow = async () => {
        if (!persistedWorkflowId) return;
        setDeletingWorkflow(true);
        try {
            await deleteWorkflow.mutateAsync(persistedWorkflowId);
            navigate('/workflows');
        } catch (error) {
            setDeletingWorkflow(false);
            throw error;
        }
    };

    const currentEditorState = editorStateSnapshot({ name: workflowName, description: workflowDescription, scope, scene, nodes, edges });
    const editorDirty = initialEditorState.current !== currentEditorState;
    const currentGraphState = JSON.stringify([nodes, edges]);
    const hasUnpublishedChanges = publishedState.status !== 'PUBLISHED' || publishedEditorState.current !== currentGraphState;
    const requestBack = () => {
        if (editorDirty) setLeaveDialogOpen(true);
        else navigate('/workflows');
    };
    const validateWorkflowName = () => {
        if (!workflowName.trim()) {
            setNameError('请输入名称');
            setPublishError('');
            setSelectedNodeId(undefined);
            workflowNameInputRef.current?.focus();
            return false;
        }
        setNameError('');
        return true;
    };
    const saveAndLeave = async () => {
        if (!validateWorkflowName()) {
            setLeaveDialogOpen(false);
            return;
        }
        setLeavingWithSave(true);
        try {
            await persistWorkflow();
            setLeaveDialogOpen(false);
            navigate('/workflows');
        } catch (error) {
            setPublishError(getErrorMessage(error, '保存失败，请稍后重试'));
        } finally {
            setLeavingWithSave(false);
        }
    };
    const saveWorkflow = async () => {
        if (!validateWorkflowName()) return;
        setPublishError('');
        try {
            const saved = await persistWorkflow();
            setPublishedState((current) => ({ ...current, status: saved.status }));
            showNotification({ type: 'success', message: saved.status === 'PUBLISHED' ? '基本信息已保存' : 'Workflow 已保存为草稿' });
        } catch (error) {
            setPublishError(getErrorMessage(error, '保存失败，请稍后重试'));
        }
    };

    const beautifyGraph = () => {
        setNodes((current) => layoutWorkflowNodes(current, edges));
        setLayoutVersion((current) => current + 1);
    };


    const workflowPayload = (graphNodes = nodes, upgradeGraph = false): WorkflowWritePayload => ({
        name: workflowName.trim(),
        description: workflowDescription,
        scopeType: scope,
        scene,
        graph: !upgradeGraph && savedGraph.current && savedGraphState.current === JSON.stringify([graphNodes, edges])
            ? { ...savedGraph.current, nodes: savedGraph.current.nodes.map(normalizeFileOutputs) }
            : toWorkflowConfigurationGraph(withDefaultDataPassing(graphNodes, edges), edges),
    });

    const persistWorkflow = async (graphNodes = nodes, upgradeGraph = false): Promise<WorkflowDraft> => {
        const payload = workflowPayload(graphNodes, upgradeGraph);
        const saved = persistedWorkflowId
            ? await updateWorkflow.mutateAsync({ workflowId: persistedWorkflowId, payload })
            : await createWorkflow.mutateAsync(payload);
        initialEditorState.current = editorStateSnapshot({ name: workflowName, description: workflowDescription, scope, scene, nodes: graphNodes, edges });
        savedGraphState.current = JSON.stringify([graphNodes, edges]);
        savedGraph.current = payload.graph;
        if (saved.status === 'PUBLISHED') publishedEditorState.current = savedGraphState.current;
        if (!persistedWorkflowId) {
            hydratedWorkflowId.current = saved.id;
            navigate(`/workflows/${saved.id}`, { replace: true });
        }
        return saved;
    };

    const validatePublish = () => {
        if (!validateWorkflowName()) return false;
        if (!nodes.length) {
            setPublishError('请先添加至少一个业务节点');
            return false;
        }
        const graphError = validateWorkflowForPublish(
            withDefaultDataPassing(nodes, edges),
            edges,
        );
        if (graphError) {
            setPublishError(graphError);
            return false;
        }
        setPublishError('');
        return true;
    };

    const openPublish = () => {
        if (!validatePublish()) return;
        setPublishOpen(true);
    };

    const publishCurrentWorkflow = async (payload: WorkflowPublishPayload) => {
        if (!validatePublish()) return;
        setPublishError('');
        try {
            const saved = await persistWorkflow(nodes, true);
            await publishWorkflow.mutateAsync({ workflowId: saved.id, payload });
            setPublishOpen(false);
            showNotification({ type: 'success', message: 'Workflow 发布成功' });
            navigate('/workflows', { replace: true });
        } catch (error) {
            const message = workflowPublishErrorMessage(getErrorMessage(error, '发布失败，请稍后重试'), nodes);
            setPublishError(message);
        }
    };

    // Do not expose the initial empty draft while an existing workflow is loading/hydrating.
    if (persistedWorkflowId && hydratedWorkflowId.current !== persistedWorkflowId) {
        const failed = workflowQuery.isError && !workflowQuery.data;
        return <div className="workflow-editor-page"><div className="workflow-editor-surface">
            <PageHeader variant="management" showIcon={false} className="workflow-editor-header"
                leading={<Button type="text" size="xs" aria-label="返回 Workflow 列表" onClick={() => navigate('/workflows')}><ArrowLeft size={16} aria-hidden /></Button>}
                title={failed ? 'Workflow 加载失败' : <Skeleton w={180} h={22} radius={4} />} />
            {failed ? <div className="workflow-editor-load-error"><p role="alert">{getErrorMessage(workflowQuery.error, '无法加载 Workflow，请重试')}</p><Button type="secondary" size="sm" onClick={() => void workflowQuery.refetch()}>重新加载</Button></div>
                : <WorkflowEditorLayout loading>
                    <aside className="workflow-node-palette workflow-editor-skeleton" aria-hidden="true"><Skeleton w="60%" h={18} radius={4} />{[0, 1, 2].map(i => <Skeleton key={i} w="100%" h={54} radius={8} />)}</aside>
                    <div className="workflow-canvas workflow-editor-skeleton workflow-editor-skeleton-canvas" aria-hidden="true">{[0, 1, 2].map(i => <Skeleton key={i} w={180} h={64} radius={8} />)}</div>
                    <aside className="workflow-inspector workflow-editor-skeleton" aria-hidden="true"><Skeleton w="50%" h={20} radius={4} />{[0, 1, 2, 3].map(i => <Skeleton key={i} w="100%" h={48} radius={6} />)}</aside>
                </WorkflowEditorLayout>}
        </div></div>;
    }

    const boundNodesDescription = workflowQuery.data?.bindings?.length
        ? workflowQuery.data.bindings.map(({ templateName, nodeName }) => `用于「${templateName}」的「${nodeName}」节点`).join('；')
        : publishedState.binding;
    const bindingGroups = new Map<string, { name: string; nodes: Array<{ id: string; name: string }> }>();
    for (const binding of workflowQuery.data?.bindings ?? []) {
        const group = bindingGroups.get(binding.templateId) ?? { name: binding.templateName, nodes: [] };
        group.nodes.push({ id: binding.nodeId, name: binding.nodeName });
        bindingGroups.set(binding.templateId, group);
    }
    const bindingTooltip = (
        <div className="workflow-binding-tooltip">
            {bindingGroups.size ? [...bindingGroups].map(([templateId, group]) => (
                <section key={templateId} aria-label={group.name}>
                    <strong>{group.name}</strong>
                    <ul>{group.nodes.map((node) => <li key={node.id}>{node.name}</li>)}</ul>
                </section>
            )) : <ul>{boundNodesDescription?.split('；').filter(Boolean).map((text, index) => <li key={index}>{text}</li>)}</ul>}
        </div>
    );

    return (
        <div className="workflow-editor-page">
            <div className="workflow-editor-surface">
                <PageHeader
                    title={<h1 className="m-0 max-w-[360px] truncate text-[16px] font-semibold leading-6" title={workflowName.trim() || undefined}>{workflowName.trim() || (workflowId === 'new' ? '新建 Workflow' : '编辑 Workflow')}</h1>}
                    variant="management"
                    showIcon={false}
                    className="workflow-editor-header"
                    leading={<Button type="text" size="xs" aria-label="返回 Workflow 列表" onClick={requestBack}><ArrowLeft size={16} aria-hidden /></Button>}
                    titleAddon={<div className="workflow-editor-title-addon"><Tag variant="status" tone={publishedState.status === 'PUBLISHED' ? 'success' : 'warning'}>{publishedState.status === 'PUBLISHED' ? publishedState.currentVersion || '已发布' : '草稿'}</Tag>{boundNodesDescription ? <Tooltip label={bindingTooltip} position="bottom-start" multiline withinPortal events={{ hover: true, focus: true }} styles={{ tooltip: { maxWidth: 'min(360px, calc(100vw - 32px))', overflowWrap: 'anywhere', lineHeight: 1.6 } }}><span tabIndex={0} className="workflow-editor-bindings text-[11px] text-[var(--color-text-text-secondary)]">{boundNodesDescription}</span></Tooltip> : null}</div>}
                    actions={<div className="flex items-center gap-2">{publishError && !publishOpen ? <span className="text-[12px] text-[var(--color-text-text-error)]">{publishError}</span> : null}<Button type="text" size="xs" leftSection={<Settings2 size={14} aria-hidden />} aria-pressed={!selectedNode} onClick={() => setSelectedNodeId(undefined)}>设置</Button>{persistedWorkflowId && (canConfigureSharedScope || (scope === 'PERSONAL' && workflowQuery.data?.isOwned)) ? <Button type="secondary" size="xs" className="!border-[var(--color-function-error,var(--app-danger))] !text-[var(--color-function-error,var(--app-danger))]" disabled={deleteWorkflow.isPending} onClick={() => setDeleteOpen(true)}>删除 Workflow</Button> : null}{canModifyWorkflow && (!persistedWorkflowId || (workflowQuery.data && editorDirty)) ? <Button type="secondary" size="xs" loading={createWorkflow.isPending || updateWorkflow.isPending} disabled={createWorkflow.isPending || updateWorkflow.isPending || publishWorkflow.isPending || workflowQuery.isFetching || deleteWorkflow.isPending} onClick={() => void saveWorkflow()}>{persistedWorkflowId ? '保存更新' : '保存草稿'}</Button> : null}{canModifyWorkflow && (!persistedWorkflowId || (workflowQuery.data && hasUnpublishedChanges)) ? <Button type="primary" size="xs" disabled={createWorkflow.isPending || updateWorkflow.isPending || publishWorkflow.isPending || workflowQuery.isFetching || deleteWorkflow.isPending} onClick={openPublish}>发布</Button> : null}</div>}
                />

                <WorkflowEditorLayout>
                    <aside className="workflow-node-palette" aria-label="节点面板">
                        <div className="workflow-panel-title"><strong>节点类型</strong><span>本期仅支持串行流程，按顺序添加节点</span></div>
                        <div className="workflow-palette-list">
                            {AUTHORING_NODE_TYPES.map((type) => {
                                const meta = NODE_META[type];
                                const Icon = meta.icon;
                                return <button key={type} type="button" aria-label={`添加 ${meta.label} 节点`} onClick={() => addNode(type)}><span className={`workflow-node-icon workflow-node-icon--${type}`}><Icon size={16} aria-hidden /></span><span><strong>{meta.label}</strong><small>{meta.description}</small></span></button>;
                            })}
                        </div>

                    </aside>

                    <main className="workflow-canvas" aria-label="Workflow 编排画布">
                        <div className="workflow-canvas-toolbar">
                            <span>拖拽编排并连接节点</span>
                            <div className="workflow-canvas-toolbar-actions">
                                <span>{nodes.length} 个节点</span>
                                <Button type="text" size="xs" leftSection={<WandSparkles size={14} aria-hidden />} disabled={nodes.length === 0} onClick={beautifyGraph}>智能排版</Button>
                            </div>
                        </div>
                        <WorkflowCanvas
                            nodes={nodes}
                            edges={edges}
                            selectedNodeId={selectedNodeId}
                            onSelectNode={(nodeId) => { setSelectedNodeId(nodeId); setInspectorTab('basic'); }}
                            onClearSelection={() => setSelectedNodeId(undefined)}
                            onChangeEdges={setEdges}
                            onChangeNodePosition={(nodeId, position) => setNodes((current) => current.map((node) => node.id === nodeId ? { ...node, position } : node))}
                            layoutVersion={layoutVersion}
                        />
                    </main>

                    <aside className="workflow-inspector" aria-label={selectedNode ? '节点配置' : '基本信息'}>
                        {!selectedNode ? <div className="workflow-inspector-empty workflow-workflow-info">
                            <div className="workflow-panel-title"><h2>基本信息</h2><span>流程级配置</span></div>
                            <div className="workflow-inspector-form">
                                <label className="workflow-field"><span>名称</span><Input ref={workflowNameInputRef} aria-label="名称" value={workflowName} onChange={(event) => { setWorkflowName(event.currentTarget.value); setNameError(''); }} invalid={Boolean(nameError)} aria-invalid={Boolean(nameError)} aria-describedby={nameError ? 'workflow-name-error workflow-name-hint' : 'workflow-name-hint'} size="sm" maxLength={30} placeholder="请输入名称" /><small id="workflow-name-hint" className="workflow-form-hint">用于标识整个流程，与节点名称分别设置。</small>{nameError ? <span id="workflow-name-error" role="alert" className="text-[12px] text-[var(--color-text-text-error)]">{nameError}</span> : null}</label>
                                <div className="workflow-field"><span>级别 <HubPublishLevelHint label="如需升级组织级请联系管理员" /></span><Select aria-label="级别" size="sm" value={scope} allowDeselect={false} disabled={!canEditWorkflowScope} dropdownOpened={scopeDropdownOpen} onDropdownOpen={() => setScopeDropdownOpen(true)} onDropdownClose={() => setScopeDropdownOpen(false)} data={WORKFLOW_SCOPE_OPTIONS} onChange={(value: string | null) => { if (!canEditWorkflowScope) return; setScope((value as WorkflowScopeType) || 'PERSONAL'); setScopeDropdownOpen(false); }} /></div>
                                <label className="workflow-field"><span>使用场景</span><Select aria-label="使用场景" size="sm" value={scene} allowDeselect={false} data={SCENES.map((value) => ({ value, label: value }))} onChange={(value: string | null) => setScene(value || '其他')} /></label>
                                <label className="workflow-field"><span>描述</span><Textarea aria-label="描述" value={workflowDescription} onChange={(event) => setWorkflowDescription(event.currentTarget.value)} resize="vertical" placeholder="说明流程用途和适用任务" /></label>
                            </div>
                        </div> : (
                            <>
                                <div className="workflow-inspector-header" data-testid="workflow-inspector-header">
                                    <div className="workflow-panel-title"><h2>{NODE_META[selectedNode.type].label}</h2><span>节点配置</span></div>
                                    <div className="workflow-inspector-actions">
                                        <Button className="workflow-inspector-delete" type="text" size="xs" leftSection={<Trash2 size={14} aria-hidden />} onClick={removeSelectedNode}>删除节点</Button>
                                    </div>
                                </div>
                                {selectedNode.type === 'competitive-research' ? <ResearchNodeConfig node={selectedNode} onChange={updateSelectedNode} /> : selectedNode.type === 'agent' ? (
                                    <Tabs className="workflow-inspector-tabs workflow-agent-builder-tabs" type="primary" size="sm" removeTabsPx removeAnimation value={inspectorTab} onChange={(value) => setInspectorTab((value || 'basic') as InspectorTab)}>
                                        <Tabs.List>
                                            <Tabs.Tab value="basic">基本信息</Tabs.Tab>
                                            <Tabs.Tab value="instruction">指令</Tabs.Tab>
                                            <Tabs.Tab value="skill">能力配置</Tabs.Tab>
                                            <Tabs.Tab value="usage">使用记录</Tabs.Tab>
                                        </Tabs.List>
                                        <Tabs.Panel value="basic"><div className="workflow-inspector-form">
                                            <label className="workflow-field"><span>节点名称</span><Input aria-label="节点名称" value={selectedNode.name} onChange={(event) => updateSelectedNode({ name: event.currentTarget.value })} size="sm" /></label>
                                            <div className="workflow-field"><span>节点类型</span><Select aria-label="节点类型" size="sm" allowDeselect={false} placeholder="请选择节点类型" value={selectedNode.nodeCategory ?? (hasUnclassifiedForm ? null : 'EXECUTION')} data={[{ value: 'REVIEW', label: '审查节点' }, { value: 'EXECUTION', label: '执行节点' }]} onChange={selectNodeCategory} /><small className="workflow-node-category-hint">{hasUnclassifiedForm ? '历史配置包含字段表单，请选择节点类型。现有配置会保留。' : selectedNode.nodeCategory === 'REVIEW' ? '审查节点仅支持业务表单对象；切换为执行节点后，产物类型将改为文件。' : '执行节点支持文件和 JSON 对象。Markdown、HTML 等均属于文件，具体内容通过指令或 Skills 约定。'}</small></div>
                                            <label className="workflow-field"><span>节点说明</span><Textarea aria-label="节点说明" value={selectedNode.description === NODE_META.agent.description ? '' : selectedNode.description} onChange={(event) => updateSelectedNode({ description: event.currentTarget.value })} resize="vertical" placeholder="说明这个节点的目标" /></label>
                                        </div></Tabs.Panel>
                                        <Tabs.Panel value="instruction"><div className="workflow-inspector-form">
                                            <label className="workflow-field"><span>节点指令</span><Textarea aria-label="节点指令" classNames={{ container: 'workflow-agent-instruction' }} value={selectedNode.instruction || ''} rows={8} resize="vertical" onChange={(event) => updateSelectedNode({ instruction: event.currentTarget.value })} placeholder="说明节点目标、约束和输出要求" /></label>
                                            <div className="workflow-instruction-variables" aria-label="可选指令变量">
                                                <p>点击变量插入指令，变量值来自当前节点任务及其所属需求。</p>
                                                {INSTRUCTION_VARIABLE_GROUPS.map((group) => <section key={group.label}>
                                                    <strong>{group.label}</strong>
                                                    <div>{group.variables.map((variable) => <Button key={variable.token} type="secondary" size="xxs" aria-label={`插入${variable.label}变量`} title={variable.token} onClick={() => insertInstructionVariable(variable.token)}>{variable.label}</Button>)}</div>
                                                </section>)}
                                            </div>
                                        </div></Tabs.Panel>
                                        <Tabs.Panel value="skill"><div className="workflow-inspector-form workflow-node-capabilities">
                                            <WorkflowSkillsSelect label="节点 Skills" bindings={selectedNode.capabilities?.skills ?? []} options={skillOptionsQuery.data ?? []} loading={skillOptionsQuery.isPending} error={skillOptionsQuery.isError} onChange={(skills) => updateSelectedNode({ capabilities: { agents: selectedNode.capabilities?.agents ?? [], skills } })} />
                                            <section className="workflow-node-agents" aria-label="节点 Agents">
                                                <div className="workflow-node-agents-header"><div className="workflow-capability-heading"><strong>Agents</strong><span>{selectedNode.capabilities?.agents.length ?? 0} 个</span></div><Button type="secondary" size="xxs" onClick={() => setAgentEditor({ nodeId: selectedNode.id, value: newAgentConfiguration() })}>添加 Agent</Button></div>
                                                {selectedNode.capabilities?.agents.length ? selectedNode.capabilities.agents.map((agent) => <article key={agent.id} className="workflow-node-agent-card">
                                                    <div><strong>{agent.name || '未命名 Agent'}</strong><p>{agent.description || '暂无说明'}</p><small>{agent.capabilities.skills.length} 个 Skills{agent.sourceAgentId ? ` · 来源 ${agent.sourceAgentVersion || '版本未知'}` : ''}</small></div>
                                                    <div className="workflow-node-agent-actions"><Button type="text" size="xs" aria-label={`编辑 Agent ${agent.name || '未命名 Agent'}`} onClick={() => setAgentEditor({ nodeId: selectedNode.id, value: agent })}>编辑</Button><Button type="text" size="xs" aria-label={`删除 Agent ${agent.name || '未命名 Agent'}`} onClick={() => updateSelectedNode({ capabilities: { skills: selectedNode.capabilities?.skills ?? [], agents: selectedNode.capabilities!.agents.filter((item) => item.id !== agent.id) } })}>移除</Button></div>
                                                </article>) : <EmptyState variant="compact" label="暂无 Agent" />}
                                            </section>
                                            <section className="workflow-node-outputs" aria-label="产物配置">
                                                <WorkflowOutputsConfig key={`outputs-${selectedNode.id}`} node={selectedNode} onChange={updateSelectedNode} formConfiguredSeparately={formConfiguredSeparately} />
                                                {formConfiguredSeparately && selectedNode.outputSchema ? <WorkflowFieldFormConfig key={selectedNode.id} schema={selectedNode.outputSchema} onChange={updateOutputSchema} node={selectedNode} onNodeChange={updateSelectedNode} /> : null}
                                                {(selectedNode.outputTypes ?? [selectedNode.outputType || 'TEXT']).includes('FORM') && !formConfiguredSeparately ? <section className="workflow-output-form-config" aria-label="表单对象配置">
                                                    <p>表单结构随此节点保存；运行时接入后，Agent 只能提供补充说明和预填值，不能新增字段。</p>
                                                    <label className="workflow-field"><span>表单标题</span><Input aria-label="表单标题" value={selectedNode.outputSchema?.title || ''} onChange={(event) => updateOutputSchema({ title: event.currentTarget.value })} placeholder="例如：补充需求信息" /></label>
                                                    <label className="workflow-field"><span>表单说明</span><Textarea aria-label="表单说明" value={selectedNode.outputSchema?.description || ''} resize="vertical" onChange={(event) => updateOutputSchema({ description: event.currentTarget.value })} placeholder="说明需要补充的信息" /></label>
                                                    <div className="workflow-output-form-fields">
                                                        <div><strong>字段</strong><Button type="secondary" size="xxs" onClick={addFormField}>添加字段</Button></div>
                                                        {(selectedNode.outputSchema?.fields || []).map((field, index) => <article key={index}>
                                                            <label className="workflow-field"><span>字段 Key {index + 1}</span><Input aria-label={`字段 Key ${index + 1}`} value={field.key} onChange={(event) => updateFormField(index, { key: event.currentTarget.value })} placeholder="例如：targetUsers" /></label>
                                                            <label className="workflow-field"><span>字段名称 {index + 1}</span><Input aria-label={`字段名称 ${index + 1}`} value={field.label} onChange={(event) => updateFormField(index, { label: event.currentTarget.value })} placeholder="例如：适用用户" /></label>
                                                            <label className="workflow-field"><span>字段类型 {index + 1}</span><Select aria-label={`字段类型 ${index + 1}`} value={field.type} allowDeselect={false} data={FORM_FIELD_TYPE_OPTIONS} onChange={(value: string | null) => updateFormField(index, { type: (value || 'TEXT') as WorkflowFormFieldType })} /></label>
                                                            {field.type === 'SINGLE_SELECT' || field.type === 'MULTI_SELECT' ? <label className="workflow-field"><span>选项 {index + 1}</span><Input aria-label={`选项 ${index + 1}`} value={(field.options || []).join('、')} onChange={(event) => updateFormField(index, { options: event.currentTarget.value.split('、').map((item) => item.trim()).filter(Boolean) })} placeholder="用顿号分隔，例如：是、否" /></label> : null}
                                                            <label className="workflow-field"><span>是否必填 {index + 1}</span><Select aria-label={`是否必填 ${index + 1}`} value={field.required ? 'REQUIRED' : 'OPTIONAL'} allowDeselect={false} data={[{ value: 'REQUIRED', label: '必填' }, { value: 'OPTIONAL', label: '选填' }]} onChange={(value: string | null) => updateFormField(index, { required: value !== 'OPTIONAL' })} /></label>
                                                            <Button type="text" size="xxs" onClick={() => removeFormField(index)}>删除字段</Button>
                                                        </article>)}
                                                    </div>
                                                </section> : null}
                                            </section>
                                        </div></Tabs.Panel>
                                        <Tabs.Panel value="usage"><WorkflowAgentUsageRecords sources={selectedUsageSources} active={inspectorTab === 'usage'} /></Tabs.Panel>
                                    </Tabs>
                                ) : (
                                    <Tabs className="workflow-inspector-tabs" type="primary" size="sm" removeTabsPx removeAnimation value={inspectorTab} onChange={(value) => setInspectorTab((value || 'basic') as InspectorTab)}>
                                        <Tabs.List><Tabs.Tab value="basic">基本配置</Tabs.Tab><Tabs.Tab value="advanced">高级配置</Tabs.Tab></Tabs.List>
                                        <Tabs.Panel value="basic"><div className="workflow-inspector-form">
                                            <label className="workflow-field"><span>节点名称</span><Input aria-label="节点名称" value={selectedNode.name} onChange={(event) => updateSelectedNode({ name: event.currentTarget.value })} size="sm" /></label>
                                            {selectedNode.type === 'condition' ? <>
                                                <label className="workflow-field"><span>判断依据</span><Select aria-label="判断依据" value={selectedNode.conditionSource} allowDeselect={false} data={[{ value: 'UPSTREAM_OUTPUT', label: '上游节点结构化结果' }]} onChange={(value: string | null) => updateSelectedNode({ conditionSource: value || 'UPSTREAM_OUTPUT' })} /></label>
                                                <label className="workflow-field"><span>满足条件</span><Textarea aria-label="满足条件" value={selectedNode.conditionInstruction || ''} resize="vertical" onChange={(event) => updateSelectedNode({ conditionInstruction: event.currentTarget.value })} placeholder="用自然语言描述进入该分支的条件" /></label>
                                                <div className="workflow-config-hint">选择条件节点后，从左侧添加节点会依次接入“满足”和“否则”分支；也可在下方调整已有节点的去向。</div>
                                                <label className="workflow-field"><span>满足时进入</span><Select aria-label="满足时进入" value={conditionBranchTarget('matched')} data={conditionBranchOptions('matched')} clearable placeholder="选择后续节点" onChange={(value: string | null) => selectConditionBranchTarget('matched', value)} /></label>
                                                <label className="workflow-field"><span>否则进入</span><Select aria-label="否则进入" value={conditionBranchTarget('fallback')} data={conditionBranchOptions('fallback')} clearable placeholder="选择后续节点" onChange={(value: string | null) => selectConditionBranchTarget('fallback', value)} /></label>
                                            </> : null}
                                            {selectedNode.type === 'human-check' ? <><WorkflowConversationPolicy value={selectedNode.conversationPolicy?.allowMultiple ?? false} onChange={allowMultiple => updateSelectedNode({ conversationPolicy: { allowMultiple } })} /><label className="workflow-output-switch-field"><span>重新处理时影响后续节点</span><Switch aria-label="是否影响后续节点" checked={selectedNode.stepGate?.affectDownstream ?? false} onChange={event => updateSelectedNode({ stepGate: { mode: 'USER_CONFIRM', actionLabel: '确认并继续', ...selectedNode.stepGate, affectDownstream: event.currentTarget.checked } })} /></label><label className="workflow-field"><span>检查人</span><Select aria-label="检查人" value={selectedNode.reviewer} allowDeselect={false} data={[{ value: 'CURRENT_OWNER', label: '当前任务负责人' }, { value: 'WORKFLOW_STARTER', label: '流程发起人', disabled: true }, { value: 'SPECIFIED_USER', label: '指定成员', disabled: true }]} onChange={(value: string | null) => updateSelectedNode({ reviewer: value || 'CURRENT_OWNER', reviewerUserId: undefined, reviewerUserName: undefined })} /></label>{selectedNode.reviewer === 'SPECIFIED_USER' ? <div className="workflow-field"><span>指定成员</span><div aria-label="指定成员"><UserSelect options={[...(reviewersQuery.data?.list ?? []).map((user) => ({ value: user.id, label: user.username || user.userKey || user.id, avatarUrl: user.avatarUrl })), ...(selectedNode.reviewerUserId && selectedNode.reviewerUserName && !(reviewersQuery.data?.list ?? []).some((user) => user.id === selectedNode.reviewerUserId) ? [{ value: selectedNode.reviewerUserId, label: selectedNode.reviewerUserName }] : [])]} selectedIds={selectedNode.reviewerUserId ? [selectedNode.reviewerUserId] : []} onSelectedIdsChange={(ids) => { const reviewerUserId = ids[ids.length - 1]; const reviewer = reviewersQuery.data?.list.find((user) => user.id === reviewerUserId); updateSelectedNode({ reviewerUserId, reviewerUserName: reviewer ? reviewer.username || reviewer.userKey || reviewer.id : reviewerUserId === selectedNode.reviewerUserId ? selectedNode.reviewerUserName : undefined }); }} onSearch={setReviewerSearch} placeholder="搜索并选择检查成员" loading={reviewersQuery.isFetching} /></div></div> : null}<label className="workflow-field"><span>检查指令</span><Textarea aria-label="检查指令" value={selectedNode.checkInstruction || ''} resize="vertical" onChange={(event) => updateSelectedNode({ checkInstruction: event.currentTarget.value })} placeholder="说明检查标准、通过条件和退回要求" /></label></> : null}
                                        </div></Tabs.Panel>
                                        <Tabs.Panel value="advanced"><div className="workflow-inspector-form">
                                            {selectedNode.type === 'condition' ? <><label className="workflow-field"><span>结构化表达式</span><Input aria-label="结构化表达式" value={selectedNode.conditionExpression || ''} onChange={(event) => updateSelectedNode({ conditionExpression: event.currentTarget.value })} placeholder="例如：risk_level == 'high'" /></label><label className="workflow-field"><span>数据缺失或格式异常</span><Select aria-label="数据缺失或格式异常" value={selectedNode.missingBehavior} allowDeselect={false} data={[{ value: 'PAUSE', label: '暂停并等待人工处理' }, { value: 'DEFAULT_BRANCH', label: '进入默认分支' }]} onChange={(value: string | null) => updateSelectedNode({ missingBehavior: value || 'PAUSE' })} /></label></> : null}
                                            {selectedNode.type === 'human-check' ? <><label className="workflow-output-switch-field"><span>重新处理时影响后续节点</span><Switch aria-label="是否影响后续节点" checked={selectedNode.stepGate?.affectDownstream ?? false} onChange={event => updateSelectedNode({ stepGate: { mode: 'USER_CONFIRM', actionLabel: '确认并继续', ...selectedNode.stepGate, affectDownstream: event.currentTarget.checked } })} /></label><label className="workflow-field"><span>处理时限</span><Select aria-label="处理时限" value={selectedNode.timeout} allowDeselect={false} data={[{ value: '24H', label: '24 小时' }, { value: '48H', label: '48 小时' }, { value: 'UNLIMITED', label: '不限制' }]} onChange={(value: string | null) => updateSelectedNode({ timeout: value || '48H' })} /></label><label className="workflow-field"><span>超时后</span><Select aria-label="超时后" value={selectedNode.timeoutAction} allowDeselect={false} data={[{ value: 'REMIND_AND_PAUSE', label: '提醒并继续暂停' }, { value: 'TRANSFER', label: '转交负责人' }]} onChange={(value: string | null) => updateSelectedNode({ timeoutAction: value || 'REMIND_AND_PAUSE' })} /></label><div className="workflow-config-hint">流程将在此暂停；检查人可通过或退回修改，执行能力将在后续迭代接入。</div></> : null}
                                        </div></Tabs.Panel>
                                    </Tabs>
                                )}
                            </>
                        )}
                    </aside>
                </WorkflowEditorLayout>
            </div>
            {agentEditor ? <WorkflowAgentConfigurationDialog key={agentEditor.value.id} agent={agentEditor.value} sources={agents} skillOptions={skillOptionsQuery.data ?? []} skillsLoading={skillOptionsQuery.isPending} skillsError={skillOptionsQuery.isError} onSave={saveAgentConfiguration} onClose={() => setAgentEditor(undefined)} /> : null}
            <WorkflowPublishDialog open={publishOpen} onOpenChange={setPublishOpen} error={publishError} publishing={publishWorkflow.isPending || createWorkflow.isPending || updateWorkflow.isPending} onPublish={(payload) => void publishCurrentWorkflow(payload)} />
            <DangerConfirmDialog
                open={deleteOpen}
                onOpenChange={setDeleteOpen}
                title="删除 Workflow"
                description={`确认删除“${workflowName || '当前 Workflow'}”？删除后将解除已发布的流程绑定。`}
                loading={deleteWorkflow.isPending}
                onConfirm={() => void removeWorkflow()}
            />
            <Dialog open={leaveDialogOpen} onOpenChange={(open) => { if (!leavingWithSave) setLeaveDialogOpen(open); }}>
                <Dialog.Content type="sm" withCloseButton title="存在未保存修改" closeOnClickOutside={!leavingWithSave} closeOnEscape={!leavingWithSave} onExitTransitionEnd={() => { if (nameError) workflowNameInputRef.current?.focus(); }}>
                    <Dialog.Body className="px-6 py-4 text-[13px] text-[var(--color-text-text-secondary)]">返回 Workflow 列表前，是否保存当前修改？</Dialog.Body>
                    <Dialog.Footer className="flex justify-end gap-3 px-6 py-4">
                        <Button type="secondary" disabled={leavingWithSave} onClick={() => { setLeaveDialogOpen(false); navigate('/workflows'); }}>放弃</Button>
                        <Button type="secondary" disabled={leavingWithSave} onClick={() => setLeaveDialogOpen(false)}>取消</Button>
                        <Button type="primary" loading={leavingWithSave} onClick={() => void saveAndLeave()}>保存</Button>
                    </Dialog.Footer>
                </Dialog.Content>
            </Dialog>
        </div>
    );
}
