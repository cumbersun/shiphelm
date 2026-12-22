export const RUN_EVENTS_PAGE_SIZE = 500;
import { submitWithReceipt, uncertainSend } from './sendFeedback';
import type { SessionRecovery } from './sessionRecovery';
import type { ImageReference } from './MessageImages';
import type { TaskMaterial } from './TaskMaterialPicker';
export interface SkillMention { skill_id: string; offset: number }
export interface RequestSelection { excluded_workflow_agent_ids?: string[]; excluded_workflow_skill_ids?: string[]; skill_mentions?: SkillMention[]; expected_workflow_input_revision?: number; expected_workflow_step_version?: number; permission_mode?: import('./Permissions').PermissionMode; material_ids?: string[]; agent_id?: string; skill_ids?: string[]; images?: ImageReference[] }
export interface Message { client_request_id?: string; delivery?: 'sending' | 'checking' | 'unknown' | 'failed'; deliveryStartedAt?: number; deliveryError?: string; id: string; role: string; content: string; run_id?: string; created_at?: string; content_meta?: { selection?: RequestSelection; agent?: { id?: string; name: string; skill_ids?: string[] }; skills?: { id?: string; name: string }[]; materials?: TaskMaterial[]; images?: ImageReference[] } }
export interface HistoryPage { messages: Message[]; runs: Run[]; older_cursor: string; latest_cursor: string; has_more: boolean; queue_paused: boolean }
export interface RunRevision { id: string; version: number; seq: number }
export interface Run { workspace_ref?: string; state_version?: number; id: string; status: string; persisted_through_seq: number; status_reason_code?: string | null; status_reason_message?: string | null; user_message_id?: string; final_text?: string | null; provider?: string; created_at?: string; started_at?: string; finished_at?: string }
export interface RunEvent { run_id: string; seq: number; name: string; data: { content?: string; [key: string]: unknown } }
export interface ConversationAPI {
    history?(id: string, before?: string): Promise<HistoryPage>;
    sync?(id: string, after: string, known: RunRevision[]): Promise<HistoryPage>;
    messages(id: string): Promise<Message[]>;
    runs(id: string): Promise<Run[]>;
    run(id: string): Promise<Run>;
    events(id: string, after: number): Promise<RunEvent[]>;
    send(id: string, content: string, requestID: string, selection?: RequestSelection): Promise<{ message?: Message; run: Run }>;
    receipt?(requestID: string, conversationID: string): Promise<{ message: Message; run: Run } | undefined>;
    queue?(id: string): Promise<{ paused: boolean }>;
    pause?(id: string, paused: boolean): Promise<unknown>;
    edit?(id: string, version: number, content: string, selection: RequestSelection): Promise<unknown>;
    cancel?(id: string): Promise<unknown>;
}
export interface Snapshot { pendingSend?: Message; hasOlder?: boolean; loadingOlder?: boolean; olderError?: boolean; queuePaused?: boolean; historyLoaded?: boolean; historyError?: boolean; messages: Message[]; text: string; busy: boolean; status: string; runs?: Run[]; events?: Record<string, RunEvent[]>; sending?: boolean; localConnected?: boolean; stopPending?: boolean; localFinished?: boolean }
export interface Socket {
    onopen: (() => void) | null;
    onmessage: ((event: { data: string }) => void) | null;
    onerror: (() => void) | null;
    onclose: (() => void) | null;
    send(data: string): void;
    close(): void;
}
export function openLocalSocket(): Socket {
    const ws = new WebSocket('ws://127.0.0.1:18082/api/execution/v1/ws');
    const socket: Socket = { onopen: null, onmessage: null, onclose: null, onerror: null, send: (data) => ws.send(data), close: () => ws.close() };
    ws.onopen = () => socket.onopen?.();
    ws.onmessage = (event) => socket.onmessage?.({ data: String(event.data) });
    ws.onerror = () => socket.onerror?.();
    ws.onclose = () => socket.onclose?.();
    return socket;
}
export const terminal = (status: string) => ['completed', 'failed', 'stopped', 'interrupted', 'cancelled', 'canceled'].includes(status);
// Backend lists newest first; execution of queued messages is oldest first.
const nextRun = (runs: Run[]) => runs.find((run) => !terminal(run.status) && run.status !== 'queued') ?? [...runs].reverse().find((run) => run.status === 'queued');
const stopErrors: Record<string, string> = {
    run_not_found: '停止失败：本机未找到该任务，无法确认停止；正在查询平台状态',
    stop_failed: '停止失败：本机 Gateway 未能停止任务，请重试；执行状态以平台结果为准',
    invalid_control: '停止失败：本机 Gateway 不接受当前停止请求，请检查连接与版本',
};

// A subscription can be discarded without cancelling its Run. Only Backend
// history replaces persisted messages; browser events are never uploaded.
export class ConversationSession {
    private olderCursor = '';
    private latestCursor = '';
    private revisions = new Map<string, RunRevision>();
    private syncing?: Promise<void>;
    private summaryTimer?: ReturnType<typeof setInterval>;
    private summaryLoading = false;
    private queueRevision = 0;
    private socket?: Socket;
    private stopSocket?: Socket;
    private stopTimer?: ReturnType<typeof setTimeout>;
    private timer?: ReturnType<typeof setTimeout>;
    private eventFrame?: number;
    private eventTimer?: ReturnType<typeof setTimeout>;
    private dirtyRuns = new Set<string>();
    private closed = false;
    private runID = '';
    private seq = 0;
    private subscribedRunID = '';
    private reconciling = false;
    private events = new Map<string, Map<number, RunEvent>>();
    private pendingRequest?: { key: string; id: string };
    private pausePending = false;
    private pauseSync?: Promise<void>;
    private state: Snapshot = { messages: [], text: '', busy: false, status: '加载中' };
    constructor(private id: string, private api: ConversationAPI, private connect: () => Socket, private update: (state: Snapshot) => void, cached?: Snapshot, private recovery?: SessionRecovery) {
        try { this.pausePending = recovery?.pausePending() ?? false; } catch { /* Stop must remain available without browser storage. */ }
        if (cached?.historyLoaded) this.state = { ...cached, historyLoaded: false, historyError: false, loadingOlder: false, olderError: false, sending: false, stopPending: false, localConnected: false, localFinished: false, text: '', status: '加载中' };
    }
    private publish(patch: Partial<Snapshot>) {
        this.cancelEventFrame();
        if (this.dirtyRuns.size) {
            const events = { ...this.state.events };
            for (const id of this.dirtyRuns) events[id] = [...(this.events.get(id)?.values() ?? [])];
            this.dirtyRuns.clear();
            this.state = { ...this.state, events };
        }
        this.state = { ...this.state, ...patch };
        if (!this.closed) this.update(this.state);
    }
    private mergePage(page: HistoryPage, older = false) {
        const runs = new Map((this.state.runs ?? []).map((run) => [run.id, run]));
        const accepted = new Set<string>();
        for (const run of page.runs) {
            const current = runs.get(run.id);
            if (current && ((current.state_version ?? 0) > (run.state_version ?? 0) || ((current.state_version ?? 0) === (run.state_version ?? 0) && current.persisted_through_seq > run.persisted_through_seq))) continue;
            runs.set(run.id, { ...current, ...run }); accepted.add(run.id);
            if (terminal(run.status)) this.revisions.delete(run.id);
            else this.revisions.set(run.id, { id: run.id, version: run.state_version ?? 0, seq: run.persisted_through_seq });
        }
        const messages = new Map(this.state.messages.map((message) => [message.id, message]));
        for (const message of page.messages) if (!message.run_id || accepted.has(message.run_id)) messages.set(message.id, message);
        const byTime = (a: { created_at?: string; id: string }, b: { created_at?: string; id: string }) => ((Date.parse(a.created_at ?? '') || 0) - (Date.parse(b.created_at ?? '') || 0)) || a.id.localeCompare(b.id);
        if (older) this.olderCursor = page.older_cursor;
        this.publish({ messages: [...messages.values()].sort(byTime), runs: [...runs.values()].sort((a, b) => byTime(b, a)), ...(!older ? { queuePaused: page.queue_paused } : { hasOlder: page.has_more }) });
    }
    async loadOlder() {
        if (!this.api.history || !this.state.hasOlder || this.state.loadingOlder || this.closed) return;
        this.publish({ loadingOlder: true, olderError: false });
        try {
            const page = await this.api.history(this.id, this.olderCursor);
            if (!this.closed) this.mergePage(page, true);
        } catch { this.publish({ olderError: true }); }
        finally { this.publish({ loadingOlder: false }); }
    }
    private async syncHistory() {
        if (!this.api.sync || this.closed) return;
        if (this.syncing) return this.syncing;
        this.syncing = (async () => {
            for (;;) {
                const revision = this.queueRevision;
                const page = await this.api.sync!(this.id, this.latestCursor, [...this.revisions.values()]);
                if (this.closed) return;
                // A queue edit/pause overtook this snapshot; re-read before applying.
                if (revision !== this.queueRevision) continue;
                this.mergePage(page);
                this.latestCursor = page.latest_cursor;
                if (!page.has_more) return;
            }
        })();
        try { await this.syncing; } finally { this.syncing = undefined; }
    }
    async load() {
        void this.syncPauseIntent();
        try {
            let messages: Message[], listedRuns: Run[];
            if (this.api.history) {
                const page = await this.api.history(this.id);
                if (this.closed) return;
                this.olderCursor = page.older_cursor; this.latestCursor = page.latest_cursor;
                this.revisions.clear(); this.mergePage(page);
                this.publish({ hasOlder: page.has_more });
                messages = this.state.messages; listedRuns = this.state.runs ?? [];
            } else [messages, listedRuns] = await Promise.all([this.api.messages(this.id), this.api.runs(this.id)]);
            if (this.closed) return;
            // A list can lag behind the last completed run. Confirm its active entry
            // before exposing the initial snapshot, so history never flashes as running.
            let runs = listedRuns;
            const listedActive = nextRun(runs);
            if (listedActive && listedActive.status !== 'queued') {
                const latest = await this.api.run(listedActive.id);
                if (this.closed) return;
                runs = runs.map((run) => run.id === latest.id ? latest : run);
            }
            this.publish({ messages, runs, status: '就绪', historyLoaded: true, historyError: false, busy: runs.some((run) => !terminal(run.status) && run.status !== 'queued') });
            if (this.api.queue && !this.api.history) {
                try { this.publish({ queuePaused: (await this.api.queue(this.id)).paused === true }); }
                catch { this.publish({ status: '队列服务尚未就绪，请更新平台服务后重试' }); }
            }
            if (this.closed) return;
            if (!this.summaryTimer && (this.api.queue || this.api.sync)) this.summaryTimer = setInterval(() => { void this.refreshQueue(); }, 2500);
            const active = nextRun(runs);
            if (active) { if (this.runID !== active.id) { this.disconnect(); this.runID = active.id; this.seq = 0; this.publish({ text: '', localFinished: false }); } this.publish({ busy: true }); await this.reconcile(); }
            else this.publish({ busy: false });
        } catch { this.publish({ historyError: true, status: '会话加载失败，请重试' }); }
    }
    private async refreshQueue() {
        void this.syncPauseIntent();
        if (this.closed || this.reconciling || this.summaryLoading) return;
        this.summaryLoading = true;
        const revision = this.queueRevision;
        try {
            if (this.api.sync) await this.syncHistory();
            const [messages, runs, queue] = this.api.sync ? [this.state.messages, this.state.runs ?? [], { paused: this.state.queuePaused }] : await Promise.all([this.api.messages(this.id), this.api.runs(this.id), this.api.queue?.(this.id)]);
            if (this.closed || revision !== this.queueRevision) return;
            const recovered = ['队列同步失败，请检查网络后重试', '队列服务尚未就绪，请更新平台服务后重试'].includes(this.state.status);
            this.publish({ messages, runs, queuePaused: queue?.paused === true, ...(recovered ? { status: '就绪' } : {}) });
            const candidate = nextRun(runs);
            if (!this.runID || (candidate && candidate.id !== this.runID && candidate.status !== 'queued')) {
                this.disconnect();
                const next = candidate;
                if (next) { this.runID = next.id; this.seq = 0; this.publish({ busy: true, text: '', localFinished: false }); await this.reconcile(); }
            }
        } catch { this.publish({ status: '队列同步失败，请检查网络后重试' }); }
        finally { this.summaryLoading = false; }
    }
    private syncPauseIntent(): Promise<void> {
        if (!this.pausePending || !this.api.pause || this.closed) return Promise.resolve();
        if (this.pauseSync) return this.pauseSync;
        this.pauseSync = (async () => {
            try {
                await this.api.pause!(this.id, true);
                this.recovery?.setPausePending(false);
                this.pausePending = false;
                this.queueRevision++;
                if (!this.closed) this.publish({ queuePaused: true });
            } catch { /* Durable intent is retried on load and reconciliation. */ }
        })().finally(() => { this.pauseSync = undefined; });
        return this.pauseSync;
    }
    async pause(paused: boolean) {
        if (!this.api.pause) throw new Error('队列服务不可用');
        // Finish an earlier stop's pause request before explicitly resuming.
        await this.pauseSync;
        await this.api.pause(this.id, paused);
        this.recovery?.setPausePending(false);
        this.pausePending = false;
        this.queueRevision++;
        this.publish({ queuePaused: paused });
    }
    async edit(id: string, version: number, content: string, selection: RequestSelection) {
        if (!this.api.edit) throw new Error('队列编辑服务不可用');
        await this.api.edit(id, version, content, selection);
        this.queueRevision++;
        if (this.api.sync) await this.syncHistory(); else await this.refreshQueue();
    }
    hasPendingSend(content: string, selection?: RequestSelection) {
        const key = JSON.stringify([content, selection]);
        return this.pendingRequest?.key === key || Boolean(this.recovery?.pendingRequestID(key));
    }
    async send(content: string, selection?: RequestSelection, preview?: Message['content_meta']) {
        if (this.state.sending || this.closed || (!content.trim() && !selection?.images?.length)) return false;
        const key = JSON.stringify([content, selection]);
        const retry = this.hasPendingSend(content, selection);
        let optimistic: Message | undefined;
        try {
            if (this.recovery) this.pendingRequest = { key, id: this.recovery.requestID(key) };
            else if (this.pendingRequest?.key !== key) this.pendingRequest = { key, id: crypto.randomUUID() };
            const requestID = this.pendingRequest.id;
            optimistic = { id: `pending:${requestID}`, client_request_id: requestID, role: 'user', content, content_meta: preview ?? { selection, images: selection?.images }, delivery: 'sending', deliveryStartedAt: Date.now() };
            this.publish({ sending: true, status: '正在发送', pendingSend: optimistic });
            const checking = () => this.publish({ pendingSend: { ...optimistic!, delivery: 'checking' } });
            const { message, run } = await submitWithReceipt(
                () => this.api.send(this.id, content, requestID, selection),
                () => this.api.receipt?.(requestID, this.id) ?? Promise.resolve(undefined), checking, retry);
            this.recovery?.confirm(key, requestID);
            this.pendingRequest = undefined;
            if (this.closed) return true;
            const accepted = message ?? { ...optimistic, id: run.user_message_id ?? `accepted:${requestID}`, run_id: run.id, delivery: undefined };
            this.publish({ pendingSend: undefined, sending: false, status: '已发送，等待启动',
                messages: [...this.state.messages.filter(m => m.id !== accepted.id && m.client_request_id !== requestID), accepted],
                runs: [...(this.state.runs ?? []).filter(row => row.id !== run.id), run], busy: true });
            if (!this.runID) { this.runID = run.id; this.seq = 0; this.publish({ text: '', localFinished: false }); }
            // Receipt is sufficient for immediate display. Reconciliation is background work.
            void this.reconcile();
            return true;
        } catch (error) {
            const uncertain = uncertainSend(error);
            if (!uncertain && this.pendingRequest?.key === key) {
                this.recovery?.confirm(key, this.pendingRequest.id);
                this.pendingRequest = undefined;
            }
            const detail = error instanceof Error ? error.message : '请求未成功，请稍后重试';
            this.publish({ pendingSend: optimistic && { ...optimistic, delivery: uncertain ? 'unknown' : 'failed', deliveryError: detail },
                status: uncertain ? '发送结果尚未确认，草稿已保留' : `发送失败：${detail}` });
            return false;
        } finally { this.publish({ sending: false }); }
    }
    private consume(event: RunEvent, notify = true) {
        if ((event.run_id && event.run_id !== this.runID) || event.seq <= this.seq) return;
        if (event.seq !== this.seq + 1) throw new Error('history_gap');
        this.seq = event.seq;
        const events = this.events.get(this.runID) ?? new Map<number, RunEvent>();
        events.set(event.seq, event); this.events.set(this.runID, events);
        if (event.name === 'text.delta') this.state = { ...this.state, text: this.state.text + (event.data.content ?? '') };
        this.dirtyRuns.add(this.runID);
        if (notify) {
            if (event.name === 'text.delta' || event.name === 'thinking.delta') this.scheduleEvents();
            else this.publishEvents();
        }
    }
    private cancelEventFrame() {
        if (this.eventFrame !== undefined) cancelAnimationFrame(this.eventFrame);
        if (this.eventTimer !== undefined) clearTimeout(this.eventTimer);
        this.eventFrame = undefined; this.eventTimer = undefined;
    }
    private scheduleEvents() {
        if (this.eventFrame !== undefined || this.closed) return;
        if (typeof requestAnimationFrame === 'undefined') { this.publishEvents(); return; }
        this.eventFrame = requestAnimationFrame(() => this.publishEvents());
        // Background tabs can suspend rAF; do not leave received events unpublished.
        this.eventTimer = setTimeout(() => this.publishEvents(), 100);
    }
    private publishEvents() {
        this.publish({});
    }
    private disconnect() {
        const socket = this.socket; this.socket = undefined;
        this.subscribedRunID = '';
        this.publish({ localConnected: false });
        if (socket) { socket.onopen = null; socket.onmessage = null; socket.onclose = null; socket.onerror = null; socket.close(); }
    }
    private schedule() {
        if (this.closed || !this.runID || this.timer) return;
        this.timer = setTimeout(() => { this.timer = undefined; void this.reconcile(); }, 1000);
    }
    private async reconcile() {
        void this.syncPauseIntent();
        if (this.reconciling || this.closed) { this.schedule(); return; }
        this.reconciling = true;
        try {
            const run = await this.api.run(this.runID);
            if (this.closed) return;
            this.publish({ runs: (this.state.runs ?? []).map((row) => row.id === run.id ? run : row) });
            if (terminal(run.status)) {
                this.closeStopSocket();
                this.disconnect();
                if (this.api.sync) await this.syncHistory();
                const messages = this.api.sync ? this.state.messages : await this.api.messages(this.id);
                const reason = [run.status_reason_code, run.status_reason_message].filter(Boolean).join('：');
                this.publish({ messages, text: '', busy: false, stopPending: false, localFinished: false, status: run.status === 'completed' ? '已完成' : `执行结束：${run.status}${reason ? `（${reason}）` : ''}` });
                const runs = this.api.sync ? this.state.runs ?? [] : await this.api.runs(this.id);
                if (this.closed) return;
                this.runID = '';
                const merged = runs.map((row) => row.id === run.id ? run : row);
                this.publish({ runs: merged });
                const next = nextRun(merged);
                if (next) { this.runID = next.id; this.seq = 0; this.publish({ busy: true, localFinished: false }); this.schedule(); }
                return;
            }
            if (run.status === 'queued') { this.disconnect(); this.schedule(); return; }
            while (this.seq < run.persisted_through_seq) {
                const events = await this.api.events(this.runID, this.seq);
                if (!events.length) throw new Error('history unavailable');
                for (const event of events) this.consume(event, false);
                this.publishEvents();
            }
            if (this.closed) return;
            if (this.state.localFinished) { this.schedule(); return; }
            if (this.socket && this.subscribedRunID === this.runID) { this.schedule(); return; }
            this.disconnect();
            const socket = this.connect(); this.socket = socket;
            this.subscribedRunID = this.runID;
            socket.onopen = () => {
                socket.send(JSON.stringify({ type: 'run.subscribe', request_id: crypto.randomUUID(), payload: { run_id: this.runID, after_seq: this.seq } }));
                this.publish({ status: '已连接本机执行服务', localConnected: true });
            };
            socket.onmessage = ({ data }) => {
                if (this.closed || this.socket !== socket) return;
                try {
                    const frame = JSON.parse(data);
                    if (frame.type === 'run.event') {
                        this.consume(frame.payload);
                        if (['run.completed', 'run.failed', 'run.stopped', 'run.interrupted'].includes(frame.payload.name)) { this.publish({ localFinished: true, status: '本机执行已结束，正在同步平台结果' }); this.disconnect(); this.schedule(); }
                    } else if (frame.type === 'history_gap') { this.disconnect(); this.schedule(); }
                    else if (frame.type === 'run.stop_ack') this.publish({ status: '停止请求已确认，等待平台保存结果' });
                    else if (frame.type === 'error') {
                        const message = stopErrors[frame.payload?.code];
                        if (!message) throw new Error('gateway_error');
                        this.publish({ status: message });
                        this.schedule();
                    }
                } catch { this.publish({ status: '本地订阅中断，正在从 Backend 对账' }); this.disconnect(); this.schedule(); }
            };
            socket.onerror = () => this.publish({ status: '无法连接本地 Gateway，正在重试' });
            socket.onclose = () => { if (this.socket === socket) { this.disconnect(); this.schedule(); } };
            // HTTP reconciliation also detects terminal events already ACKed out of the local outbox.
            this.schedule();
        } catch { this.publish({ status: '历史获取或本地连接失败，正在重试' }); this.schedule(); }
        finally { this.reconciling = false; }
    }
    async stop() {
        if (this.closed || !this.runID || this.stopSocket || this.state.stopPending || this.state.localFinished) return;
        const runID = this.runID;
        const requestID = crypto.randomUUID();
        const finish = (status: string, localFinished = false) => {
            this.closeStopSocket();
            if (this.runID === runID) this.publish({ status: status + (this.pausePending ? '；队列暂停待同步' : ''), stopPending: false, localFinished });
        };
        this.publish({ status: '正在请求停止当前执行', stopPending: true });
        try {
            if (this.api.pause) {
                this.pausePending = true;
                try { this.recovery?.setPausePending(true); } catch { /* The local stop still takes priority. */ }
                void this.syncPauseIntent();
            }
            const socket = this.connect(); this.stopSocket = socket;
            this.stopTimer = setTimeout(() => finish('停止请求未确认，请重试；不会将任务标记为已停止'), 20000);
            socket.onopen = () => {
                try { socket.send(JSON.stringify({ type: 'run.stop', request_id: requestID, payload: { run_id: runID } })); }
                catch { finish('无法连接本机 Gateway，停止失败，请重试'); }
            };
            socket.onmessage = ({ data }) => {
                try {
                    const frame = JSON.parse(data);
                    if (frame.request_id !== requestID) return;
                    if (frame.type === 'run.stop_ack' && frame.payload?.run_id === runID) {
                        const ended = terminal(frame.payload.local_state);
                        finish(ended ? '本机执行已结束，正在同步平台结果' : '停止请求已确认，等待本机退出并同步平台结果', ended);
                        this.schedule();
                    } else if (frame.type === 'error') {
                        finish(stopErrors[frame.payload?.code] ?? '停止失败，请重试；任务尚未确认停止');
                        this.schedule();
                    }
                } catch { finish('停止响应无法确认，请重试'); }
            };
            socket.onerror = () => finish('无法连接本机 Gateway，停止失败，请重试');
            socket.onclose = () => { if (this.stopSocket === socket) finish('停止连接中断，请重试；任务尚未确认停止'); };
        } catch { finish('无法连接本机 Gateway，停止失败，请重试'); }
    }
    private closeStopSocket() {
        if (this.stopTimer) clearTimeout(this.stopTimer);
        this.stopTimer = undefined;
        const socket = this.stopSocket; this.stopSocket = undefined;
        if (socket) { socket.onopen = null; socket.onmessage = null; socket.onclose = null; socket.onerror = null; socket.close(); }
    }
    async cancel(id: string) { await this.api.cancel?.(id); this.queueRevision++; if (this.api.sync) await this.refreshQueue(); else await this.load(); }
    close() { this.closed = true; if (this.summaryTimer) clearInterval(this.summaryTimer); if (this.timer) clearTimeout(this.timer); this.closeStopSocket(); this.disconnect(); }
}
