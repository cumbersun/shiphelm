import type { Requirement, WorkItem } from '@/types/requirementWorkflow';

// Frontend view models only. These are not the future Workflow API contract.
export type StepID = 'info' | 'context' | 'solution' | 'collaboration' | 'delivery';
export type NodeKind = 'form-review' | 'references' | 'artifacts' | 'delivery';
export type NodeStatus = 'idle' | 'running' | 'waiting' | 'confirmed' | 'stale' | 'interrupted' | 'skipped' | 'bypassed';
export interface NodeDefinition { id: StepID; kind: NodeKind; title: string; agent: string; goal: string; skills: string[] }
export interface Message { id: string; role: 'user' | 'assistant'; text: string; at: string }
export interface QueuedMessage { id: string; text: string }
export interface NodeExecution {
    id: string; status: 'running' | 'completed' | 'stopped' | 'interrupted';
    startedAt: string; finishedAt?: string;
}
export interface NodeState {
    executions: NodeExecution[];
    status: NodeStatus; messages: Message[]; draft: string; queue: QueuedMessage[]; paused: boolean;
    revision: number; resultRevision?: number; confirmedRevision?: number;
    active?: { id: string; text: string; started: number; revision: number };
    elapsed: number; scroll: number; atLatest: boolean; resultScroll: number;
}
export interface Material {
    id: string; name: string; version: number; format: 'markdown' | 'html' | 'file' | 'link';
    body: string; group: 'output' | 'reference'; category?: string;
    origin: 'generated' | 'manual' | 'search'; excluded?: boolean; read: 'ready' | 'unread' | 'failed';
    url?: string; blob?: Blob; sources?: Material[]; nodeId?: StepID;
    versions?: ({ version: number; body: string } & Partial<Omit<Material, 'versions'>>)[];
}
export function materialOwner(material: Material): StepID | undefined {
    if (material.nodeId) return material.nodeId;
    if (material.group === 'reference') return 'context';
    // Adapter for documents already saved by the five-step preview.
    if (['prd', 'prototype'].includes(material.id)) return 'solution';
    if (['collaboration-record', 'review-summary'].includes(material.id)) return 'collaboration';
    return undefined;
}
export function canEditMaterial(material: Material): boolean {
    return material.read === 'ready' && material.format === 'markdown' && (
        material.group === 'reference' && material.origin === 'manual'
        || material.group === 'output' && materialOwner(material) === 'solution'
    );
}
export function materialSnapshot(material: Material): Omit<Material, 'versions'> {
    const { versions: _versions, ...snapshot } = structuredClone(material);
    return snapshot;
}
export function materialVersions(material: Material): Material[] {
    return [...(material.versions || []).map((version): Material => ({
        id: material.id, name: material.name, format: material.format, group: material.group,
        origin: material.origin, read: 'ready', ...version,
        // Legacy history has no source snapshot. Never borrow today's sources.
        sources: version.sources,
    })), materialSnapshot(material)].reverse();
}
export interface Delivery { round: number; at: string; materials: Material[]; collaboration: Record<string, string[]>; manual: boolean }
export interface WorkflowState {
    schema: 1; selected: StepID; round: number; completed: boolean; manual: boolean;
    nodes: Record<StepID, NodeState>; info: Record<string, string>; suggestions: Record<string, string>;
    references: Material[]; artifacts: Material[];
    collaboration: Record<string, string[]>; selectedMaterials: string[]; selectionInitialized: boolean;
    history: Delivery[]; error: string;
    widths: { left?: number; right?: number }; rightOpen: boolean;
}
export const STEP_IDS: StepID[] = ['info', 'context', 'solution', 'collaboration', 'delivery'];
export const COLLAB_OPTIONS: Record<string, string[]> = {
    宣发: ['是', '否'], 'TS 通知形式': ['不需要', '群消息', '公告', '帮助中心文档', '专项培训'],
    'SEO 验收': ['是', '否'], '风控验收': ['是', '否'], '安全验收': ['是', '否'],
    'GatePay 对外变更': ['不涉及', 'L0 商家无感', 'L1 商家潜在受影响', 'L2 商家需配合改造'],
};
export const INFO_LABELS: Record<string, string> = { title: '需求标题', description: '需求描述', proposer: '需求提出人', date: '需求提出日期', priority: '优先级', module: '功能模块', clients: '所属端', complexity: '复杂度', category: '需求分类', project: '所属项目', business: '主导业务线', collaborators: '协作业务线' };
export const statusLabel: Record<NodeStatus, string> = { idle: '未开始', running: '执行中', waiting: '等待确认', confirmed: '已确认', stale: '待重新确认', interrupted: '已中断', skipped: '未执行 · 手动交付', bypassed: '保留输出 · 手动交付' };
export const materialKey = (m: Material) => `${m.id}@${m.version}`;
export const uid = () => crypto.randomUUID();
export function eligibleTask(workItem?: WorkItem, requirement?: Requirement): boolean {
    const code = workItem?.nodeCode || requirement?.phases?.flatMap((phase) => phase.cards ?? []).find((card) => [card.id, card.nodeId, card.requirementNodeId].includes(workItem?.requirementNodeId))?.nodeCode;
    return code === 'research_1' && workItem?.roleKey?.toUpperCase() === 'PD' && workItem.taskSubType !== 'review' && workItem.taskKind !== 'operation' && workItem.workItemType !== 'review';
}
export function canOperate(requirement: Requirement, task: WorkItem, userID?: string): boolean {
    if (!userID || task.assigneeUserId !== userID) return false;
    const members = requirement.members;
    return members?.length
        ? members.some((role) => role.memberType !== 'WATCHER' && role.roleKey.toUpperCase() === 'PD' && role.users.some((user) => user.userId === userID))
        : (requirement.participants.PD ?? []).includes(userID);
}
export function blankNode(): NodeState { return { executions: [], status: 'idle', messages: [], draft: '', queue: [], paused: false, revision: 0, elapsed: 0, scroll: 0, atLatest: true, resultScroll: 0 }; }
export function createState(info: Record<string, string>): WorkflowState {
    return { schema: 1, selected: 'info', round: 1, completed: false, manual: false, nodes: Object.fromEntries(STEP_IDS.map((id) => [id, blankNode()])) as WorkflowState['nodes'], info, suggestions: {}, references: [], artifacts: [], collaboration: {}, selectedMaterials: [], selectionInitialized: false, history: [], error: '', widths: {}, rightOpen: true };
}
export function reachable(state: WorkflowState, id: StepID): boolean {
    if (state.manual && ['collaboration', 'delivery'].includes(id)) return id === 'collaboration' || state.nodes.collaboration.status === 'confirmed' || state.nodes.delivery.status !== 'idle';
    return id === 'info' || state.nodes[id].status !== 'idle' || STEP_IDS.slice(0, STEP_IDS.indexOf(id)).every((key) => state.nodes[key].status === 'confirmed');
}
export function materials(state: WorkflowState): Material[] { return [...state.artifacts, ...state.references.filter((m) => !m.excluded && m.read === 'ready')]; }
export function infoErrors(info: Record<string, string>): Record<string, string> {
    const errors: Record<string, string> = {};
    for (const key of Object.keys(INFO_LABELS)) if (key !== 'collaborators' && !info[key]?.trim()) errors[key] = `请填写${INFO_LABELS[key]}`;
    if (info.date && (!/^\d{4}-\d{2}-\d{2}$/.test(info.date) || !Number.isFinite(Date.parse(info.date)))) errors.date = '请选择有效日期';
    return errors;
}
export function advanceError(state: WorkflowState, id = state.selected): string {
    const node = state.nodes[id];
    if (node.active) return '请等待当前执行结束，或先停止执行。';
    if (node.queue.length) return '请先发送或移除本步骤的排队消息。';
    const prerequisites = state.manual ? (id === 'delivery' ? ['collaboration'] as StepID[] : []) : STEP_IDS.slice(0, STEP_IDS.indexOf(id));
    if (prerequisites.some((key) => state.nodes[key].active || state.nodes[key].queue.length)) return '前序步骤仍有执行或排队消息，请先处理。';
    if (prerequisites.some((key) => state.nodes[key].status !== 'confirmed')) return '前序内容已变化，请先重新确认前序步骤。';
    if (id === 'info') {
        const errors = Object.values(infoErrors(state.info));
        if (errors.length) return errors[0];
        if (node.resultRevision !== node.revision) return '请先执行核对，核对当前基本信息。';
    }
    if (id === 'context') {
        if (node.resultRevision !== node.revision) return '请先检索上下文。';
    }
    if (id === 'solution') {
        if (!state.artifacts.some((m) => m.id === 'prd')) return '请先生成需求方案。';
        if (node.resultRevision !== node.revision) return '方案依据已变化，请重新生成或编辑当前方案后再确认。';
    }
    if (id === 'collaboration' && Object.entries(COLLAB_OPTIONS).some(([key, options]) => !state.collaboration[key]?.length || state.collaboration[key].some((value) => !options.includes(value)))) return '请完成全部六项协作选择。';
    return '';
}
function invalidate(state: WorkflowState, from: StepID) {
    for (const id of STEP_IDS.slice(STEP_IDS.indexOf(from))) {
        const node = state.nodes[id]; node.revision++; node.confirmedRevision = undefined;
        if (!node.active && node.status !== 'idle' && node.status !== 'skipped') node.status = 'stale';
    }
}
function putArtifact(state: WorkflowState, artifact: Material) {
    const old = state.artifacts.find((m) => m.id === artifact.id);
    const next = old ? { ...artifact, version: old.version + 1, versions: [...(old.versions ?? []), materialSnapshot(old)] } : artifact;
    state.artifacts = old ? state.artifacts.map((m) => m.id === next.id ? next : m) : [...state.artifacts, next];
    // Keep explicit choices, but never silently select a new version.
    state.selectedMaterials = state.selectedMaterials.filter((key) => key !== (old && materialKey(old)));
}
export type Result = { text: string; suggestions?: Record<string, string>; references?: Material[]; artifacts?: Material[] };
export type Action =
    | { type: 'select'; id: StepID }
    | { type: 'draft'; id: StepID; text: string }
    | { type: 'send'; id: StepID; text: string; now: number; runID: string }
    | { type: 'start-queued'; id: StepID; now: number }
    | { type: 'stream'; id: StepID; runID: string; text: string }
    | { type: 'finish'; id: StepID; runID: string; result: Result; now: number }
    | { type: 'stop'; id: StepID; now: number }
    | { type: 'pause'; id: StepID; paused: boolean }
    | { type: 'queue'; id: StepID; queueID: string; text?: string }
    | { type: 'info'; key: string; value: string; adopt?: boolean }
    | { type: 'reference'; id: string; excluded?: boolean; read?: Material['read'] }
    | { type: 'add-reference'; material: Material }
    | { type: 'collaboration'; key: string; value: string[] }
    | { type: 'edit-material'; id: string; version: number; text: string }
    | { type: 'advance' }
    | { type: 'choose'; key: string }
    | { type: 'deliver'; now: number; zeroConfirmed?: boolean }
    | { type: 'manual'; files: Material[] }
    | { type: 'new-round' }
    | { type: 'error'; text: string }
    | { type: 'layout'; widths?: WorkflowState['widths']; rightOpen?: boolean }
    | { type: 'reading'; id: StepID; scroll?: number; atLatest?: boolean; resultScroll?: number };

export function transition(previous: WorkflowState, action: Action): WorkflowState {
    const state = structuredClone(previous);
    if (!['reading', 'layout', 'stream', 'finish'].includes(action.type)) state.error = '';
    if (state.completed && !['select', 'new-round', 'reading', 'layout', 'error'].includes(action.type)) return previous;
    const id = 'id' in action && STEP_IDS.includes(action.id as StepID) ? action.id as StepID : state.selected;
    const node = state.nodes[id];
    const nowMessage = (runID: string, text: string, now: number) => {
        invalidate(state, id);
        node.messages.push({ id: runID, role: 'user', text, at: new Date(now).toISOString() });
        node.messages.push({ id: `${runID}-reply`, role: 'assistant', text: '', at: new Date(now).toISOString() });
        (node.executions ??= []).push({ id: runID, status: 'running', startedAt: new Date(now).toISOString() });
        node.active = { id: runID, text, started: now, revision: node.revision }; node.status = 'running';
    };
    switch (action.type) {
        case 'select': if (reachable(state, id)) state.selected = id; break;
        case 'draft': node.draft = action.text; break;
        case 'send':
            if (!reachable(state, id) || !action.text.trim()) return previous;
            node.draft = '';
            if (node.active || node.paused || node.queue.length) node.queue.push({ id: action.runID, text: action.text.trim() });
            else nowMessage(action.runID, action.text.trim(), action.now);
            break;
        case 'start-queued': {
            if (node.active || node.paused || !node.queue.length) return previous;
            const next = node.queue.shift()!; nowMessage(next.id, next.text, action.now); break;
        }
        case 'stream': {
            if (node.active?.id !== action.runID) return previous;
            const message = node.messages.find((m) => m.id === `${action.runID}-reply`); if (message) message.text = action.text; break;
        }
        case 'finish': {
            if (node.active?.id !== action.runID) return previous;
            const valid = node.active.revision === node.revision;
            const message = node.messages.find((m) => m.id === `${action.runID}-reply`); if (message) message.text = action.result.text;
            const execution = node.executions?.find((run) => run.id === action.runID);
            if (execution) { execution.status = 'completed'; execution.finishedAt = new Date(action.now).toISOString(); }
            if (message) message.at = new Date(action.now).toISOString();
            node.elapsed += Math.max(0, action.now - node.active.started); node.active = undefined;
            node.status = valid ? 'waiting' : 'stale';
            if (!valid) break; // Never apply a late result over fields changed during execution.
            node.resultRevision = node.revision;
            if (action.result.suggestions) state.suggestions = action.result.suggestions;
            if (action.result.references) {
                const existing = new Map(state.references.map((m) => [m.id, m]));
                for (const m of action.result.references) if (!existing.has(m.id)) existing.set(m.id, m);
                state.references = [...existing.values()];
            }
            if (action.result.artifacts) action.result.artifacts.forEach((m) => putArtifact(state, m));
            break;
        }
        case 'stop': {
            if (!node.active) return previous;
            const execution = node.executions?.find((run) => run.id === node.active!.id);
            if (execution) { execution.status = 'stopped'; execution.finishedAt = new Date(action.now).toISOString(); }
            node.elapsed += Math.max(0, action.now - node.active.started); node.active = undefined; node.status = 'interrupted'; node.paused = true; break;
        }
        case 'pause': node.paused = action.paused; break;
        case 'queue': node.queue = action.text === undefined ? node.queue.filter((m) => m.id !== action.queueID) : node.queue.map((m) => m.id === action.queueID ? { ...m, text: action.text!.trim() || m.text } : m); break;
        case 'info': {
            if (state.info[action.key] === action.value) return previous;
            const reviewed = state.nodes.info.resultRevision === state.nodes.info.revision;
            state.info[action.key] = action.value;
            invalidate(state, 'info');
            // Explicitly adopting a current suggestion is part of the same review.
            if (action.adopt && reviewed && state.suggestions[action.key] === action.value) state.nodes.info.resultRevision = state.nodes.info.revision;
            else state.suggestions = {};
            break;
        }
        case 'reference': case 'add-reference': {
            const reviewed = state.nodes.context.resultRevision === state.nodes.context.revision;
            invalidate(state, 'context');
            if (reviewed) state.nodes.context.resultRevision = state.nodes.context.revision;
            if (action.type === 'reference') state.references = state.references.map((m) => m.id === action.id ? { ...m, ...(action.excluded !== undefined ? { excluded: action.excluded } : {}), ...(action.read ? { read: action.read } : {}) } : m);
            else state.references.push(action.material);
            break;
        }
        case 'collaboration': {
            invalidate(state, 'collaboration');
            state.collaboration[action.key] = action.value.filter((v) => COLLAB_OPTIONS[action.key]?.includes(v));
            if (action.key === 'TS 通知形式' && state.collaboration[action.key].includes('不需要')) state.collaboration[action.key] = ['不需要'];
            state.nodes.collaboration.status = 'waiting'; break;
        }
        case 'edit-material': {
            const material = [...state.references, ...state.artifacts].find((m) => m.id === action.id);
            if (!material || !canEditMaterial(material)) return previous;
            const owner = materialOwner(material)!;
            if (material.version !== action.version) { state.error = '文档已有新版本，请重新打开后编辑。'; break; }
            if (state.nodes[owner].active || state.nodes[owner].queue.length) { state.error = '请等待该步骤执行结束后再编辑文档。'; break; }
            if (!action.text.trim() || action.text === material.body) return previous;
            const reviewed = state.nodes[owner].resultRevision === state.nodes[owner].revision;
            invalidate(state, owner);
            if (material.group === 'reference') {
                state.references = state.references.map((m) => m.id === material.id ? { ...m, body: action.text, blob: undefined, version: m.version + 1, versions: [...(m.versions || []), materialSnapshot(m)] } : m);
                state.selectedMaterials = state.selectedMaterials.filter((key) => key !== materialKey(material));
            } else putArtifact(state, { ...material, body: action.text, blob: undefined });
            if (reviewed || owner === 'solution') state.nodes[owner].resultRevision = state.nodes[owner].revision;
            state.nodes[owner].status = 'waiting'; break;
        }
        case 'advance': {
            const error = advanceError(state); if (error) { state.error = error; break; }
            if (state.selected === 'delivery') return previous;
            state.nodes[state.selected].status = 'confirmed'; state.nodes[state.selected].confirmedRevision = state.nodes[state.selected].revision;
            if (state.selected === 'info') state.suggestions = {};
            if (state.selected === 'collaboration') {
                const body = Object.entries(state.collaboration).map(([key, values]) => `- ${key}：${values.join('、')}`).join('\n');
                putArtifact(state, { id: 'collaboration-record', name: '协作确认记录.md', version: 1, format: 'markdown', body: `# 协作确认记录\n\n${body}`, group: 'output', origin: 'generated', read: 'ready' });
                putArtifact(state, { id: 'review-summary', name: '评审材料摘要.md', version: 1, format: 'markdown', body: `# ${state.info.title}\n\n本轮方案与六项协作事项已确认（模拟）。\n\n${body}`, group: 'output', origin: 'generated', read: 'ready' });
                if (!state.selectionInitialized) { const prd = state.artifacts.find((m) => m.id === 'prd'); state.selectedMaterials = !state.manual && prd ? [materialKey(prd)] : []; state.selectionInitialized = true; }
            }
            state.selected = STEP_IDS[STEP_IDS.indexOf(state.selected) + 1];
            if (state.nodes[state.selected].status === 'idle') state.nodes[state.selected].status = 'waiting';
            break;
        }
        case 'choose': state.selectedMaterials = state.selectedMaterials.includes(action.key) ? state.selectedMaterials.filter((key) => key !== action.key) : materials(state).some((m) => materialKey(m) === action.key) ? [...state.selectedMaterials, action.key] : state.selectedMaterials; break;
        case 'deliver': {
            const error = advanceError(state, 'delivery'); if (error) { state.error = error; break; }
            const selected = materials(state).filter((m) => state.selectedMaterials.includes(materialKey(m)));
            if (!selected.length && !action.zeroConfirmed) { state.error = '本轮未选择同步文档，请再次确认。'; break; }
            state.history.push({ round: state.round, at: new Date(action.now).toISOString(), materials: structuredClone(selected), collaboration: structuredClone(state.collaboration), manual: state.manual });
            state.completed = true; state.nodes.delivery.status = 'confirmed'; break;
        }
        case 'manual':
            if (Object.values(state.nodes).some((n) => n.active || n.queue.length)) { state.error = '请先停止执行并处理排队消息，再使用手动交付。'; break; }
            if (!action.files.length) return previous;
            state.manual = true; state.selected = 'collaboration'; state.selectedMaterials = []; state.selectionInitialized = true;
            for (const key of ['info', 'context', 'solution'] as StepID[]) if (state.nodes[key].status !== 'confirmed') state.nodes[key].status = state.nodes[key].messages.length ? 'bypassed' : 'skipped';
            invalidate(state, 'collaboration'); state.nodes.collaboration.status = 'waiting';
            action.files.forEach((m) => putArtifact(state, m)); break;
        case 'new-round':
            if (!state.completed) return previous;
            state.round++; state.completed = false; state.selected = state.manual ? 'collaboration' : 'solution';
            for (const key of STEP_IDS) state.nodes[key] = { ...blankNode(), status: ['info', 'context'].includes(key) ? state.nodes[key].status : 'idle' };
            state.nodes[state.selected].status = 'waiting'; state.nodes.solution.resultRevision = 0;
            state.selectedMaterials = []; state.selectionInitialized = false; break;
        case 'error': state.error = action.text; break;
        case 'layout':
            if (action.widths) state.widths = action.widths;
            if (action.rightOpen !== undefined) state.rightOpen = action.rightOpen;
            break;
        case 'reading':
            if (action.scroll !== undefined) node.scroll = action.scroll;
            if (action.atLatest !== undefined) node.atLatest = action.atLatest;
            if (action.resultScroll !== undefined) node.resultScroll = action.resultScroll;
            break;
    }
    return state;
}
export function restoreState(state: WorkflowState): WorkflowState {
    const next = structuredClone(state);
    // Discard removed confirmation fields from existing local previews without
    // losing documents, conversations, versions or delivery history.
    const legacy = next as WorkflowState & { conflicts?: unknown; decisions?: unknown; acceptMissing?: unknown };
    delete legacy.conflicts; delete legacy.decisions; delete legacy.acceptMissing;
    if (['请先处理资料中的规则差异；排除资料不会自动解决差异。', '存在未读取的资料或缺少依据，请补充资料或确认缺少依据继续。', '请先确认方案中的待决事项。'].includes(next.error)) next.error = '';
    for (const node of Object.values(next.nodes)) {
        if (node.status === 'skipped' && node.messages.length) node.status = 'bypassed';
        node.executions ??= [];
        if (node.active) {
            // Older preview records have no execution history; recover only the
            // active run we actually know about, without inventing past success.
            let execution = node.executions.find((run) => run.id === node.active!.id);
            if (!execution) { execution = { id: node.active.id, status: 'running', startedAt: new Date(node.active.started).toISOString() }; node.executions.push(execution); }
            execution.status = 'interrupted'; node.active = undefined; node.status = 'interrupted';
        }
        if (node.queue.length || node.status === 'interrupted') node.paused = true;
    }
    return next;
}
