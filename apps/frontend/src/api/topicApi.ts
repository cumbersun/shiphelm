// 协作(Topic) API 客户端：对齐后端 /api/topic/* 与 SSE /api/topic/topics/:id/stream。
// request 拦截器已自动解包 {code,data}，故下方 .then(r => r.data) 拿到的是 data 本体。
import { request } from '@/utils/request';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';

// ───────────────────────── 类型 ─────────────────────────

export type TopicProvider = 'claude' | 'codex' | 'cursor';
export type TopicRoomMode = 'smart' | 'sequential' | 'mention-only' | 'round-robin' | 'free-discussion';
export type MessageRole = 'user' | 'agent' | 'orchestrator' | 'system';
export type MessageStatus = 'pending' | 'streaming' | 'completed' | 'aborted' | 'failed';

export interface ToolPolicy {
    tools: 'none' | 'default' | string[];
    allowWorkdirAccess: boolean;
    skills: string[];
}

export interface CapabilityScope {
    skills?: string[];
    mcpServerIds?: string[];
    ragEnabled?: boolean;
    atlasIds?: string[];
}

export interface RoomMember {
    agentId: string;
    roleDefId: string;
    displayName: string;
    avatar?: string;
    toolPolicy: ToolPolicy;
    isCustom: boolean;
    customPromptOverride?: string;
    joinedAt?: string;
}

export interface Collaborator {
    userId: string;
    displayName: string;
    projectRole: 'owner' | 'editor' | 'viewer';
    title?: string;
}

export interface CollaboratorCandidate {
    userId: string;
    displayName: string;
    department?: string;
}

/** 需求工作站房间的节点聚合进度（后端按 originRequirementId 实时 join 需求节点状态计算）。 */
export interface RequirementProgress {
    total: number;
    done: number;
    active: number;
    pending: number;
    skipped: number;
    /** 派生主状态：pending|in_progress|completed */
    status: 'pending' | 'in_progress' | 'completed';
}

export interface TopicRoom {
    roomId: string;
    name: string;
    description?: string;
    icon?: string;
    ownerId: string;
    members: RoomMember[];
    collaborators: Collaborator[];
    workdir?: string;
    defaultMode: TopicRoomMode;
    defaultProvider?: string;
    capabilityScope?: CapabilityScope;
    /** 非空表示该频道由某需求的「进入工作站」派生（需求任务），否则为个人会话。详见 docs/topic/需求板块与Topic联动设计.md §10。 */
    originRequirementId?: string;
    topicCount: number;
    archived: boolean;
    status: string;
    tags: string[];
    pinnedBy: string[];
    lastActivityAt?: string;
    createdAt: string;
    updatedAt: string;
    /** 仅需求派生房间(originRequirementId 非空)返回，反映需求节点聚合进度。 */
    requirementProgress?: RequirementProgress;
}

/** 话题来源：个人自建(personal) 或 从需求任务派生(requirement)。详见 docs/topic/MVP-需求与设计.md。 */
export interface ThreadOrigin {
    type: 'personal' | 'requirement';
    requirementId?: string;
    requirementNo?: string;
    nodeId?: string;
    cardTitle?: string;
    phaseCode?: string;
    cardStatusSnapshot?: string;
    projectId?: string;
}

export interface TopicThread {
    topicId: string;
    roomId: string;
    title: string;
    summary?: string;
    status: 'active' | 'archived';
    messageCount: number;
    totalCostUSD: number;
    totalTokens: number;
    lastMessageAt?: string;
    provider: TopicProvider;
    capabilityScope?: CapabilityScope;
    /** nil/缺省视为个人会话；type==='requirement' 为需求任务会话。 */
    origin?: ThreadOrigin;
    /** 该会话对应需求节点的实时生命周期状态(pending|active|done|skipped)，覆盖 origin.cardStatusSnapshot 陈旧快照。 */
    liveCardStatus?: 'pending' | 'active' | 'done' | 'skipped';
    createdAt: string;
    updatedAt: string;
}

/** 「进入工作站」入参（由卡片详情带入上下文）。 */
export interface RequirementWorkstationInput {
    requirementId: string;
    requirementNo?: string;
    requirementTitle?: string;
    requirementDesc?: string;
    nodeId: string;
    cardTitle?: string;
    phaseCode?: string;
    cardStatus?: string;
    promptTemplate?: string;
    acceptance?: string;
    projectId?: string;
    reuseExistingThreadId?: string;
    provider?: string;
}

export interface RequirementWorkstationLink {
    topicThreadId: string;
    roomId: string;
    created: boolean;
}

export interface ToolCallRecord {
    toolUseId: string;
    name: string;
    input: unknown;
    result?: { isError?: boolean; preview?: string };
}

export interface Reaction {
    emoji: string;
    userIds: string[];
}

export interface TopicMessage {
    messageId: string;
    topicId: string;
    roomId: string;
    role: MessageRole;
    agentId?: string;
    authorUserId?: string;
    authorName?: string;
    agentDisplayName?: string;
    selectionReason?: string;
    content: string;
    thinking?: string;
    toolCalls: ToolCallRecord[];
    meta?: { sessionId?: string; costUSD?: number; durationMs?: number; warning?: string; usage?: { input: number; output: number } };
    status: MessageStatus;
    /** 失败原因（message.failed 事件透传；用于在「失败」标签旁展示可读错误）。 */
    error?: string;
    roundId?: string;
    parentMessageId?: string | null;
    replyCount: number;
    lastReplyAt?: string;
    reactions: Reaction[];
    claudeSessionId?: string;
    choiceAnswers?: { messageId: string; blockIndex: number; values: string[]; userId: string; answeredAt: string }[];
    /** 发送该用户消息时勾选的关联文档（仅用于对话气泡回显；正文已注入 AI 上下文）。 */
    attachedDocs?: { docId: string; title: string }[];
    createdAt: string;
    updatedAt: string;
}

export interface TopicDoc {
    docId: string;
    topicId: string;
    roomId: string;
    visibility: 'shared' | 'private';
    createdByUserId?: string;
    sourceMessageId?: string;
    title: string;
    content: string;
    deliverableType?: string;
    version: number;
    humanEdited?: boolean;
    createdAt: string;
    updatedAt: string;
}

export interface TopicArtifact {
    artifactId: string;
    topicId: string;
    roomId: string;
    title: string;
    kind: 'html';
    deliverableType?: string;
    sourceMessageId?: string;
    sourceAgentId?: string;
    workdirPath?: string;
    entryFile?: string;
    size?: number;
    status: string; // streaming|ready|failed|stale
    visibility?: 'shared' | 'private';
    pinned: boolean;
    expiresAt?: string;
    versionNumber: number;
    versionGroupId?: string;
    createdAt: string;
    updatedAt?: string;
}

export interface RoleDef {
    roleDefId: string;
    name: string;
    description: string;
    avatar?: string;
    systemPrompt: string;
    defaultToolPolicy: ToolPolicy;
    source: 'builtin' | 'user';
    category: string;
    version?: string;
}

// 发送消息后端返回的编排计划（Mode A）
export interface ConvMsg {
    role: 'user' | 'assistant';
    agentDisplayName?: string;
    content: string;
}
export interface TurnSpec {
    agentId: string;
    agentDisplayName: string;
    roleDefId: string;
    reason: string;
    // 多 agent 协作：编排器指派的本轮聚焦点 + 依赖的上游 agentId（驱动器据此做 DAG 执行）。
    task?: string;
    dependsOn?: string[];
    provider: TopicProvider;
    model?: string;
    maxTurns?: number;
    resumeSessionId?: string;
    persistSession?: boolean;
    systemPrompt: string;
    messages: ConvMsg[];
    /** 会话级上下文前缀（附件文档 / 工作纪要）。串行接力刷新实时对话后需重新前置，避免丢失附件文档上下文。 */
    contextPrefix?: ConvMsg[];
    toolPolicy: ToolPolicy;
    repoRootForTools?: string;
    artifactSlot?: { artifactId: string; seedHtml?: string; seedTitle?: string };
}
export interface OrchestratePayload {
    phase: string;
    topic: Record<string, unknown>;
    members: { agentId: string; displayName: string; roleDefId: string; oneLineSpec: string }[];
    recentMessages: ConvMsg[];
    userMentions: string[];
    allowParallel: boolean;
    ordered: boolean;
    provider: TopicProvider;
    capabilityScope?: CapabilityScope;
}
export interface IntegratorSpec {
    agentId: string;
    displayName: string;
    systemPrompt: string;
    provider: TopicProvider;
    model?: string;
}
export interface TopicPlan {
    mode: string;
    parallel: boolean;
    needsBridgeOrchestrate: boolean;
    turns: TurnSpec[];
    orchestrate?: OrchestratePayload;
    // 多 agent 协作收敛者（主持人）模板；≥2 角色发言时由驱动器追加这一 turn。
    integrator?: IntegratorSpec;
}
export interface SendMessageResult {
    messageId: string;
    message: TopicMessage;
    roundId: string;
    plan: TopicPlan;
}

// ───────── DevSession（开发会话，Mode A 云端元数据） ─────────
export type DevUnitMode = 'worktree' | 'inline';
export type DevUnitStatus = 'idle' | 'provisioning' | 'coding' | 'review' | 'committing' | 'aborted' | 'failed';
export interface DevDiffStat {
    files: number;
    insertions: number;
    deletions: number;
}
export interface DevCommitRecord {
    sha: string;
    message: string;
    at: string;
}
export interface DevPullRequest {
    provider?: string;
    number: number;
    url: string;
    title: string;
    state: string;
    createdAt: string;
}
export interface DevMergeRecord {
    target: string;
    strategy: string;
    commit: string;
    pushed: boolean;
    at: string;
}
export interface DevWorkUnit {
    unitId: string;
    repoPath: string;
    repoLabel?: string;
    mode: DevUnitMode;
    worktreePath?: string;
    branch?: string;
    baseBranch?: string;
    assignedAgentId?: string;
    status: DevUnitStatus;
    lastDiffStat?: DevDiffStat;
    commits?: DevCommitRecord[];
    remoteBranch?: string;
    ahead: number;
    behind: number;
    pr?: DevPullRequest;
    merged?: DevMergeRecord;
}
export interface DevSession {
    devSessionId: string;
    topicId: string;
    roomId: string;
    provider?: string;
    status: string;
    units: DevWorkUnit[];
    lastActivityAt?: string;
    createdAt: string;
    updatedAt: string;
}

const d = <T>(p: Promise<{ data: T }>) => p.then((r) => r.data);

// ───────────────────────── REST ─────────────────────────

export const topicApi = {
    // Rooms
    listRooms: () => d<{ items: TopicRoom[] }>(request.get('/api/topic/rooms')),
    createRoom: (body: Partial<TopicRoom> & { members?: RoomMember[] }) =>
        d<TopicRoom>(request.post('/api/topic/rooms', body)),
    getRoom: (roomId: string) => d<TopicRoom>(request.get(`/api/topic/rooms/${roomId}`)),
    patchRoom: (roomId: string, patch: Partial<TopicRoom>) => d<TopicRoom>(request.patch(`/api/topic/rooms/${roomId}`, patch)),
    deleteRoom: (roomId: string) => d(request.delete(`/api/topic/rooms/${roomId}`)),
    pinRoom: (roomId: string) => d(request.post(`/api/topic/rooms/${roomId}/pin`, {})),
    unpinRoom: (roomId: string) => d(request.delete(`/api/topic/rooms/${roomId}/pin`)),
    addMember: (roomId: string, m: Partial<RoomMember>) => d<TopicRoom>(request.post(`/api/topic/rooms/${roomId}/members`, m)),
    patchMember: (roomId: string, agentId: string, patch: Partial<RoomMember>) =>
        d<TopicRoom>(request.patch(`/api/topic/rooms/${roomId}/members/${agentId}`, patch)),
    removeMember: (roomId: string, agentId: string) => d<TopicRoom>(request.delete(`/api/topic/rooms/${roomId}/members/${agentId}`)),
    addCollaborator: (roomId: string, c: Partial<Collaborator>) =>
        d<TopicRoom>(request.post(`/api/topic/rooms/${roomId}/collaborators`, c)),
    searchCollaboratorCandidates: (roomId: string, q: string) =>
        d<{ items: CollaboratorCandidate[] }>(request.get(`/api/topic/rooms/${roomId}/collaborators/candidates`, { params: { q } })),
    removeCollaborator: (roomId: string, userId: string) =>
        d<TopicRoom>(request.delete(`/api/topic/rooms/${roomId}/collaborators/${userId}`)),

    // Threads
    listThreads: (roomId: string) => d<{ items: TopicThread[] }>(request.get(`/api/topic/rooms/${roomId}/topics`)),
    createThread: (roomId: string, body: { title: string; provider?: string }) =>
        d<TopicThread>(request.post(`/api/topic/rooms/${roomId}/topics`, body)),
    getThread: (topicId: string) => d<TopicThread>(request.get(`/api/topic/topics/${topicId}`)),
    patchThread: (topicId: string, patch: Partial<TopicThread>) => d<TopicThread>(request.patch(`/api/topic/topics/${topicId}`, patch)),
    deleteThread: (topicId: string) => d(request.delete(`/api/topic/topics/${topicId}`)),

    // Messages
    listMessages: (topicId: string, opts?: { limit?: number; before?: string }) =>
        d<{ items: TopicMessage[] }>(
            request.get(`/api/topic/topics/${topicId}/messages`, { params: opts }),
        ),
    sendMessage: (topicId: string, body: { content: string; parentMessageId?: string; resumeFromMessageId?: string; mode?: string; mentionAgentIds?: string[]; mentionedUserIds?: string[]; authorName?: string; attachedArtifactIds?: string[]; skills?: string[]; attachedDocIds?: string[]; choiceBlockIndex?: number; choiceValues?: string[] }) =>
        d<SendMessageResult>(request.post(`/api/topic/topics/${topicId}/messages`, body)),
    appendSystemMessage: (topicId: string, body: { content: string }) =>
        d<TopicMessage>(request.post(`/api/topic/topics/${topicId}/system-messages`, body)),
    abortTurn: (topicId: string) => d(request.post(`/api/topic/topics/${topicId}/abort`, {})),
    listThreadReplies: (messageId: string) =>
        d<{ parent: TopicMessage; items: TopicMessage[] }>(request.get(`/api/topic/messages/${messageId}/thread`)),
    toggleReaction: (messageId: string, emoji: string) =>
        d<{ reactions: Reaction[] }>(request.post(`/api/topic/messages/${messageId}/reactions`, { emoji })),

    // Ingest (Mode A：客户端把本机 bridge 事件回灌)
    createAgentPlaceholder: (roundId: string, body: { topicId: string; agentId: string; agentDisplayName: string; selectionReason?: string; parentMessageId?: string }) =>
        d<{ messageId: string }>(request.post(`/api/topic/turns/${roundId}/agent`, body)),
    ingestEvents: (roundId: string, messageId: string, body: { topicId: string; events: unknown[] }) =>
        d(request.post(`/api/topic/turns/${roundId}/agent/${messageId}/events`, body)),
    completeRound: (roundId: string, topicId: string) =>
        d(request.post(`/api/topic/turns/${roundId}/complete`, { topicId })),
    // free-discussion 反应裁决：传上一波产出的 messageId，后端按 @ 提及 + 预算返回下一批反应 turn（空表示收敛）。
    nextTurns: (roundId: string, body: { topicId: string; sourceMessageIds: string[] }) =>
        d<{ turns: TurnSpec[] }>(request.post(`/api/topic/turns/${roundId}/next`, body)),
    // Mode A：本机 bridge 选角后回传最终编排（含理由），由云端 SSE 广播 orchestrator.plan。
    publishPlan: (roundId: string, body: { topicId: string; parallel: boolean; turns: { agentId: string; displayName: string; reason?: string; task?: string; dependsOn?: string[] }[] }) =>
        d(request.post(`/api/topic/turns/${roundId}/plan`, body)),
    pauseRound: (roundId: string, body: { topicId: string; waitingMessageId: string; waitingAgentId?: string; choices?: Record<string, unknown>; remainingTurns: TurnSpec[] }) =>
        d(request.post(`/api/topic/turns/${roundId}/pause`, body)),

    // Documents
    listTopicDocs: (topicId: string) => d<{ items: TopicDoc[] }>(request.get(`/api/topic/topics/${topicId}/documents`)),
    listRoomDocs: (roomId: string) => d<{ items: TopicDoc[] }>(request.get(`/api/topic/rooms/${roomId}/documents`)),
    createDoc: (topicId: string, body: Partial<TopicDoc>) => d<TopicDoc>(request.post(`/api/topic/topics/${topicId}/documents`, body)),
    patchDoc: (docId: string, patch: Partial<TopicDoc>) => d<TopicDoc>(request.patch(`/api/topic/documents/${docId}`, patch)),
    deleteDoc: (docId: string) => d(request.delete(`/api/topic/documents/${docId}`)),

    // Artifacts
    listArtifactsByTopic: (topicId: string) => d<{ items: TopicArtifact[] }>(request.get(`/api/topic/artifacts/by-topic/${topicId}`)),
    listArtifactsByRoom: (roomId: string) => d<{ items: TopicArtifact[] }>(request.get(`/api/topic/artifacts/by-room/${roomId}`)),
    listArtifactVersions: (artifactId: string) => d<{ items: TopicArtifact[] }>(request.get(`/api/topic/artifacts/${artifactId}/versions`)),
    getArtifact: (artifactId: string) => d<TopicArtifact>(request.get(`/api/topic/artifacts/${artifactId}`)),
    getArtifactSource: (artifactId: string) => d<{ html: string }>(request.get(`/api/topic/artifacts/${artifactId}/source`)),
    createArtifact: (topicId: string, body: { artifactId?: string; title: string; html?: string; storageKey?: string; workdirPath?: string; entryFile?: string; sourceMessageId?: string; sourceAgentId?: string; iterateFromArtifactId?: string }) =>
        d<TopicArtifact>(request.post(`/api/topic/topics/${topicId}/artifacts`, body)),
    patchArtifact: (artifactId: string, patch: { title?: string; pinned?: boolean; visibility?: 'shared' | 'private'; status?: string; deliverableType?: string }) =>
        d<TopicArtifact>(request.patch(`/api/topic/artifacts/${artifactId}`, patch)),

    // 需求工作站联动（Requirement × Topic MVP）
    ensureRequirementWorkstation: (body: RequirementWorkstationInput) =>
        d<RequirementWorkstationLink>(request.post('/api/topic/requirement-cards/workstation', body)),
    getRequirementWorkstationLink: (nodeId: string) =>
        d<RequirementWorkstationLink>(request.get(`/api/topic/requirement-cards/${nodeId}/workstation`)),
    deleteArtifact: (artifactId: string) => d(request.delete(`/api/topic/artifacts/${artifactId}`)),

    // DevSession（云端元数据；git/file 实操在本机 bridge）
    getDevSession: (topicId: string) => d<DevSession | null>(request.get(`/api/topic/topics/${topicId}/dev-session`)),
    ensureDevSession: (topicId: string, mode: DevUnitMode) =>
        d<DevSession>(request.post(`/api/topic/topics/${topicId}/dev-session`, { mode })),
    addDevUnit: (topicId: string, body: { repoPath: string; repoLabel?: string; mode: DevUnitMode }) =>
        d<DevSession>(request.post(`/api/topic/topics/${topicId}/dev-session/units`, body)),
    upsertDevUnit: (devSessionId: string, unitId: string, unit: DevWorkUnit) =>
        d<DevSession>(request.post(`/api/topic/dev/${devSessionId}/units/${unitId}/upsert`, unit)),
    switchDevUnitMode: (devSessionId: string, unitId: string, mode: DevUnitMode) =>
        d<DevSession>(request.post(`/api/topic/dev/${devSessionId}/units/${unitId}/mode`, { mode })),
    setDevUnitStatus: (devSessionId: string, unitId: string, status: DevUnitStatus) =>
        d<DevSession>(request.post(`/api/topic/dev/${devSessionId}/units/${unitId}/status`, { status })),
    removeDevUnit: (devSessionId: string, unitId: string) => d<DevSession>(request.delete(`/api/topic/dev/${devSessionId}/units/${unitId}`)),

    // Roles
    listRoles: () => d<{ items: RoleDef[] }>(request.get('/api/topic/roles')),
    createRole: (body: Partial<RoleDef>) => d<RoleDef>(request.post('/api/topic/roles', body)),
    forkRole: (roleDefId: string) => d<RoleDef>(request.post(`/api/topic/roles/${roleDefId}/fork`, {})),
    patchRole: (roleDefId: string, patch: Partial<RoleDef>) => d<RoleDef>(request.patch(`/api/topic/roles/${roleDefId}`, patch)),
    deleteRole: (roleDefId: string) => d(request.delete(`/api/topic/roles/${roleDefId}`)),
};

// ───────────────────────── SSE ─────────────────────────

export interface TopicSseHandlers {
    onEvent: (evt: Record<string, unknown> & { type: string }) => void;
    onError?: (e: unknown) => void;
    /** 每次（重）连成功后回调：用于断线重连后重新拉取消息做对账，弥补断流期间丢失的事件。 */
    onOpen?: (reconnected: boolean) => void;
}

/**
 * 订阅某 topic 的实时事件流。后端发 `data: {json}\n\n` 帧。
 * 用 fetch + ReadableStream 解析（EventSource 不支持自定义鉴权头，但本应用走 cookie/X-User-Id，
 * 这里用 fetch 以便携带 X-User-Id 头与 credentials）。
 *
 * 断线自愈：连接因代理 idle、网络抖动等中断时自动重连（指数退避），并在重连成功后
 * 触发 onOpen(true)，由调用方重新拉取消息列表对账——否则断流期间的 delta/complete
 * 会永久丢失，表现为「回复到一半停止」。
 */
export function openTopicStream(topicId: string, handlers: TopicSseHandlers): { close: () => void } {
    const controller = new AbortController();
    const base = import.meta.env.VITE_API_BASE_URL ?? '';
    const userId = useCurrentUserStore.getState().user?.userId;
    const headers: Record<string, string> = { Accept: 'text/event-stream' };
    if (userId) headers['X-User-Id'] = userId;

    let attempt = 0;

    const connectOnce = async (): Promise<void> => {
        const res = await fetch(`${base}/api/topic/topics/${topicId}/stream`, {
            method: 'GET',
            headers,
            credentials: 'include',
            signal: controller.signal,
        });
        if (!res.ok || !res.body) throw new Error(`sse ${res.status}`);
        handlers.onOpen?.(attempt > 0);
        attempt = 0; // 成功连接后重置退避
        const reader = res.body.getReader();
        const decoder = new TextDecoder();
        let buf = '';
        for (;;) {
            const { done, value } = await reader.read();
            if (done) break;
            buf += decoder.decode(value, { stream: true });
            let idx: number;
            while ((idx = buf.indexOf('\n\n')) >= 0) {
                const frame = buf.slice(0, idx);
                buf = buf.slice(idx + 2);
                const line = frame.split('\n').find((l) => l.startsWith('data:'));
                if (!line) continue;
                try {
                    handlers.onEvent(JSON.parse(line.slice(5).trim()));
                } catch {
                    /* ignore parse errors */
                }
            }
        }
    };

    (async () => {
        while (!controller.signal.aborted) {
            try {
                await connectOnce();
            } catch (e) {
                if (controller.signal.aborted) return;
                handlers.onError?.(e);
            }
            if (controller.signal.aborted) return;
            // 退避重连：1s, 2s, 4s … 上限 10s
            attempt += 1;
            const delay = Math.min(1000 * 2 ** (attempt - 1), 10_000);
            await new Promise((r) => setTimeout(r, delay));
        }
    })();

    return { close: () => controller.abort() };
}
