/**
 * 发送队列（本地串行）：running 时入队，run 结束后 tryFlush 出队一条。
 * 支持编辑 / 删除 / 清空；context 入队时快照。
 */
import { create } from 'zustand';
import type {
    AgentMessageTrigger,
    PageContext,
} from '@/api/codriveAgentTypes';
import { trackAgentEvent } from '../telemetry/agentTelemetry';


export type QueuedAgentSource = 'composer' | 'chip' | 'other';

export type QueuedAgentMessage = {
    id: string;
    text: string;
    createdAt: string;
    /** 入队时页面上下文快照 */
    context: PageContext;
    source: QueuedAgentSource;
    /** 服务端 Skill Chip 的可信触发信息，出队发送时原样保留。 */
    trigger?: AgentMessageTrigger;
};

interface AgentQueueState {
    items: QueuedAgentMessage[];
    enqueue: (
        text: string,
        context: PageContext,
        source?: QueuedAgentSource,
        trigger?: AgentMessageTrigger,
    ) => { ok: true; id: string } | { ok: false; reason: 'empty' };
    /** 编辑排队文案（trim 后空则失败） */
    updateText: (id: string, text: string) => boolean;
    remove: (id: string) => void;
    clear: () => void;
    /** 取出队首（flush 用） */
    shift: () => QueuedAgentMessage | null;
    /** ACTIVE_RUN 等失败时插回队首 */
    requeueFront: (item: QueuedAgentMessage) => void;
    peek: () => QueuedAgentMessage | null;
}

let seq = 1;

function nextId() {
    return `queue_${seq++}_${Date.now()}`;
}

function snapshotContext(ctx: PageContext): PageContext {
    return {
        page_type: ctx.page_type,
        page_context_id: ctx.page_context_id,
        entity: ctx.entity ? { ...ctx.entity } : ctx.entity,
    };
}

export const useAgentQueueStore = create<AgentQueueState>((set, get) => ({
    items: [],

    enqueue: (raw, context, source = 'composer', trigger) => {
        const text = raw.trim();
        if (!text) return { ok: false, reason: 'empty' };
        const { items } = get();
        const item: QueuedAgentMessage = {
            id: nextId(),
            text,
            createdAt: new Date().toISOString(),
            context: snapshotContext(context),
            source,
            trigger: trigger ? { ...trigger } : undefined,
        };
        set({ items: [...items, item] });
        trackAgentEvent('agent_queue_enqueue', {
            page_type: context.page_type,
            page_context_id: context.page_context_id,
            text_len: text.length,
            // queue_depth after
            status: String(items.length + 1),
        });
        return { ok: true, id: item.id };
    },

    updateText: (id, raw) => {
        const text = raw.trim();
        if (!text) return false;
        const { items } = get();
        const idx = items.findIndex((i) => i.id === id);
        if (idx < 0) return false;
        const next = [...items];
        next[idx] = { ...next[idx]!, text };
        set({ items: next });
        trackAgentEvent('agent_queue_enqueue', {
            // 复用事件名语义弱，用 status=edit
            status: 'edit',
            text_len: text.length,
        });
        return true;
    },

    remove: (id) => {
        const { items } = get();
        const next = items.filter((i) => i.id !== id);
        if (next.length === items.length) return;
        set({ items: next });
        trackAgentEvent('agent_queue_enqueue', {
            status: 'remove',
            text_len: next.length,
        });
    },

    clear: () => {
        if (get().items.length === 0) return;
        set({ items: [] });
        trackAgentEvent('agent_queue_enqueue', { status: 'clear' });
    },

    shift: () => {
        const { items } = get();
        if (items.length === 0) return null;
        const [head, ...rest] = items;
        set({ items: rest });
        trackAgentEvent('agent_queue_enqueue', {
            status: 'dequeue',
            page_type: head!.context.page_type,
            text_len: head!.text.length,
        });
        return head!;
    },

    requeueFront: (item) => {
        const { items } = get();
        // 避免重复 id
        const rest = items.filter((i) => i.id !== item.id);
        set({ items: [item, ...rest] });
        trackAgentEvent('agent_queue_enqueue', {
            status: 'requeue',
            text_len: item.text.length,
        });
    },

    peek: () => get().items[0] ?? null,
}));
