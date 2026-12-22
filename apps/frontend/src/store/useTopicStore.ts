// 协作(Topic)前端状态：频道/话题/消息缓存 + SSE 实时归并 + 发送→驱动本机 bridge。
import { create } from 'zustand';
import { staticMessage as antdMessage } from '@/utils/antdStatic';
import {
    topicApi,
    openTopicStream,
    type TopicRoom,
    type TopicRoomMode,
    type TopicThread,
    type TopicMessage,
    type TopicDoc,
    type TopicArtifact,
    type DevSession,
    type DevWorkUnit,
    type DevUnitMode,
    type RoleDef,
    type TopicPlan,
    type TurnSpec,
    type ConvMsg,
} from '@/api/topicApi';
import { abortTopicRound, isBridgeAvailable, runPlan, type ProviderProbe } from '@/api/bridgeClient';
import { devBridge } from '@/api/devBridgeClient';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';

type SseEvent = Record<string, unknown> & { type: string };

const MODEL_UNAVAILABLE_RE = /there's an issue with the selected model|may not exist|may not have access|run --model|organization has disabled claude subscription access|use an anthropic api key instead|ask your admin to enable access|模型不可用/i;

function isModelUnavailableText(text: string): boolean {
    return MODEL_UNAVAILABLE_RE.test(text);
}

function normalizeModelUnavailableError(error: string): string {
    return error;
}

// ───────── 用户级个性化偏好（持久化 localStorage，对齐 Pilot PreferencesMenu） ─────────
export type ComposerSubmitMode = 'enter' | 'mod';
export interface TopicPreferences {
    defaultProvider?: string;
    modelByProvider?: Record<string, string | undefined>;
    modelByTopic?: Record<string, string | undefined>;
    providerDefaultModels?: Record<string, string | undefined>;
    defaultMode?: TopicRoomMode;
    defaultAllowParallel?: boolean;
    showThinking?: boolean;
    composerSubmit?: ComposerSubmitMode;
}
const PREFS_KEY = 'aicp.topic.preferences';
const DEFAULT_TOPIC_PREFS: TopicPreferences = {
    defaultMode: 'free-discussion',
    defaultAllowParallel: true,
    showThinking: true,
    composerSubmit: 'enter',
};

const FALLBACK_DEFAULT_MODELS: Record<string, string | undefined> = {
    claude: 'claude-sonnet-4-6',
    codex: 'gpt-5.5',
    cursor: 'auto',
};

function persistedPrefs(prefs: TopicPreferences): TopicPreferences {
    const { modelByProvider: _modelByProvider, ...rest } = prefs;
    return rest;
}

function persistPrefs(prefs: TopicPreferences): void {
    try {
        localStorage.setItem(PREFS_KEY, JSON.stringify(persistedPrefs(prefs)));
    } catch {
        /* ignore quota */
    }
}

function loadPrefs(): TopicPreferences {
    try {
        const stored = JSON.parse(localStorage.getItem(PREFS_KEY) ?? '{}') as TopicPreferences;
        const next = {
            ...DEFAULT_TOPIC_PREFS,
            ...persistedPrefs(stored),
            modelByProvider: {},
            modelByTopic: stored.modelByTopic ?? {},
            providerDefaultModels: { ...FALLBACK_DEFAULT_MODELS, ...(stored.providerDefaultModels ?? {}) },
        };
        if (stored.modelByProvider) {
            localStorage.setItem(PREFS_KEY, JSON.stringify(persistedPrefs(next)));
        }
        return next;
    } catch {
        return { ...DEFAULT_TOPIC_PREFS, modelByProvider: {}, modelByTopic: {}, providerDefaultModels: FALLBACK_DEFAULT_MODELS };
    }
}

function defaultModelForProvider(preferences: TopicPreferences, provider?: string): string | undefined {
    if (!provider) return undefined;
    return preferences.providerDefaultModels?.[provider] ?? FALLBACK_DEFAULT_MODELS[provider];
}

function seedTopicModels(preferences: TopicPreferences, threads: TopicThread[]): TopicPreferences {
    const nextModelByTopic = { ...(preferences.modelByTopic ?? {}) };
    let changed = false;
    for (const thread of threads) {
        if (nextModelByTopic[thread.topicId]?.trim()) continue;
        const model = defaultModelForProvider(preferences, thread.provider);
        if (!model) continue;
        nextModelByTopic[thread.topicId] = model;
        changed = true;
    }
    return changed ? { ...preferences, modelByTopic: nextModelByTopic } : preferences;
}

function buildProviderDefaultModels(probes: Record<string, ProviderProbe>): Record<string, string | undefined> {
    return {
        ...FALLBACK_DEFAULT_MODELS,
        claude: probes.claude?.defaultModel ?? FALLBACK_DEFAULT_MODELS.claude,
        codex: probes.codex?.defaultModel ?? FALLBACK_DEFAULT_MODELS.codex,
        cursor: probes.cursor?.defaultModel ?? FALLBACK_DEFAULT_MODELS.cursor,
    };
}

function findThreadProvider(state: TopicState, topicId: string): string | undefined {
    for (const threads of Object.values(state.threadsByRoom)) {
        const thread = threads.find((t) => t.topicId === topicId);
        if (thread) return thread.provider;
    }
    return undefined;
}

function buildTopicModelOverrides(plan: TopicPlan, provider?: string, model?: string): Record<string, string | undefined> | undefined {
    const value = model?.trim();
    if (!provider || !value) return undefined;
    const planUsesProvider = plan.turns.some((turn) => turn.provider === provider)
        || plan.orchestrate?.provider === provider
        || plan.integrator?.provider === provider;
    return planUsesProvider ? { [provider]: value } : undefined;
}

// 单个本地附件文件注入对话上下文时的截断上限（防止超长文档撑爆 bridge 上下文）。
const FILE_CONTEXT_MAX_CHARS = 60_000;

// 把用户在输入框选中的本地 md/html 文件内容，作为「会话级上下文前缀」就地注入本轮每个 turn。
// 纯客户端、临时性：不落库、不进入 sendMessage 请求体；复用 bridge 已支持的 contextPrefix 机制。
// 后端把 ctxPrefix 同时烘焙进 messages（并行路径直接用 t.messages）并单独保留 contextPrefix
// （顺序接力刷新实时对话后重新前置），故这里两者都要前置，保证两条执行路径都能看到附件文件。
function injectFileContext(plan: TopicPlan, files: { name: string; content: string }[]): TopicPlan {
    const valid = files.filter((f) => f.content.trim());
    if (valid.length === 0 || plan.turns.length === 0) return plan;
    const fileCtx: ConvMsg[] = valid.map((f): ConvMsg => {
        const body = f.content.length > FILE_CONTEXT_MAX_CHARS
            ? `${f.content.slice(0, FILE_CONTEXT_MAX_CHARS)}\n\n…（文件过长，已截断）`
            : f.content;
        return { role: 'user', content: `[附件文件：${f.name}]\n\n${body}` };
    });
    const turns: TurnSpec[] = plan.turns.map((t) => ({
        ...t,
        messages: [...fileCtx, ...t.messages],
        contextPrefix: [...fileCtx, ...(t.contextPrefix ?? [])],
    }));
    return { ...plan, turns };
}

// ───────── 视图样式（对齐 PreferencesMenu：布局 / 字号 / 清爽模式） ─────────
export type TopicLayoutStyle = 'bubble' | 'slack';
export type ChatFontSize = 'sm' | 'md' | 'lg';
export interface TopicViewSettings {
    layoutStyle: TopicLayoutStyle;
    chatFontSize: ChatFontSize;
    chatCleanMode: boolean;
}
const VIEW_KEY = 'aicp.topic.view';
function loadView(): TopicViewSettings {
    try {
        return { layoutStyle: 'bubble', chatFontSize: 'md', chatCleanMode: false, ...JSON.parse(localStorage.getItem(VIEW_KEY) ?? '{}') };
    } catch {
        return { layoutStyle: 'bubble', chatFontSize: 'md', chatCleanMode: false };
    }
}

// ───────── 输入草稿（按话题持久化，切话题/刷新不丢失，对齐 Slack/Discord） ─────────
const DRAFTS_KEY = 'aicp.topic.drafts';
function loadDrafts(): Record<string, string> {
    try {
        const parsed = JSON.parse(localStorage.getItem(DRAFTS_KEY) ?? '{}');
        return parsed && typeof parsed === 'object' ? parsed : {};
    } catch {
        return {};
    }
}
let draftPersistTimer: ReturnType<typeof setTimeout> | undefined;
function persistDraftsDebounced(drafts: Record<string, string>): void {
    if (draftPersistTimer) clearTimeout(draftPersistTimer);
    draftPersistTimer = setTimeout(() => {
        try {
            localStorage.setItem(DRAFTS_KEY, JSON.stringify(drafts));
        } catch {
            /* ignore quota */
        }
    }, 400);
}

function isAutoThreadTitle(title?: string): boolean {
    return /^(新会话(?:\s*\d+)?|新话题)$/.test((title ?? '').trim());
}

function buildIntentTitle(input: string): string {
    const cleaned = input
        .split('\n')
        .filter((line) => !line.trimStart().startsWith('>'))
        .join(' ')
        .replace(/```[\s\S]*?```/g, ' ')
        .replace(/`([^`]+)`/g, '$1')
        .replace(/!\[[^\]]*]\([^)]*\)/g, ' ')
        .replace(/\[[^\]]+]\([^)]*\)/g, (m) => m.replace(/\[|\]\([^)]*\)/g, ''))
        .replace(/[@/][\p{L}\p{N}_-]+/gu, ' ')
        .replace(/[#*_~>|()[\]{}"'“”‘’]+/g, ' ')
        .replace(/\s+/g, ' ')
        .trim();
    if (!cleaned) return '';
    const withoutPolitePrefix = cleaned.replace(/^(请|帮我|麻烦|能否|可以|希望|我想|我要|帮忙|请帮我)\s*/u, '').trim() || cleaned;
    const stop = withoutPolitePrefix.search(/[。！？!?；;，,]/u);
    const firstClause = stop > 0 ? withoutPolitePrefix.slice(0, stop) : withoutPolitePrefix;
    const compact = firstClause.trim();
    const hasCjk = /[\u4e00-\u9fff]/.test(compact);
    if (hasCjk) return compact.slice(0, 18);
    return compact.split(/\s+/).slice(0, 6).join(' ').slice(0, 48);
}

// 本轮编排计划（对齐 Pilot OrchestratorStatus）：谁发言、为何被选、是否并行。
export interface OrchestratorPlan {
    roundId: string;
    parallel: boolean;
    // 多 agent 协作：task=本轮聚焦点，dependsOn=依赖的上游 agentId（用于工单可视化）。
    // reactive=自由讨论里被 @ 触发追加的反应 turn（UI 标「↩ 回应」+ 预算进度）。
    turns: { agentId: string; displayName: string; reason?: string; task?: string; dependsOn?: string[]; reactive?: boolean }[];
    active: boolean;
}

interface TopicState {
    rooms: TopicRoom[];
    roles: RoleDef[];
    threadsByRoom: Record<string, TopicThread[]>;
    messagesByTopic: Record<string, TopicMessage[]>;
    repliesByParent: Record<string, TopicMessage[]>;
    planByTopic: Record<string, OrchestratorPlan | undefined>;
    // 回合等待态（对齐后端 RoundWaiting）：topicId → 正在等待人工选择的回合 + 消息。
    // 只有 message.messageId === waitingMessageId 的选择卡才允许点击恢复，避免点击其它/进行中回合的选项触发后端 409。
    waitingByTopic: Record<string, { roundId: string; waitingMessageId: string } | undefined>;
    // 文件 tab：文档（markdown）与制品（html）按 room/topic 缓存。
    documentsByRoom: Record<string, TopicDoc[]>;
    documentsByTopic: Record<string, TopicDoc[]>;
    artifactsByTopic: Record<string, TopicArtifact[]>;
    artifactsByRoom: Record<string, TopicArtifact[]>;
    // 开发 tab：按 topic 缓存开发会话（null = 已查询但无）。
    devSessionByTopic: Record<string, DevSession | null>;
    currentRoomId?: string;
    currentTopicId?: string;
    loadingRooms: boolean;
    loadingMessages: boolean;
    sending: boolean;
    // Mode A 编排中：本机 bridge 选角阶段（云端 sending 在 HTTP 返回后即结束，但 bridge 选角 LLM 还要 1-5s）。
    // 用于「正在挑选发言者…」即时占位，弥补这段空档，对齐 Pilot orchestrator.thinking 的即时性。
    orchestratingByTopic: Record<string, boolean>;
    // 选择卡答题锁定（对齐 Pilot choiceAnswersByMessage）：messageId → blockIndex → 选中值。
    choiceAnswersByMessage: Record<string, Record<number, string[]>>;
    // 输入草稿：topicId → 未发送文本（切话题/刷新保留，发送成功后清空）。
    draftByTopic: Record<string, string>;
    // HTML 预览全局态（消息「预览 HTML」原始 ```html 块，尚未登记为 artifact 时用简单 Modal）。
    artifactPreview: { title: string; html: string } | null;
    // 产物预览抽屉（对齐 Pilot ArtifactPreviewDrawer）：已登记 artifact 用 id 打开，支持 iframe/源码/元数据/版本切换/pin/删除。
    previewArtifactId: string | null;
    // 输入框预填种子（对齐 Pilot composerSeed）：「继续迭代」时预填文案 + 附带 artifact，下一轮进入版本迭代。
    composerSeed: { text: string; token: number; attachArtifacts?: { artifactId: string; title: string }[] } | null;
    // 开发 tab：是否全屏（覆盖中栏）。
    ideFullscreen: boolean;
    streamHandle: { close: () => void } | null;
    preferences: TopicPreferences;
    view: TopicViewSettings;

    loadRooms: () => Promise<void>;
    loadRoles: () => Promise<void>;
    selectRoom: (roomId: string) => Promise<void>;
    selectTopic: (topicId: string) => Promise<void>;
    closeTopicView: (topicId?: string) => void;
    createRoom: (input: { name: string; description?: string; icon?: string; workdir?: string; defaultMode?: TopicRoomMode; defaultProvider?: string; members?: TopicRoom['members'] }) => Promise<TopicRoom>;
    createThread: (roomId: string, title: string) => Promise<TopicThread>;
    autoTitleThreadFromIntent: (topicId: string, intent: string) => Promise<void>;
    deleteThread: (roomId: string, topicId: string) => Promise<void>;
    sendMessage: (topicId: string, content: string, opts?: { parentMessageId?: string; resumeFromMessageId?: string; mode?: string; mentionAgentIds?: string[]; mentionedUserIds?: string[]; attachedArtifactIds?: string[]; skills?: string[]; attachedDocIds?: string[]; attachedFiles?: { name: string; content: string }[]; choiceBlockIndex?: number; choiceValues?: string[] }) => Promise<void>;
    setOrchestrating: (topicId: string, v: boolean) => void;
    // Mode A 本地优先回显：驱动方前端直接用 bridge 流即时渲染（绕过云端往返），云端持久化异步进行。
    applyLocalTurnEvent: (topicId: string, evt: Record<string, unknown>) => void;
    addLocalAgentPlaceholder: (info: { messageId: string; topicId: string; agentId: string; agentDisplayName?: string; selectionReason?: string; roundId: string; parentMessageId?: string }) => void;
    appendSystemMessage: (topicId: string, content: string) => Promise<void>;
    toggleReaction: (messageId: string, emoji: string) => Promise<void>;
    loadThreadReplies: (parentMessageId: string) => Promise<void>;
    abort: (topicId: string) => Promise<void>;

    // 频道管理（对齐 Pilot RoomList）
    updateRoom: (roomId: string, patch: Partial<TopicRoom>) => Promise<void>;
    replaceRoom: (room: TopicRoom) => void;
    setRoomStatus: (roomId: string, status: string) => Promise<void>;
    setRoomTags: (roomId: string, tags: string[]) => Promise<void>;
    pinRoom: (roomId: string, pinned: boolean) => Promise<void>;
    archiveRoom: (roomId: string) => Promise<void>;
    restoreRoom: (roomId: string) => Promise<void>;
    deleteRoom: (roomId: string) => Promise<void>;
    removeCollaborator: (roomId: string, userId: string) => Promise<void>;
    addCollaborator: (roomId: string, collaborator: Partial<TopicRoom['collaborators'][number]>) => Promise<TopicRoom>;
    addRoleToRoom: (roomId: string, role: RoleDef) => Promise<void>;
    removeRoleFromRoom: (roomId: string, agentId: string) => Promise<void>;
    bulkRooms: (ids: string[], op: 'archive' | 'restore' | 'delete') => Promise<void>;
    patchPreferences: (patch: Partial<TopicPreferences>) => void;
    cacheProviderDefaults: (probes: Record<string, ProviderProbe>) => void;
    setView: (patch: Partial<TopicViewSettings>) => void;

    // 文件 tab（文档 + 制品）
    loadRoomDocuments: (roomId: string) => Promise<void>;
    loadTopicDocuments: (topicId: string) => Promise<void>;
    createDocument: (topicId: string, body: Partial<TopicDoc>) => Promise<TopicDoc>;
    updateDocument: (docId: string, patch: Partial<TopicDoc>) => Promise<void>;
    deleteDocument: (docId: string) => Promise<void>;
    loadRoomArtifacts: (roomId: string) => Promise<void>;
    loadTopicArtifacts: (topicId: string) => Promise<void>;
    createArtifact: (topicId: string, body: { title: string; html?: string; storageKey?: string; workdirPath?: string; entryFile?: string; sourceMessageId?: string }) => Promise<TopicArtifact>;

    // 选择卡 / HTML 预览
    markChoiceAnswered: (messageId: string, blockIndex: number, values: string[]) => void;
    setDraft: (topicId: string, text: string) => void;
    clearDraft: (topicId: string) => void;
    openArtifactPreview: (title: string, html: string) => void;
    closeArtifactPreview: () => void;
    // 产物预览抽屉（已登记 artifact）：按 id 打开/关闭 + pin/删除/另存为文档。
    openArtifactDrawer: (artifactId: string) => void;
    closeArtifactDrawer: () => void;
    pinArtifact: (artifactId: string, pinned: boolean) => Promise<void>;
    removeArtifact: (artifactId: string) => Promise<void>;
    saveArtifactAsDocument: (artifactId: string) => Promise<void>;
    // artifact 卡片动作（对齐 Pilot ArtifactCard）：浏览器打开 / 继续迭代（预填输入框 + 附带产物）。
    openArtifactInBrowser: (artifactId: string) => Promise<void>;
    iterateArtifact: (artifactId: string) => void;
    clearComposerSeed: () => void;

    // 开发 tab
    setIdeFullscreen: (v: boolean) => void;
    loadDevSession: (topicId: string) => Promise<void>;
    ensureDevSession: (topicId: string, roomId: string, repoPath: string, mode: DevUnitMode) => Promise<DevSession | null>;
    addDevUnit: (topicId: string, repoPath: string, mode: DevUnitMode) => Promise<void>;
    switchDevUnitMode: (devSessionId: string, unitId: string, mode: DevUnitMode) => Promise<void>;
    upsertDevUnit: (devSessionId: string, unit: DevWorkUnit) => Promise<void>;
}

function findArtifact(get: () => TopicState, artifactId: string): TopicArtifact | undefined {
    return Object.values(get().artifactsByTopic).flat().find((a) => a.artifactId === artifactId)
        ?? Object.values(get().artifactsByRoom).flat().find((a) => a.artifactId === artifactId);
}

function upsertMessage(list: TopicMessage[], msg: Partial<TopicMessage> & { messageId: string }): TopicMessage[] {
    const idx = list.findIndex((m) => m.messageId === msg.messageId);
    if (idx >= 0) {
        const next = list.slice();
        next[idx] = { ...next[idx], ...msg };
        return next;
    }
    return [...list, msg as TopicMessage];
}

function replaceMessageReactions(list: TopicMessage[], messageId: string, reactions: TopicMessage['reactions']): TopicMessage[] {
    const idx = list.findIndex((m) => m.messageId === messageId);
    if (idx < 0) return list;
    const next = list.slice();
    next[idx] = { ...next[idx], reactions };
    return next;
}

export const useTopicStore = create<TopicState>((set, get) => ({
    rooms: [],
    roles: [],
    threadsByRoom: {},
    messagesByTopic: {},
    repliesByParent: {},
    planByTopic: {},
    waitingByTopic: {},
    documentsByRoom: {},
    documentsByTopic: {},
    artifactsByTopic: {},
    artifactsByRoom: {},
    choiceAnswersByMessage: {},
    draftByTopic: loadDrafts(),
    artifactPreview: null,
    previewArtifactId: null,
    composerSeed: null,
    devSessionByTopic: {},
    loadingRooms: false,
    loadingMessages: false,
    sending: false,
    orchestratingByTopic: {},
    ideFullscreen: false,
    streamHandle: null,
    preferences: loadPrefs(),
    view: loadView(),

    loadRooms: async () => {
        set({ loadingRooms: true });
        try {
            const { items } = await topicApi.listRooms();
            set({ rooms: items });
        } finally {
            set({ loadingRooms: false });
        }
    },

    loadRoles: async () => {
        try {
            const { items } = await topicApi.listRoles();
            set({ roles: items });
        } catch {
            /* roles optional */
        }
    },

    selectRoom: async (roomId) => {
        set({ currentRoomId: roomId });
        const { items } = await topicApi.listThreads(roomId);
        set((s) => {
            const preferences = seedTopicModels(s.preferences, items);
            persistPrefs(preferences);
            return {
                threadsByRoom: { ...s.threadsByRoom, [roomId]: items },
                preferences,
            };
        });
        // 自动选中第一个话题
        if (items.length > 0) {
            await get().selectTopic(items[0].topicId);
        } else {
            set({ currentTopicId: undefined });
        }
    },

    selectTopic: async (topicId) => {
        // 关闭旧流（close() 会 abort 旧 SSE 的 AbortController，连带停掉它的重连循环）。
        get().streamHandle?.close();
        // 切话题：清空「本地已驱动」标记（重新从云端拉取后以云端为准）。
        locallyDriven.clear();
        set({ currentTopicId: topicId, loadingMessages: true, streamHandle: null });
        try {
            const { items } = await topicApi.listMessages(topicId, { limit: 100 });
            // 快速连续切话题：await 期间用户已切走时丢弃本次结果，避免把旧话题数据塞进/覆盖当前态。
            if (get().currentTopicId !== topicId) return;
            set((s) => ({ messagesByTopic: { ...s.messagesByTopic, [topicId]: items } }));
            // 加载本话题已有 HTML 产物（驱动历史消息的内联 artifact 卡片）。
            void get().loadTopicArtifacts(topicId).catch(() => {});
        } finally {
            if (get().currentTopicId === topicId) set({ loadingMessages: false });
        }
        // 已切走则不再开流（否则会泄漏一个无人关闭的 SSE 连接）。
        if (get().currentTopicId !== topicId) return;
        // 打开 SSE（断线自愈：重连成功后重拉消息 + 产物对账，弥补断流期间丢失的事件）
        const handle = openTopicStream(topicId, {
            onEvent: (evt) => applySse(set, topicId, evt),
            onOpen: (reconnected) => {
                if (!reconnected) return;
                void topicApi
                    .listMessages(topicId, { limit: 100 })
                    .then(({ items }) => {
                        if (get().currentTopicId === topicId) set((s) => ({ messagesByTopic: { ...s.messagesByTopic, [topicId]: items } }));
                    })
                    .catch(() => {});
                // 断流期间可能错过 artifact.created/updated，重连后一并重拉产物列表。
                void get().loadTopicArtifacts(topicId).catch(() => {});
            },
        });
        // 安装前再次校验 + 关掉可能在 await 期间被其它 selectTopic 装上的残留流。
        if (get().currentTopicId !== topicId) {
            handle.close();
            return;
        }
        get().streamHandle?.close();
        set({ streamHandle: handle });
    },

    closeTopicView: (topicId) => {
        if (topicId && get().currentTopicId !== topicId) return;
        get().streamHandle?.close();
        locallyDriven.clear();
        set({ currentTopicId: undefined, loadingMessages: false, streamHandle: null });
    },

    createRoom: async (input) => {
        const room = await topicApi.createRoom(input);
        set((s) => ({ rooms: [room, ...s.rooms] }));
        return room;
    },

    createThread: async (roomId, title) => {
        const thread = await topicApi.createThread(roomId, { title });
        set((s) => {
            const preferences = seedTopicModels(s.preferences, [thread]);
            persistPrefs(preferences);
            return {
                threadsByRoom: { ...s.threadsByRoom, [roomId]: [thread, ...(s.threadsByRoom[roomId] ?? [])] },
                preferences,
            };
        });
        return thread;
    },

    autoTitleThreadFromIntent: async (topicId, intent) => {
        const title = buildIntentTitle(intent);
        if (!title) return;
        const state = get();
        let roomId = '';
        let thread: TopicThread | undefined;
        for (const [rid, list] of Object.entries(state.threadsByRoom)) {
            const found = list.find((t) => t.topicId === topicId);
            if (found) {
                roomId = rid;
                thread = found;
                break;
            }
        }
        if (!roomId || !thread || !isAutoThreadTitle(thread.title)) return;
        const optimistic = { ...thread, title, updatedAt: new Date().toISOString() };
        set((s) => ({
            threadsByRoom: {
                ...s.threadsByRoom,
                [roomId]: (s.threadsByRoom[roomId] ?? []).map((t) => (t.topicId === topicId ? optimistic : t)),
            },
        }));
        try {
            const saved = await topicApi.patchThread(topicId, { title });
            set((s) => ({
                threadsByRoom: {
                    ...s.threadsByRoom,
                    [roomId]: (s.threadsByRoom[roomId] ?? []).map((t) => (t.topicId === topicId ? saved : t)),
                },
            }));
        } catch {
            // 标题生成是辅助体验，失败不阻塞消息发送。
        }
    },

    deleteThread: async (roomId, topicId) => {
        await topicApi.deleteThread(topicId);
        // 删除话题：连带清理该话题的所有缓存，避免孤立数据长期堆积（内存泄漏）。
        set((s) => {
            const parentIds = (s.messagesByTopic[topicId] ?? []).map((m) => m.messageId);
            const messagesByTopic = { ...s.messagesByTopic };
            delete messagesByTopic[topicId];
            const planByTopic = { ...s.planByTopic };
            delete planByTopic[topicId];
            const artifactsByTopic = { ...s.artifactsByTopic };
            delete artifactsByTopic[topicId];
            const documentsByTopic = { ...s.documentsByTopic };
            delete documentsByTopic[topicId];
            const devSessionByTopic = { ...s.devSessionByTopic };
            delete devSessionByTopic[topicId];
            const orchestratingByTopic = { ...s.orchestratingByTopic };
            delete orchestratingByTopic[topicId];
            const repliesByParent = { ...s.repliesByParent };
            for (const pid of parentIds) delete repliesByParent[pid];
            const draftByTopic = { ...s.draftByTopic };
            delete draftByTopic[topicId];
            const modelByTopic = { ...(s.preferences.modelByTopic ?? {}) };
            delete modelByTopic[topicId];
            persistDraftsDebounced(draftByTopic);
            const preferences = { ...s.preferences, modelByTopic };
            persistPrefs(preferences);
            return {
                threadsByRoom: { ...s.threadsByRoom, [roomId]: (s.threadsByRoom[roomId] ?? []).filter((t) => t.topicId !== topicId) },
                messagesByTopic,
                planByTopic,
                artifactsByTopic,
                documentsByTopic,
                devSessionByTopic,
                orchestratingByTopic,
                repliesByParent,
                draftByTopic,
                preferences,
            };
        });
        if (get().currentTopicId === topicId) {
            get().streamHandle?.close();
            const rest = get().threadsByRoom[roomId] ?? [];
            set({ streamHandle: null });
            if (rest.length > 0) await get().selectTopic(rest[0].topicId);
            else set({ currentTopicId: undefined });
        }
    },

    sendMessage: async (topicId, content, opts) => {
        const authorName = useCurrentUserStore.getState().user?.username;
        set({ sending: true });
        try {
            const res = await topicApi.sendMessage(topicId, {
                content,
                parentMessageId: opts?.parentMessageId,
                resumeFromMessageId: opts?.resumeFromMessageId,
                mode: opts?.mode,
                mentionAgentIds: opts?.mentionAgentIds,
                mentionedUserIds: opts?.mentionedUserIds,
                attachedArtifactIds: opts?.attachedArtifactIds,
                skills: opts?.skills,
                attachedDocIds: opts?.attachedDocIds,
                choiceBlockIndex: opts?.choiceBlockIndex,
                choiceValues: opts?.choiceValues,
                authorName,
            });
            const parentMessageId = res.message.parentMessageId;
            if (parentMessageId) {
                set((s) => ({
                    repliesByParent: {
                        ...s.repliesByParent,
                        [parentMessageId]: upsertMessage(s.repliesByParent[parentMessageId] ?? [], res.message),
                    },
                }));
            } else {
                set((s) => ({
                    messagesByTopic: {
                        ...s.messagesByTopic,
                        [topicId]: upsertMessage(s.messagesByTopic[topicId] ?? [], res.message),
                    },
                }));
            }
            // 发送成功后即时更新 lastActivityAt，使「最近活跃」排序实时反映，无需刷新。
            const now = new Date().toISOString();
            const allThreads = get().threadsByRoom;
            let activeRoomId: string | undefined;
            for (const [rid, threads] of Object.entries(allThreads)) {
                if (threads.some((t) => t.topicId === topicId)) { activeRoomId = rid; break; }
            }
            if (!activeRoomId) activeRoomId = get().currentRoomId;
            if (activeRoomId) {
                set((s) => ({ rooms: s.rooms.map((r) => r.roomId === activeRoomId ? { ...r, lastActivityAt: now } : r) }));
            }
            // Mode A：发送方驱动本机 bridge 执行编排，事件回灌云端→SSE 广播回来。
            if (res.plan.turns.length > 0 || res.plan.needsBridgeOrchestrate) {
                if (isBridgeAvailable()) {
                    // 立刻进入「编排中」占位，直到首个 agent 占位消息出现（activeCount>0）或本轮结束。
                    set((s) => ({ orchestratingByTopic: { ...s.orchestratingByTopic, [topicId]: true } }));
                    const provider = findThreadProvider(get(), topicId);
                    const modelOverrides = buildTopicModelOverrides(res.plan, provider, get().preferences.modelByTopic?.[topicId]);
                    // 本地附件文件作为上下文：就地注入计划各 turn 后再交给 bridge 执行（仅本端、不落库）。
                    const planForRun = opts?.attachedFiles?.length ? injectFileContext(res.plan, opts.attachedFiles) : res.plan;
                    runPlan(topicId, res.roundId, planForRun, {
                        parentMessageId: opts?.parentMessageId,
                        modelByProvider: modelOverrides,
                        // 本地优先回显：bridge 的每条事件即时渲染，云端持久化异步进行。
                        onPlaceholder: (info) => get().addLocalAgentPlaceholder(info),
                        onLocalEvent: (tid, evt) => get().applyLocalTurnEvent(tid, evt),
                    })
                        .catch((e) => {
                            antdMessage.error(e instanceof Error ? e.message : 'AI 执行失败');
                        })
                        .finally(() => {
                            set((s) => ({ orchestratingByTopic: { ...s.orchestratingByTopic, [topicId]: false } }));
                        });
                } else {
                    antdMessage.info('当前为网页模式，AI 回复需在桌面客户端中触发（已记录你的消息）');
                }
            }
        } catch (e) {
            // 发送失败：明确反馈并向上抛出，让输入框保留草稿以便重试。
            antdMessage.error(e instanceof Error ? e.message : '消息发送失败，请重试');
            throw e;
        } finally {
            set({ sending: false });
        }
    },

    setOrchestrating: (topicId, v) => {
        set((s) => ({ orchestratingByTopic: { ...s.orchestratingByTopic, [topicId]: v } }));
    },

    // 即时渲染本机 bridge 的一条事件（标记该消息为本地驱动，云端 echo 会被去重）。
    applyLocalTurnEvent: (topicId, evt) => {
        const id = evt.messageId as string | undefined;
        if (id) locallyDriven.add(id);
        applyEvent(set, topicId, evt as SseEvent);
    },
    // 拿到云端占位 messageId 后，立刻在本地建占位消息（不等云端 SSE echo），消息瞬间出现。
    addLocalAgentPlaceholder: (info) => {
        locallyDriven.add(info.messageId);
        const msg = {
            messageId: info.messageId,
            topicId: info.topicId,
            roomId: '',
            role: 'agent' as const,
            agentId: info.agentId,
            agentDisplayName: info.agentDisplayName,
            selectionReason: info.selectionReason,
            content: '',
            toolCalls: [],
            status: 'streaming' as const,
            roundId: info.roundId,
            parentMessageId: info.parentMessageId ?? null,
            replyCount: 0,
            reactions: [],
            createdAt: new Date().toISOString(),
            updatedAt: new Date().toISOString(),
        } as TopicMessage;
        if (info.parentMessageId) {
            set((s) => ({ repliesByParent: { ...s.repliesByParent, [info.parentMessageId as string]: upsertMessage(s.repliesByParent[info.parentMessageId as string] ?? [], msg) } }));
        } else {
            set((s) => ({ messagesByTopic: { ...s.messagesByTopic, [info.topicId]: upsertMessage(s.messagesByTopic[info.topicId] ?? [], msg) } }));
        }
    },
    appendSystemMessage: async (topicId, content) => {
        const now = new Date().toISOString();
        const localId = `local-system-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
        const localMsg = {
            messageId: localId,
            topicId,
            roomId: '',
            role: 'system' as const,
            content,
            toolCalls: [],
            status: 'completed' as const,
            parentMessageId: null,
            replyCount: 0,
            reactions: [],
            createdAt: now,
            updatedAt: now,
        } as TopicMessage;
        set((s) => ({ messagesByTopic: { ...s.messagesByTopic, [topicId]: [...(s.messagesByTopic[topicId] ?? []), localMsg] } }));
        try {
            const saved = await topicApi.appendSystemMessage(topicId, { content });
            set((s) => ({
                messagesByTopic: {
                    ...s.messagesByTopic,
                    [topicId]: upsertMessage((s.messagesByTopic[topicId] ?? []).filter((m) => m.messageId !== localId), saved),
                },
            }));
        } catch (e) {
            set((s) => ({
                messagesByTopic: {
                    ...s.messagesByTopic,
                    [topicId]: (s.messagesByTopic[topicId] ?? []).filter((m) => m.messageId !== localId),
                },
            }));
            antdMessage.error(e instanceof Error ? e.message : '系统消息保存失败');
            throw e;
        }
    },

    toggleReaction: async (messageId, emoji) => {
        const { reactions } = await topicApi.toggleReaction(messageId, emoji);
        set((s) => ({
            messagesByTopic: Object.fromEntries(
                Object.entries(s.messagesByTopic).map(([topicId, messages]) => [
                    topicId,
                    replaceMessageReactions(messages, messageId, reactions),
                ]),
            ),
            repliesByParent: Object.fromEntries(
                Object.entries(s.repliesByParent).map(([parentId, replies]) => [
                    parentId,
                    replaceMessageReactions(replies, messageId, reactions),
                ]),
            ),
        }));
        // SSE message.reaction 仍用于同步其他在线用户，并以服务端结果做最终对账。
    },

    loadThreadReplies: async (parentMessageId) => {
        const { items } = await topicApi.listThreadReplies(parentMessageId);
        set((s) => ({ repliesByParent: { ...s.repliesByParent, [parentMessageId]: items } }));
    },

    abort: async (topicId) => {
        const hide = antdMessage.loading('正在中止当前回合…', 0);
        try {
            // 本机 bridge：网页模式下不可用，best-effort 忽略其错误。
            await abortTopicRound(topicId).catch(() => {});
            // 云端中止：失败要让用户知道（否则会以为卡死而反复点击）。
            await topicApi.abortTurn(topicId);
            // 立即把本地 streaming/pending 消息标为 aborted，不等 SSE echo，
            // 确保 activeCount 归零、inflight 立刻释放，输入框可以继续发送。
            set((s) => {
                const list = s.messagesByTopic[topicId] ?? [];
                const updated = list.map((m) =>
                    m.status === 'streaming' || m.status === 'pending'
                        ? { ...m, status: 'aborted' as const }
                        : m,
                );
                return {
                    messagesByTopic: { ...s.messagesByTopic, [topicId]: updated },
                    planByTopic: { ...s.planByTopic, [topicId]: undefined },
                    orchestratingByTopic: { ...s.orchestratingByTopic, [topicId]: false },
                };
            });
            hide();
            antdMessage.success('已中止当前回合');
        } catch (e) {
            hide();
            antdMessage.error(e instanceof Error ? e.message : '中止失败，请重试');
        }
    },

    updateRoom: async (roomId, patch) => {
        const room = await topicApi.patchRoom(roomId, patch);
        set((s) => ({ rooms: s.rooms.map((r) => (r.roomId === roomId ? room : r)) }));
    },
    replaceRoom: (room) => {
        set((s) => ({ rooms: s.rooms.map((r) => (r.roomId === room.roomId ? room : r)) }));
    },
    setRoomStatus: async (roomId, status) => {
        await get().updateRoom(roomId, { status } as Partial<TopicRoom>);
    },
    setRoomTags: async (roomId, tags) => {
        await get().updateRoom(roomId, { tags } as Partial<TopicRoom>);
    },
    pinRoom: async (roomId, pinned) => {
        if (pinned) await topicApi.pinRoom(roomId);
        else await topicApi.unpinRoom(roomId);
        await get().loadRooms();
    },
    archiveRoom: async (roomId) => {
        await get().updateRoom(roomId, { status: 'archived', archived: true } as Partial<TopicRoom>);
    },
    restoreRoom: async (roomId) => {
        await get().updateRoom(roomId, { status: 'active', archived: false } as Partial<TopicRoom>);
    },
    deleteRoom: async (roomId) => {
        await topicApi.deleteRoom(roomId);
        set((s) => ({ rooms: s.rooms.filter((r) => r.roomId !== roomId) }));
        if (get().currentRoomId === roomId) {
            get().streamHandle?.close();
            set({ currentRoomId: undefined, currentTopicId: undefined, streamHandle: null });
        }
    },
    removeCollaborator: async (roomId, userId) => {
        const room = await topicApi.removeCollaborator(roomId, userId);
        set((s) => ({ rooms: s.rooms.map((r) => (r.roomId === roomId ? room : r)) }));
    },
    addCollaborator: async (roomId, collaborator) => {
        const room = await topicApi.addCollaborator(roomId, collaborator);
        set((s) => ({ rooms: s.rooms.map((r) => (r.roomId === roomId ? room : r)) }));
        return room;
    },
    addRoleToRoom: async (roomId, role) => {
        const room = await topicApi.addMember(roomId, {
            roleDefId: role.roleDefId,
            displayName: role.name,
            avatar: role.avatar,
            toolPolicy: role.defaultToolPolicy,
            isCustom: false,
        });
        set((s) => ({ rooms: s.rooms.map((r) => (r.roomId === roomId ? room : r)) }));
    },
    removeRoleFromRoom: async (roomId, agentId) => {
        const room = await topicApi.removeMember(roomId, agentId);
        set((s) => ({ rooms: s.rooms.map((r) => (r.roomId === roomId ? room : r)) }));
    },
    bulkRooms: async (ids, op) => {
        for (const id of ids) {
            try {
                if (op === 'archive') await get().archiveRoom(id);
                else if (op === 'restore') await get().restoreRoom(id);
                else await get().deleteRoom(id);
            } catch {
                /* 跳过失败项，继续批量 */
            }
        }
    },
    patchPreferences: (patch) => {
        set((s) => {
            const next = { ...s.preferences, ...patch };
            persistPrefs(next);
            return { preferences: next };
        });
    },
    cacheProviderDefaults: (probes) => {
        set((s) => {
            const next = {
                ...s.preferences,
                providerDefaultModels: buildProviderDefaultModels(probes),
            };
            const preferences = seedTopicModels(next, Object.values(s.threadsByRoom).flat());
            persistPrefs(preferences);
            return { preferences };
        });
    },
    setView: (patch) => {
        set((s) => {
            const next = { ...s.view, ...patch };
            try {
                localStorage.setItem(VIEW_KEY, JSON.stringify(next));
            } catch {
                /* ignore quota */
            }
            return { view: next };
        });
    },

    // ───────── 文件 tab：文档 + 制品 ─────────
    loadRoomDocuments: async (roomId) => {
        const { items } = await topicApi.listRoomDocs(roomId);
        set((s) => ({ documentsByRoom: { ...s.documentsByRoom, [roomId]: items } }));
    },
    loadTopicDocuments: async (topicId) => {
        const { items } = await topicApi.listTopicDocs(topicId);
        set((s) => ({ documentsByTopic: { ...s.documentsByTopic, [topicId]: items } }));
    },
    createDocument: async (topicId, body) => {
        const doc = await topicApi.createDoc(topicId, body);
        // 刷新所在 room 的文档缓存（文件 tab 按 room 展示）
        const roomId = doc.roomId;
        if (roomId) await get().loadRoomDocuments(roomId);
        return doc;
    },
    updateDocument: async (docId, patch) => {
        const doc = await topicApi.patchDoc(docId, patch);
        const replace = (list: TopicDoc[]) => list.map((d) => (d.docId === docId ? doc : d));
        set((s) => ({
            documentsByRoom: Object.fromEntries(Object.entries(s.documentsByRoom).map(([k, v]) => [k, replace(v)])),
            documentsByTopic: Object.fromEntries(Object.entries(s.documentsByTopic).map(([k, v]) => [k, replace(v)])),
        }));
    },
    deleteDocument: async (docId) => {
        await topicApi.deleteDoc(docId);
        const drop = (list: TopicDoc[]) => list.filter((d) => d.docId !== docId);
        set((s) => ({
            documentsByRoom: Object.fromEntries(Object.entries(s.documentsByRoom).map(([k, v]) => [k, drop(v)])),
            documentsByTopic: Object.fromEntries(Object.entries(s.documentsByTopic).map(([k, v]) => [k, drop(v)])),
        }));
    },
    loadRoomArtifacts: async (roomId) => {
        const { items } = await topicApi.listArtifactsByRoom(roomId);
        set((s) => ({ artifactsByRoom: { ...s.artifactsByRoom, [roomId]: items } }));
    },
    loadTopicArtifacts: async (topicId) => {
        const { items } = await topicApi.listArtifactsByTopic(topicId);
        set((s) => ({ artifactsByTopic: { ...s.artifactsByTopic, [topicId]: items } }));
    },
    createArtifact: async (topicId, body) => {
        const art = await topicApi.createArtifact(topicId, body);
        if (art.roomId) await get().loadRoomArtifacts(art.roomId).catch(() => {});
        return art;
    },

    markChoiceAnswered: (messageId, blockIndex, values) =>
        set((s) => ({
            choiceAnswersByMessage: {
                ...s.choiceAnswersByMessage,
                [messageId]: { ...(s.choiceAnswersByMessage[messageId] ?? {}), [blockIndex]: values },
            },
        })),
    setDraft: (topicId, text) =>
        set((s) => {
            if ((s.draftByTopic[topicId] ?? '') === text) return {};
            const draftByTopic = { ...s.draftByTopic };
            if (text) draftByTopic[topicId] = text;
            else delete draftByTopic[topicId];
            persistDraftsDebounced(draftByTopic);
            return { draftByTopic };
        }),
    clearDraft: (topicId) =>
        set((s) => {
            if (s.draftByTopic[topicId] === undefined) return {};
            const draftByTopic = { ...s.draftByTopic };
            delete draftByTopic[topicId];
            persistDraftsDebounced(draftByTopic);
            return { draftByTopic };
        }),
    openArtifactPreview: (title, html) => set({ artifactPreview: { title, html } }),
    closeArtifactPreview: () => set({ artifactPreview: null }),

    openArtifactDrawer: (artifactId) => set({ previewArtifactId: artifactId }),
    closeArtifactDrawer: () => set({ previewArtifactId: null }),
    pinArtifact: async (artifactId, pinned) => {
        const art = await topicApi.patchArtifact(artifactId, { pinned });
        const replace = (list: TopicArtifact[]) => list.map((a) => (a.artifactId === artifactId ? art : a));
        set((s) => ({
            artifactsByTopic: Object.fromEntries(Object.entries(s.artifactsByTopic).map(([k, v]) => [k, replace(v)])),
            artifactsByRoom: Object.fromEntries(Object.entries(s.artifactsByRoom).map(([k, v]) => [k, replace(v)])),
        }));
    },
    removeArtifact: async (artifactId) => {
        await topicApi.deleteArtifact(artifactId);
        const drop = (list: TopicArtifact[]) => list.filter((a) => a.artifactId !== artifactId);
        set((s) => ({
            previewArtifactId: s.previewArtifactId === artifactId ? null : s.previewArtifactId,
            artifactsByTopic: Object.fromEntries(Object.entries(s.artifactsByTopic).map(([k, v]) => [k, drop(v)])),
            artifactsByRoom: Object.fromEntries(Object.entries(s.artifactsByRoom).map(([k, v]) => [k, drop(v)])),
        }));
    },
    // 把 HTML 产物源码另存为会话文档（前端组合：取源码 → createDocument，避免后端新增端点）。
    saveArtifactAsDocument: async (artifactId) => {
        const art = findArtifact(get, artifactId);
        if (!art) throw new Error('找不到该产物');
        const { html } = await topicApi.getArtifactSource(artifactId);
        if (!html) throw new Error('该产物暂无可保存的正文');
        await get().createDocument(art.topicId, {
            title: art.title || 'HTML 产物',
            content: '```html\n' + html + '\n```',
            sourceMessageId: art.sourceMessageId,
            deliverableType: 'html-artifact',
        });
        antdMessage.success('已保存到会话文件');
    },

    // 浏览器打开：优先打开本机 bridge 落盘的 HTML 文件；Web/历史数据再退回 blob。
    openArtifactInBrowser: async (artifactId) => {
        const artifact = Object.values(get().artifactsByTopic).flat().find((a) => a.artifactId === artifactId)
            ?? Object.values(get().artifactsByRoom).flat().find((a) => a.artifactId === artifactId);
        if (artifact?.workdirPath && artifact.entryFile && window.aicpDesktop?.openExternal) {
            const filePath = `${artifact.workdirPath.replace(/\/$/, '')}/${artifact.entryFile.replace(/^\//, '')}`;
            await window.aicpDesktop.openExternal(filePath);
            return;
        }
        const { html } = await topicApi.getArtifactSource(artifactId);
        if (!html) throw new Error('该产物暂无可打开的正文');
        const blob = new Blob([html], { type: 'text/html;charset=utf-8' });
        const url = URL.createObjectURL(blob);
        const win = window.open(url, '_blank', 'noopener,noreferrer');
        // 60s 后回收（给浏览器足够时间加载）
        setTimeout(() => URL.revokeObjectURL(url), 60_000);
        if (!win) throw new Error('浏览器拦截了新窗口，请允许弹窗');
    },
    // 继续迭代：关预览 + 预填输入框（附带本产物），下一轮发送进入版本迭代（对齐 Pilot iterateArtifact）。
    iterateArtifact: (artifactId) => {
        const cur = findArtifact(get, artifactId);
        if (!cur) return;
        set({
            artifactPreview: null,
            previewArtifactId: null,
            composerSeed: { text: '在此基础上调整：', token: Date.now(), attachArtifacts: [{ artifactId: cur.artifactId, title: cur.title }] },
        });
    },
    clearComposerSeed: () => set({ composerSeed: null }),

    setIdeFullscreen: (v) => set({ ideFullscreen: v }),

    // ───────── 开发 tab：DevSession（Mode A） ─────────
    loadDevSession: async (topicId) => {
        try {
            const ds = await topicApi.getDevSession(topicId);
            set((s) => ({ devSessionByTopic: { ...s.devSessionByTopic, [topicId]: ds } }));
        } catch {
            set((s) => ({ devSessionByTopic: { ...s.devSessionByTopic, [topicId]: null } }));
        }
    },
    ensureDevSession: async (topicId, _roomId, repoPath, mode) => {
        // 1) 云端建会话 + 单元 stub
        let ds = await topicApi.ensureDevSession(topicId, mode);
        // 2) worktree 模式：调本机 bridge 建 worktree，再把路径/分支回灌云端
        if (mode === 'worktree' && isBridgeAvailable() && repoPath) {
            const stub = ds.units[ds.units.length - 1];
            if (stub && !stub.worktreePath) {
                try {
                    const wt = await devBridge.ensureWorktree({ repoPath, roomId: ds.roomId, topicId, unitId: stub.unitId, mode });
                    ds = await topicApi.upsertDevUnit(ds.devSessionId, stub.unitId, {
                        ...stub,
                        repoPath,
                        worktreePath: wt.worktreePath,
                        branch: wt.branch,
                        baseBranch: wt.baseBranch,
                        status: 'idle',
                    });
                } catch (e) {
                    antdMessage.error(e instanceof Error ? e.message : '创建 worktree 失败');
                }
            }
        } else if (mode === 'inline' && isBridgeAvailable() && repoPath) {
            // inline：worktreePath 即 repoPath，补 branch
            const stub = ds.units[ds.units.length - 1];
            if (stub) {
                try {
                    const wt = await devBridge.ensureWorktree({ repoPath, roomId: ds.roomId, topicId, unitId: stub.unitId, mode });
                    ds = await topicApi.upsertDevUnit(ds.devSessionId, stub.unitId, { ...stub, repoPath, worktreePath: wt.worktreePath, branch: wt.branch, baseBranch: wt.baseBranch, status: 'idle' });
                } catch {
                    /* inline 失败不致命 */
                }
            }
        }
        set((s) => ({ devSessionByTopic: { ...s.devSessionByTopic, [topicId]: ds } }));
        return ds;
    },
    addDevUnit: async (topicId, repoPath, mode) => {
        const ds = await topicApi.addDevUnit(topicId, { repoPath, mode });
        set((s) => ({ devSessionByTopic: { ...s.devSessionByTopic, [topicId]: ds } }));
    },
    switchDevUnitMode: async (devSessionId, unitId, mode) => {
        const ds = await topicApi.switchDevUnitMode(devSessionId, unitId, mode);
        set((s) => ({ devSessionByTopic: { ...s.devSessionByTopic, [ds.topicId]: ds } }));
    },
    upsertDevUnit: async (devSessionId, unit) => {
        const ds = await topicApi.upsertDevUnit(devSessionId, unit.unitId, unit);
        set((s) => ({ devSessionByTopic: { ...s.devSessionByTopic, [ds.topicId]: ds } }));
    },
}));

// 把一条 SSE 事件归并进消息缓存。
// 本地优先渲染（Mode A 丝滑优化）：驱动方前端直接用本机 bridge 流即时渲染，
// 把这些 messageId 记为「本地已驱动」；云端 SSE 回来的同一条消息的增量事件直接跳过（去重，避免重复追加）。
const locallyDriven = new Set<string>();
// 云端 echo 中、对「本地已驱动」消息要跳过的增量事件类型（正文已由本地实时渲染）。
const SKIP_FOR_LOCAL = new Set(['message.appended', 'message.delta', 'message.thinking_delta', 'message.tool_use', 'message.tool_result']);

const pendingTextDeltas = new Map<string, { topicId: string; messageId: string; delta: string }>();
const pendingThinkingDeltas = new Map<string, { topicId: string; messageId: string; delta: string }>();
let deltaFlushScheduled = false;

function scheduleDeltaFlush(set: (fn: (s: TopicState) => Partial<TopicState>) => void): void {
    if (deltaFlushScheduled) return;
    deltaFlushScheduled = true;
    const flush = () => {
        deltaFlushScheduled = false;
        const text = [...pendingTextDeltas.values()];
        const thinking = [...pendingThinkingDeltas.values()];
        pendingTextDeltas.clear();
        pendingThinkingDeltas.clear();
        for (const item of text) {
            applyEvent(set, item.topicId, { type: 'message.delta', messageId: item.messageId, delta: item.delta, __flush: true });
        }
        for (const item of thinking) {
            applyEvent(set, item.topicId, { type: 'message.thinking_delta', messageId: item.messageId, delta: item.delta, __flush: true });
        }
    };
    if (typeof requestAnimationFrame === 'function') requestAnimationFrame(flush);
    else setTimeout(flush, 16);
}

function enqueueDelta(
    set: (fn: (s: TopicState) => Partial<TopicState>) => void,
    topicId: string,
    messageId: string,
    delta: string,
    kind: 'text' | 'thinking',
): void {
    const map = kind === 'text' ? pendingTextDeltas : pendingThinkingDeltas;
    const key = `${topicId}:${messageId}`;
    const prev = map.get(key);
    map.set(key, { topicId, messageId, delta: (prev?.delta ?? '') + delta });
    scheduleDeltaFlush(set);
}

function dropPendingDeltas(topicId: string, messageId: string): void {
    const key = `${topicId}:${messageId}`;
    pendingTextDeltas.delete(key);
    pendingThinkingDeltas.delete(key);
}

// 云端 SSE 入口：对本地已驱动消息的增量事件去重，其余照常应用（complete/failed 仍走，做权威对账）。
function applySse(
    set: (fn: (s: TopicState) => Partial<TopicState>) => void,
    topicId: string,
    evt: SseEvent,
): void {
    const id = evt.messageId as string | undefined;
    if (id && locallyDriven.has(id) && SKIP_FOR_LOCAL.has(evt.type)) return;
    applyEvent(set, topicId, evt);
}

// 实际的事件→store 归并逻辑（本地路径与云端路径共用）。
function applyEvent(
    set: (fn: (s: TopicState) => Partial<TopicState>) => void,
    topicId: string,
    evt: SseEvent,
): void {
    const type = evt.type;

    const patchList = (mut: (list: TopicMessage[]) => TopicMessage[]) =>
        set((s) => ({ messagesByTopic: { ...s.messagesByTopic, [topicId]: mut(s.messagesByTopic[topicId] ?? []) } }));

    const patchReplies = (mut: (list: TopicMessage[]) => TopicMessage[]) =>
        set((s) => {
            const next: Record<string, TopicMessage[]> = {};
            let changed = false;
            for (const [pid, arr] of Object.entries(s.repliesByParent)) {
                const updated = mut(arr);
                if (updated !== arr) {
                    next[pid] = updated;
                    changed = true;
                }
            }
            return changed ? { repliesByParent: { ...s.repliesByParent, ...next } } : {};
        });

    const patchAnywhere = (mut: (list: TopicMessage[]) => TopicMessage[]) => {
        patchList(mut);
        patchReplies(mut);
    };

    switch (type) {
        case 'message.appended': {
            const parentId = evt.parentMessageId as string | undefined;
            const msg = {
                messageId: evt.messageId as string,
                topicId,
                roomId: '',
                role: evt.role as TopicMessage['role'],
                agentId: evt.agentId as string | undefined,
                agentDisplayName: evt.agentDisplayName as string | undefined,
                selectionReason: evt.selectionReason as string | undefined,
                content: (evt.content as string) ?? '',
                toolCalls: [],
                attachedDocs: evt.attachedDocs as TopicMessage['attachedDocs'],
                status: evt.status as TopicMessage['status'],
                roundId: evt.roundId as string | undefined,
                parentMessageId: parentId ?? null,
                replyCount: 0,
                reactions: [],
                createdAt: new Date().toISOString(),
                updatedAt: new Date().toISOString(),
            } as TopicMessage;
            if (parentId) {
                set((s) => ({ repliesByParent: { ...s.repliesByParent, [parentId]: upsertMessage(s.repliesByParent[parentId] ?? [], msg) } }));
            } else {
                patchList((list) => upsertMessage(list, msg));
            }
            break;
        }
        case 'message.thinking_delta': {
            const id = evt.messageId as string;
            const delta = (evt.delta as string) ?? '';
            if (!evt.__flush) {
                enqueueDelta(set, topicId, id, delta, 'thinking');
                break;
            }
            patchAnywhere((list) => {
                let changed = false;
                const next = list.map((m) => {
                    if (m.messageId !== id) return m;
                    changed = true;
                    return { ...m, thinking: (m.thinking ?? '') + delta };
                });
                return changed ? next : list;
            });
            break;
        }
        case 'message.delta': {
            const id = evt.messageId as string;
            const delta = (evt.delta as string) ?? '';
            if (!evt.__flush) {
                enqueueDelta(set, topicId, id, delta, 'text');
                break;
            }
            patchAnywhere((list) => {
                let changed = false;
                const next = list.map((m) => {
                    if (m.messageId !== id) return m;
                    changed = true;
                    const nextContent = m.content + delta;
                    if (isModelUnavailableText(nextContent.slice(-800))) {
                        dropPendingDeltas(topicId, id);
                        return {
                            ...m,
                            content: '',
                            status: 'failed' as const,
                            error: normalizeModelUnavailableError(nextContent),
                        };
                    }
                    return { ...m, content: nextContent, status: 'streaming' as const };
                });
                return changed ? next : list;
            });
            break;
        }
        case 'message.tool_use': {
            const id = evt.messageId as string;
            patchAnywhere((list) => {
                let changed = false;
                const next = list.map((m) => {
                    if (m.messageId !== id) return m;
                    changed = true;
                    return { ...m, toolCalls: [...m.toolCalls, { toolUseId: evt.toolUseId as string, name: evt.name as string, input: evt.input }] };
                });
                return changed ? next : list;
            });
            break;
        }
        case 'message.tool_result': {
            const id = evt.messageId as string;
            patchAnywhere((list) => {
                let changed = false;
                const next = list.map((m) => {
                    if (m.messageId !== id) return m;
                    changed = true;
                    return {
                        ...m,
                        toolCalls: m.toolCalls.map((tc) =>
                            tc.toolUseId === evt.toolUseId ? { ...tc, result: { isError: evt.isError as boolean, preview: evt.preview as string } } : tc,
                        ),
                    };
                });
                return changed ? next : list;
            });
            break;
        }
        case 'message.complete': {
            const id = evt.messageId as string;
            dropPendingDeltas(topicId, id);
            const content = evt.content as string | undefined;
            patchAnywhere((list) => {
                let changed = false;
                const next = list.map((m) => {
                    if (m.messageId !== id) return m;
                    changed = true;
                    const nextContent = content ?? m.content;
                    if (m.status === 'failed') return m;
                    if (isModelUnavailableText(nextContent)) {
                        return {
                            ...m,
                            content: '',
                            status: 'failed' as const,
                            error: normalizeModelUnavailableError(nextContent),
                        };
                    }
                    return { ...m, status: 'completed' as const, ...(content ? { content } : {}) };
                });
                return changed ? next : list;
            });
            break;
        }
        case 'message.failed': {
            const id = evt.messageId as string;
            dropPendingDeltas(topicId, id);
            const status = evt.aborted ? 'aborted' : 'failed';
            const failureError = typeof evt.error === 'string' ? evt.error : undefined;
            patchAnywhere((list) => {
                let changed = false;
                const next = list.map((m) => {
                    if (m.messageId !== id) return m;
                    changed = true;
                    const modelUnavailable = !!failureError && isModelUnavailableText(failureError);
                    return {
                        ...m,
                        status: status as TopicMessage['status'],
                        error: modelUnavailable ? normalizeModelUnavailableError(failureError) : failureError,
                        ...(modelUnavailable ? { content: '' } : {}),
                    };
                });
                return changed ? next : list;
            });
            break;
        }
        case 'message.reaction': {
            const id = evt.messageId as string;
            const reactions = (evt.reactions as TopicMessage['reactions']) ?? [];
            patchAnywhere((list) => replaceMessageReactions(list, id, reactions));
            break;
        }
        case 'choice.answered': {
            const id = evt.messageId as string;
            const blockIndex = (evt.blockIndex as number) ?? 0;
            const values = (evt.values as string[]) ?? [];
            patchAnywhere((list) => {
                let changed = false;
                const next = list.map((m) => {
                    if (m.messageId !== id) return m;
                    changed = true;
                    const answers = (m.choiceAnswers ?? []).filter((a) => a.blockIndex !== blockIndex);
                    answers.push({
                        messageId: id,
                        blockIndex,
                        values,
                        userId: (evt.answeredBy as string) ?? '',
                        answeredAt: new Date((evt.at as number) ?? Date.now()).toISOString(),
                    });
                    return { ...m, choiceAnswers: answers };
                });
                return changed ? next : list;
            });
            set((s) => ({
                choiceAnswersByMessage: {
                    ...s.choiceAnswersByMessage,
                    [id]: { ...(s.choiceAnswersByMessage[id] ?? {}), [blockIndex]: values },
                },
            }));
            break;
        }
        case 'orchestrator.thinking': {
            // 编排「挑选发言者」阶段：观察者据此即时显示占位（发送方由本地 orchestratingByTopic 驱动）。
            set((s) => ({ orchestratingByTopic: { ...s.orchestratingByTopic, [topicId]: true } }));
            break;
        }
        case 'orchestrator.plan': {
            const turns = (evt.turns as { agentId: string; displayName: string; reason?: string; task?: string; dependsOn?: string[] }[]) ?? [];
            set((s) => ({
                planByTopic: {
                    ...s.planByTopic,
                    [topicId]: { roundId: (evt.roundId as string) ?? '', parallel: !!evt.parallel, turns, active: turns.length > 0 },
                },
                // 新回合开始：清掉上一回合残留的等待态（恢复后会复用同一 roundId 重新发计划）。
                waitingByTopic: { ...s.waitingByTopic, [topicId]: undefined },
            }));
            break;
        }
        case 'discussion.turns': {
            // 自由讨论反应裁决：把后端放行的反应 turn 增量追加到当前编排卡（区别于 orchestrator.plan 的整体替换）。
            const incoming = (evt.turns as { agentId: string; displayName: string; reason?: string; task?: string; dependsOn?: string[]; reactive?: boolean }[]) ?? [];
            if (incoming.length === 0) break;
            set((s) => {
                const prev = s.planByTopic[topicId];
                const base = prev?.turns ?? [];
                return {
                    planByTopic: {
                        ...s.planByTopic,
                        [topicId]: {
                            roundId: (evt.roundId as string) ?? prev?.roundId ?? '',
                            parallel: prev?.parallel ?? false,
                            turns: [...base, ...incoming.map((t) => ({ ...t, reactive: true }))],
                            active: true,
                        },
                    },
                };
            });
            break;
        }
        case 'round.complete': {
            set((s) => ({
                planByTopic: { ...s.planByTopic, [topicId]: undefined },
                orchestratingByTopic: { ...s.orchestratingByTopic, [topicId]: false },
                waitingByTopic: { ...s.waitingByTopic, [topicId]: undefined },
            }));
            break;
        }
        case 'round.paused': {
            const waitingMessageId = (evt.waitingMessageId as string) ?? '';
            set((s) => ({
                planByTopic: { ...s.planByTopic, [topicId]: undefined },
                orchestratingByTopic: { ...s.orchestratingByTopic, [topicId]: false },
                // 记录等待态：仅该 waitingMessageId 的选择卡可点击恢复（与后端 resumingWaiting 守卫对齐）。
                waitingByTopic: {
                    ...s.waitingByTopic,
                    [topicId]: waitingMessageId ? { roundId: (evt.roundId as string) ?? '', waitingMessageId } : undefined,
                },
            }));
            break;
        }
        case 'dev.session.status': {
            const devSessionId = evt.devSessionId as string;
            const units = (evt.units as DevWorkUnit[]) ?? [];
            const status = (evt.status as string) ?? 'idle';
            set((s) => {
                const prev = s.devSessionByTopic[topicId];
                const next: DevSession = prev
                    ? { ...prev, devSessionId, status, units }
                    : { devSessionId, topicId, roomId: '', status, units, createdAt: '', updatedAt: '' };
                return { devSessionByTopic: { ...s.devSessionByTopic, [topicId]: next } };
            });
            break;
        }
        case 'thread.reply_meta': {
            const pid = evt.parentMessageId as string;
            patchList((list) =>
                list.map((m) =>
                    m.messageId === pid ? { ...m, replyCount: evt.replyCount as number, lastReplyAt: new Date((evt.lastReplyAt as number) ?? Date.now()).toISOString() } : m,
                ),
            );
            break;
        }
        case 'summary.updated': {
            // 摘要实时刷新：更新所在 room 缓存里该话题的 summary（摘要 tab 即时点亮）。
            const summary = (evt.summary as string) ?? '';
            set((s) => {
                const patched: Record<string, TopicThread[]> = {};
                let changed = false;
                for (const [rid, list] of Object.entries(s.threadsByRoom)) {
                    const i = list.findIndex((t) => t.topicId === topicId);
                    if (i >= 0) {
                        const arr = list.slice();
                        arr[i] = { ...arr[i], summary };
                        patched[rid] = arr;
                        changed = true;
                    }
                }
                return changed ? { threadsByRoom: { ...s.threadsByRoom, ...patched } } : {};
            });
            break;
        }
        case 'document.changed': {
            // 文档增删改：刷新当前 room 文档缓存（文件 tab 实时更新）。
            const roomId = useTopicStore.getState().currentRoomId;
            if (roomId) void useTopicStore.getState().loadRoomDocuments(roomId).catch(() => {});
            break;
        }
        case 'artifact.created':
        case 'artifact.updated': {
            // 拉取该话题最新产物列表（含 sourceMessageId），驱动消息内联 artifact 卡片 + 文件 tab。
            void useTopicStore.getState().loadTopicArtifacts(topicId).catch(() => {});
            break;
        }
        case 'artifact.deleted': {
            const aid = evt.artifactId as string;
            set((s) => ({ artifactsByTopic: { ...s.artifactsByTopic, [topicId]: (s.artifactsByTopic[topicId] ?? []).filter((a) => a.artifactId !== aid) } }));
            break;
        }
        default:
            break;
    }
}
