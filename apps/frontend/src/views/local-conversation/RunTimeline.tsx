import { CodexExtensionRecord } from './CodexExtensions';
import { CursorExtensionRecord, type CursorExtension, type CursorTodo, type InteractionResponse } from './CursorExtensions';
import { ReplyFooter } from './ReplyFooter';
import { SendStatus } from './SendStatus';
import { RunNotice, runNotice, isRunErrorText } from './RunNotice';
import { createContext, useContext, useEffect, useId, useState, useRef, useMemo, useCallback } from 'react';
import { ChevronRight } from 'lucide-react';
import { ConversationMarkdown, type OpenConversationFile } from './ConversationMarkdown';
import { ChangedFiles } from './ChangedFiles';
import { MessageImages } from './MessageImages';
import { MessageResources } from './MessageResources';
import { MessageSkillContent, positionedMessageSkills } from './MessageSkillContent';
import { MessageActions } from './MessageActions';
import { messageExcerpt } from './ConversationMessageRail';
import { InlineLoading } from '@/ui';
import { IconChevronDown, IconRefresh } from '@/ui/icons';
import { conversationAPI } from './api';
import { RUN_EVENTS_PAGE_SIZE, terminal, type Run, type RunEvent, type Snapshot } from './session';
import { runProgress } from './runProgress';

export type LoadRunEvents = (runID: string, after: number) => Promise<RunEvent[]>;

export const createTimelineMemory = () => ({ history: new Map<string, { events: RunEvent[]; status: string; exhausted?: boolean; nextPage?: RunEvent[]; through?: number }>(), expanded: new Map<string, boolean>() });
const TimelineMemory = createContext<ReturnType<typeof createTimelineMemory> | undefined>(undefined);
export const TimelineMemoryProvider = TimelineMemory.Provider;
function useExpanded(key: string) {
    const memory = useContext(TimelineMemory);
    const [value, setValue] = useState<boolean | undefined>(() => memory?.expanded.get(key));
    return [value, (next: boolean) => { memory?.expanded.set(key, next); setValue(next); }] as const;
}

const labels: Record<string, string> = { queued: '排队中', dispatched: '准备执行', running: '执行中', running_unconfirmed: '执行状态待确认', stopping: '停止中', completed: '已完成', failed: '执行失败', stopped: '已停止', cancelled: '已取消', canceled: '已取消', interrupted: '执行中断' };
export const ReplyPresentationContext = createContext<(text: string, runID?: string) => string>((text) => text);

type Step = { key: number; kind: 'text' | 'thinking' | 'tool' | 'approval' | 'notice' | 'cursor'; extension?: CursorExtension; content: string; callID?: string; tool?: string; detail?: string; done?: boolean; failed?: boolean; approval?: 'waiting' | 'denied' | 'cancelled' };
const string = (value: unknown) => typeof value === 'string' ? value : '';
const object = (value: unknown): Record<string, unknown> => value !== null && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : {};

// Presentation only: persisted events retain their original names and payloads.
export function timelineSteps(events: RunEvent[], finalText: string): Step[] {
    const steps: Step[] = [];
    const calls = new Map<string, Step>();
    const reviews = new Map<string, Step>();
    const approvals = new Map<string, string>();
    const interactions = new Map<string, Step>();
    const codexItems = new Map<string, Step>();
    let todos = new Map<string, CursorTodo>();
    let stopping = false;
    for (const event of events) {
        const data = event.data;
        if (event.name === 'codex.extension') {
            const method = string(data.method);
            const details = object(data.details);
            const id = method === 'codex/plan_progress' ? method : `${method}:${string(details.itemId) || event.seq}`;
            let step = codexItems.get(id);
            if (!step) {
                step = { key: event.seq, kind: 'cursor', content: method, extension: { method, details: {} } };
                codexItems.set(id, step); steps.push(step);
            }
            const previous = step.extension!.details;
            if (method === 'codex/plan_text' && typeof details.delta === 'string') {
                if (previous.completed !== true) step.extension!.details = { ...previous, plan: string(previous.plan) + details.delta };
            } else step.extension!.details = { ...previous, ...details };
        } else if (event.name === 'cursor.extension') {
            const method = string(data.method);
            let details = object(data.details);
            if (method === 'cursor/update_todos') {
                if (details.merge !== true) todos = new Map();
                for (const todo of (Array.isArray(details.todos) ? details.todos : []) as CursorTodo[]) todos.set(todo.id, todo);
                details = { ...details, todos: [...todos.values()] };
            }
            if (['cursor/update_todos', 'cursor/task', 'cursor/generate_image'].includes(method)) steps.push({ key: event.seq, kind: 'cursor', content: method, extension: { method, details } });
        } else if (event.name === 'interaction.requested') {
            const method = string(data.kind);
            if (method !== 'cursor/ask_question' && method !== 'cursor/create_plan' && method !== 'codex/request_user_input') continue;
            const step: Step = { key: event.seq, kind: 'cursor', content: method, extension: { method, details: object(data.details) } };
            interactions.set(string(data.interaction_id), step);
            steps.push(step);
        } else if (event.name === 'interaction.resolved') {
            const step = interactions.get(string(data.interaction_id));
            if (step?.extension) step.extension.response = data.response as InteractionResponse;
        } else if (event.name === 'run.stopping') {
            stopping = true;
            for (const step of calls.values()) if (step.approval === 'waiting') step.approval = 'cancelled';
        } else if (event.name === 'approval.requested') {
            const callID = string(object(data.details).itemId);
            approvals.set(string(data.approval_id), callID);
            const step = calls.get(callID);
            if (step) step.approval = 'waiting';
        } else if (event.name === 'approval.resolved') {
            const step = calls.get(approvals.get(string(data.approval_id)) || '');
            if (step) step.approval = stopping ? 'cancelled' : data.allowed === false ? 'denied' : undefined;
        } else if (event.name === 'provider_session.rebuilding' && data.provider === 'cursor') {
            steps.push({ key: event.seq, kind: 'notice', content: '原 Cursor 本地会话不存在，正在自动重建。新会话不继承原生历史上下文，将按当前请求继续执行。' });
        } else if (event.name === 'text.delta' || event.name === 'thinking.delta') {
            const kind = event.name === 'text.delta' ? 'text' : 'thinking';
            const content = string(data.content);
            if (!content) continue;
            const last = steps[steps.length - 1];
            if (last?.kind === kind) last.content += content;
            else steps.push({ key: event.seq, kind, content });
        } else if (event.name === 'approval.auto_review.started' || event.name === 'approval.auto_review.completed') {
            const id = string(data.reviewId) || `review-${event.seq}`;
            let step = reviews.get(id);
            if (!step) { step = { key: event.seq, kind: 'approval', content: '' }; reviews.set(id, step); steps.push(step); }
            const review = object(data.review);
            const status = string(review.status);
            const labels: Record<string, string> = { inProgress: 'Codex 正在自动审查', approved: 'Codex 自动审查已允许', denied: 'Codex 自动审查已拒绝', timedOut: 'Codex 自动审查超时', aborted: 'Codex 自动审查已取消' };
            step.content = labels[status] || (event.name.endsWith('.started') ? labels.inProgress : 'Codex 自动审查已结束');
            step.done = event.name.endsWith('.completed');
            step.detail = [string(review.rationale), Object.keys(object(data.action)).length ? JSON.stringify(data.action, null, 2) : ''].filter(Boolean).join('\n\n');
        } else if (event.name === 'tool_use.started' || event.name === 'tool_result.completed') {
            const callID = string(data.call_id);
            let step = callID ? calls.get(callID) : undefined;
            if (!step) {
                step = { key: event.seq, kind: 'tool', callID, content: '', tool: string(data.tool_name) };
                steps.push(step);
                if (callID) calls.set(callID, step);
            }
            if (event.name === 'tool_use.started') {
                const input = object(data.input);
                step.content = string(data.summary) || string(input.command);
                const changes = Array.isArray(input.changes) ? input.changes : [];
                if (!step.content) step.content = changes.map((change) => string(object(change).path)).filter(Boolean).join('、');
                step.detail = string(input.command) || string(input.preview) || step.content;
            } else {
                step.done = true;
                step.failed = data.is_error === true;
                const output = string(data.output);
                step.detail = [step.detail, output && output !== 'null' ? output : '', data.truncated === true ? '（输出已截断）' : ''].filter(Boolean).join('\n\n');
            }
        }
    }
    // Legacy deltas lack item/phase metadata. Remove only an exact trailing
    // final answer, never guess that an arbitrary progress message is final.
    const lastText = [...steps].reverse().find((step) => step.kind === 'text');
    if (finalText && lastText?.content.endsWith(finalText)) lastText.content = lastText.content.slice(0, -finalText.length);
    return steps.filter((step) => step.kind === 'tool' || step.content.trim());
}

function ProcessIcon({ tool = false }: { tool?: boolean }) {
    return <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d={tool ? 'M3 4h18v16H3ZM7 8l4 4-4 4m6 0h4' : 'M4 5h6l2 2 2-2h6v15h-6l-2 2-2-2H4ZM12 7v15'} /></svg>;
}

const isFileTool = (step: Step) => step.tool === 'fileChange' || step.tool === 'patch_apply';
const isFailedTool = (step: Step) => step.failed || step.approval === 'denied';
const isFinishedTool = (step: Step) => step.done || step.approval === 'denied' || step.approval === 'cancelled';
type TimelinePart = Step | { key: number; kind: 'tools'; steps: Step[]; closed: boolean };

// Group by the first tool's sequence, not completion order: parallel results
// update their original row and never move a group or reset its manual state.
function groupTimeline(steps: Step[]): TimelinePart[] {
    const parts: TimelinePart[] = [];
    for (const step of steps) {
        const last = parts[parts.length - 1];
        if (step.kind === 'tool') {
            if (last?.kind === 'tools') last.steps.push(step);
            else parts.push({ key: step.key, kind: 'tools', steps: [step], closed: false });
        } else {
            if (last?.kind === 'tools') last.closed = true;
            parts.push(step);
        }
    }
    return parts;
}

function ToolStep({ step, settled, uncertain }: { step: Step; settled: boolean; uncertain: boolean }) {
    const file = isFileTool(step);
    const label = step.approval === 'waiting' ? '等待你批准' : step.approval === 'denied' ? '已拒绝操作' : step.approval === 'cancelled' ? '操作已取消' : step.failed ? (file ? '文件修改失败' : '工具执行失败') : step.done ? (file ? '已修改文件' : '已运行命令') : settled || uncertain ? (file ? '文件操作未确认完成' : '命令未确认完成') : (file ? '正在修改文件' : '正在运行命令');
    const running = !isFinishedTool(step) && !step.approval && !settled && !uncertain;
    return <details className={`cli-tool-step${isFailedTool(step) ? ' cli-tool-failed' : ''}`}><summary>{running ? <InlineLoading /> : <ProcessIcon tool={!file} />}<span>{label}{step.content && ` ${step.content}`}</span></summary>{step.detail && <pre>{step.detail}</pre>}</details>;
}

function ToolGroup({ steps, closed, run, refreshing }: { steps: Step[]; closed: boolean; run: Run; refreshing?: boolean }) {
    const [manualOpen, setManualOpen] = useExpanded(`${run.id}:tools:${steps[0].key}`);
    const panelID = useId();
    const settled = terminal(run.status);
    const uncertain = run.status === 'running_unconfirmed';
    const failures = steps.filter(isFailedTool).length;
    const waiting = steps.some((step) => step.approval === 'waiting');
    const pending = steps.filter((step) => !isFinishedTool(step)).length;
    const cancelled = steps.some((step) => step.approval === 'cancelled');
    const open = waiting || (manualOpen ?? (Boolean(failures || pending || cancelled) || !(closed || settled)));
    const running = !refreshing && pending > 0 && !settled && !uncertain && !waiting && run.status !== 'stopping';
    let label: string;
    if (refreshing && !settled) label = `${steps.length} 项工具操作`;
    else if (waiting) label = `等待你批准 · ${steps.length} 项操作`;
    else if (run.status === 'stopping' && pending) label = `停止中 · ${steps.length} 项操作`;
    else if (uncertain && pending) label = `执行状态待确认 · ${steps.length} 项操作`;
    else if (settled && pending) label = `${labels[run.status]} · ${pending} 项未确认完成`;
    else if (running) label = `执行中 · 已结束 ${steps.length - pending}/${steps.length} 项`;
    else if (failures || cancelled) label = `已结束 ${steps.length} 项操作`;
    else if (steps.every(isFileTool)) label = `已完成 ${steps.length} 项文件修改`;
    else if (steps.every((step) => step.tool === 'commandExecution')) label = `已运行 ${steps.length} 条命令`;
    else label = `已完成 ${steps.length} 项工具操作`;
    return <section className="cli-tool-group" data-reading-anchor={`${run.id}:tools:${steps[0].key}`}>
        <button type="button" className="cli-tool-group-toggle" aria-label={`${label}${failures ? ` · ${failures} 项失败` : ''}${cancelled ? ' · 含已取消操作' : ''}`} aria-expanded={open} aria-controls={panelID} onClick={() => setManualOpen(!open)}>
            {running ? <InlineLoading /> : <ProcessIcon tool />}
            <span>{label}{failures > 0 && <span className="cli-tool-failure-count"> · {failures} 项失败</span>}{cancelled && <span> · 含已取消操作</span>}</span>
            <svg className="cli-tool-group-chevron" width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" aria-hidden="true"><path d="m6 4 4 4-4 4" /></svg>
        </button>
        <div id={panelID} hidden={!open} className="cli-tool-group-records">
            {open && steps.map((step) => <ToolStep key={step.key} step={step} settled={settled} uncertain={uncertain} />)}
        </div>
    </section>;
}

export function RunTimeline({ latest = false, run, state, answer, answerCreatedAt, onCancel, onOpenFile, refreshing, loadRunEvents = conversationAPI.events }: { latest?: boolean; onRetrySend?: () => void; loadRunEvents?: LoadRunEvents; onCheck?: () => void; refreshing?: boolean; run: Run; state: Snapshot; answer?: string; answerCreatedAt?: string; onCancel: () => void; onOpenFile?: OpenConversationFile }) {
    const presentReply = useContext(ReplyPresentationContext);
    const settled = terminal(run.status);
    const [expanded, setExpanded] = useExpanded(`${run.id}:process`);
    const memory = useContext(TimelineMemory);
    const remembered = memory?.history.get(run.id);
    // Only tool groups auto-collapse; narrative progress stays readable.
    const mountedLive = useRef(!settled);
    const initiallyOpen = useRef(!settled || Boolean(state.events?.[run.id]?.length));
    const open = expanded ?? initiallyOpen.current;
    const panelID = useId();
    const [history, setHistory] = useState<RunEvent[]>(remembered?.events ?? (settled ? state.events?.[run.id] ?? [] : []));
    const [historyLoadedFor, setHistoryLoadedFor] = useState(remembered ? `${run.id}:${remembered.status}` : '');
    const pendingPage = useRef(remembered?.nextPage);
    const [historyError, setHistoryError] = useState(false);
    const [loading, setLoading] = useState(false);
    const [moreRequested, setMoreRequested] = useState(false);
    const [retry, setRetry] = useState(0);
    const [exhausted, setExhausted] = useState(remembered?.exhausted ?? false);
    const through = history[history.length - 1]?.seq ?? 0;
    const hasMore = !exhausted && through < run.persisted_through_seq;
    const showMoreControl = settled && Boolean(historyLoadedFor || moreRequested) && (hasMore || loading || historyError);
    const loadMore = () => {
        if (loading) return;
        setMoreRequested(true);
        setLoading(true);
        setHistoryError(false);
        setHistoryLoadedFor('');
        setRetry(value => value + 1);
    };
    // Live events come from ConversationSession. Historical details are fetched
    // only after expansion, one bounded page at a time, cached across collapse.
    useEffect(() => {
        if (!settled || !open || historyLoadedFor === `${run.id}:${run.status}`) return;
        let disposed = false;
        setLoading(true); setHistoryError(false);
        void (async () => {
            let cursor = through;
            const page: RunEvent[] = [];
            let nextPage = pendingPage.current ?? await loadRunEvents(run.id, cursor);
            let exhausted = false;
            // Byte limits can produce short pages. Read through those and keep
            // one page ahead so the button always has actual events to reveal.
            while (!disposed) {
                const fresh = nextPage.filter((event) => event.run_id === run.id && event.seq > cursor);
                if (!fresh.length) { exhausted = true; nextPage = []; break; }
                if (page.length >= RUN_EVENTS_PAGE_SIZE) { nextPage = fresh; break; }
                page.push(...fresh);
                cursor = Math.max(...fresh.map((event) => event.seq));
                if (cursor >= run.persisted_through_seq) { exhausted = true; nextPage = []; break; }
                nextPage = await loadRunEvents(run.id, cursor);
            }
            return { page, exhausted, nextPage };
        })().then((result) => {
            if (!result) return;
            const { page, exhausted, nextPage } = result;
            if (disposed) return;
            const collected = [...new Map([...history, ...page].map((event) => [event.seq, event])).values()].sort((a, b) => a.seq - b.seq);
            memory?.history.set(run.id, { events: collected, status: run.status, exhausted, nextPage });
            pendingPage.current = nextPage;
            if (memory && memory.history.size > 50) memory.history.delete(memory.history.keys().next().value!);
            setExhausted(exhausted);
            setHistory(collected); setHistoryLoadedFor(`${run.id}:${run.status}`);
        }).catch(() => { if (!disposed) setHistoryError(true); }).finally(() => { if (!disposed) setLoading(false); });
        return () => { disposed = true; };
    }, [settled, open, run.id, retry, run.status, loadRunEvents]);
    const liveEvents = state.events?.[run.id];
    const events = useMemo(() => [...new Map([...history, ...(liveEvents ?? [])].filter((event) => event.run_id === run.id).map((event) => [event.seq, event])).values()].sort((a, b) => a.seq - b.seq), [history, liveEvents, run.id]);
    const answerText = answer ?? run.final_text ?? '';
    const finalText = isRunErrorText(run, answerText) ? '' : answerText;
    const workspaceRef = run.workspace_ref ?? events.find((event) => event.name === 'run.started')?.data.workspace_ref;
    const handleOpenFile = useCallback<OpenConversationFile>((href, _runID, _workspaceRef, previewHTML, previewImage) => {
        if (previewImage) { onOpenFile?.(href, run.id, typeof workspaceRef === 'string' ? workspaceRef : undefined, false, true); return; }
        if (previewHTML) onOpenFile?.(href, run.id, typeof workspaceRef === 'string' ? workspaceRef : undefined, true);
        else onOpenFile?.(href, run.id, typeof workspaceRef === 'string' ? workspaceRef : undefined);
    }, [onOpenFile, run.id, workspaceRef]);
    const openRunFile = onOpenFile ? handleOpenFile : undefined;
    const rawSteps = useMemo(() => timelineSteps(events, '').filter((step) => step.kind !== 'text' || !isRunErrorText(run, step.content)), [events, run.status, run.status_reason_code, run.status_reason_message]);
    const tail = rawSteps[rawSteps.length - 1];
    // Only exact equality is evidence that this streamed block is the final answer.
    // Retain its key, parent, spacing and reading anchor through live completion.
    const retainedAnswer = mountedLive.current && open && settled && !!finalText && tail?.kind === 'text' && tail.content === finalText;
    const steps = useMemo(() => retainedAnswer ? rawSteps : timelineSteps(events, settled ? finalText : '').filter((step) => step.kind !== 'text' || !isRunErrorText(run, step.content)), [rawSteps, retainedAnswer, events, settled, finalText, run.status, run.status_reason_code, run.status_reason_message]);
    const waitingCapacity = run.status === 'dispatched' && run.status_reason_code === 'no_capacity';
    const streaming = !waitingCapacity && !settled && !refreshing && !state.localFinished && !state.stopPending && (run.status === 'running' || run.status === 'dispatched');
    const parts = useMemo(() => groupTimeline(steps), [steps]);
    // Only a successful history read can establish that there is no process.
    // Internal events and final-answer deltas do not create an empty disclosure.
    const answerOnly = !mountedLive.current && run.status === 'completed' && Boolean(finalText.trim()) && historyLoadedFor === `${run.id}:${run.status}` && !historyError && !hasMore && steps.length === 0;
    const [now, setNow] = useState(Date.now());
    useEffect(() => { if (settled) return; const timer = setInterval(() => setNow(Date.now()), 1000); return () => clearInterval(timer); }, [settled]);
    const seconds = run.started_at ? Math.floor(((run.finished_at ? Date.parse(run.finished_at) : now) - Date.parse(run.started_at)) / 1000) : undefined;
    const duration = seconds !== undefined && Number.isFinite(seconds) ? `${seconds >= 60 ? `${Math.floor(Math.max(0, seconds) / 60)} 分钟 ` : ''}${Math.max(0, seconds) % 60} 秒` : '';
    const notice = runNotice(run);
    const progress = useMemo(() => runProgress(events), [events]);
    const liveProgress = run.status === 'running' && !state.localFinished && !state.stopPending;
    const displayLabel = notice?.title ?? (waitingCapacity ? '等待本机容量' : liveProgress ? progress.label : labels[run.status]) ?? '执行状态待确认';
    const heading = run.status === 'completed' ? (duration ? `用时 ${duration}` : '已完成') : `${displayLabel}${duration ? ` · ${settled ? '用时' : '已运行'} ${duration}` : ''}`;
    return <section className="cli-run" aria-label="执行回复" data-reading-anchor={`${run.id}:run`}
        data-message-role="助手" data-message-status={displayLabel} data-message-time={run.finished_at ?? run.started_at ?? answerCreatedAt}>
        {!answerOnly && <div className={`cli-run-heading status-${notice?.title === '执行中断' ? 'interrupted' : run.status}`}>
            {run.status === 'queued' ? <><span>{heading}</span><button onClick={onCancel}>取消排队</button></> : <button className="cli-process-toggle" aria-expanded={open} aria-controls={panelID} onClick={() => setExpanded(!open)}>{!settled && !refreshing && <InlineLoading />}<span>{refreshing && !settled ? '执行记录' : heading}</span><ChevronRight className="cli-process-chevron" size={12} aria-hidden="true" /></button>}
        </div>}
        {liveProgress && progress.retrying && !refreshing && <p role="status" className="cli-process-note">正在恢复本轮连接，已完成的操作会保留，请勿重复发送。</p>}
        {notice ? <RunNotice run={run} /> : run.status !== 'completed' && run.status_reason_message && <p role="status" className="cli-run-reason">{run.status_reason_message}</p>}
        {!answerOnly && open && run.status !== 'queued' && <div id={panelID} className="cli-process">
            {parts.map((step) => step.kind === 'tools' ? <ToolGroup key={step.key} steps={step.steps} closed={step.closed} run={run} refreshing={refreshing} /> : step.kind === 'cursor' && step.extension ? step.extension.method.startsWith('codex/') && step.extension.method !== 'codex/request_user_input' ? <CodexExtensionRecord key={step.key} extension={step.extension} onOpenFile={openRunFile} runID={run.id} /> : <CursorExtensionRecord key={step.key} extension={step.extension} settled={settled || run.status === 'stopping'} onOpenFile={openRunFile} runID={run.id} /> : step.kind === 'approval' ? <details key={step.key} className="cli-tool-step"><summary>{!step.done && !settled ? <InlineLoading /> : <ProcessIcon />}<span>{step.content}</span></summary>{step.detail && <pre>{step.detail}</pre>}</details> : <div key={step.key} data-reading-anchor={`${run.id}:step:${step.key}`} className={step.kind === 'thinking' ? 'cli-thinking-step' : 'cli-progress-step'}>{step.kind === 'thinking' && <div className="cli-thinking-label"><ProcessIcon />思考摘要</div>}<ConversationMarkdown streaming={streaming && step.key === tail?.key} previewHTML={retainedAnswer && step.key === tail?.key} onOpenFile={openRunFile} runID={run.id}>{presentReply(step.content, run.id)}</ConversationMarkdown></div>)}
            {loading && !remembered && !showMoreControl && <span className="cli-process-note"><InlineLoading /> 加载过程记录</span>}
            {showMoreControl && <div className="cli-process-pagination">
                <button type="button" className="cli-process-more" disabled={loading} aria-busy={loading} aria-controls={panelID} aria-describedby={historyError ? `${panelID}-history-error` : undefined} onClick={loadMore}>
                    <span className="cli-process-more-icon" aria-hidden="true">{loading ? <InlineLoading size={14} /> : historyError ? <IconRefresh size={14} stroke={1.5} /> : <IconChevronDown size={14} stroke={1.5} />}</span>
                    <span>{loading ? '加载中…' : historyError ? '重试加载' : '查看更多执行过程'}</span>
                </button>
                {historyError && <span id={`${panelID}-history-error`} className="cli-process-more-error" role="status">加载失败，已有记录仍可查看</span>}
            </div>}
            {historyError && !showMoreControl && <p role="status" className="cli-process-note">执行过程暂时无法加载；最终回复仍可查看。<button onClick={() => setRetry((value) => value + 1)}>重试</button></p>}
            {!loading && !historyError && !steps.length && !notice && <p className={`cli-process-note${settled ? '' : ' cli-process-waiting'}`}>{settled ? '未提供可读过程记录；历史过程也可能已过保留期。' : '等待执行进度…'}</p>}
        </div>}
        {settled && finalText && !retainedAnswer && <article data-reading-anchor={`${run.id}:answer`} className="cli-assistant-message"><ConversationMarkdown previewHTML onOpenFile={openRunFile} runID={run.id}>{presentReply(finalText, run.id)}</ConversationMarkdown></article>}
        <ChangedFiles events={events} runID={run.id} onOpenFile={openRunFile} />
        {settled && <ReplyFooter runId={run.id} />}
        {settled && finalText && <MessageActions content={presentReply(finalText, run.id)} timestamp={run.finished_at ?? answerCreatedAt} assistant alwaysVisible={latest} />}
    </section>;
}

export function ConversationTurns({ onRetrySend, state, onCancel, onOpenFile, refreshing, onCheck, loadRunEvents }: { onRetrySend?: () => void; loadRunEvents?: LoadRunEvents; onCheck?: () => void; refreshing?: boolean; state: Snapshot; onCancel: (run: Run) => void; onOpenFile?: OpenConversationFile }) {
    const presentReply = useContext(ReplyPresentationContext);
    const users = new Set(state.messages.filter((m) => m.role === 'user').flatMap((m) => [m.id, m.run_id]));
    const paired = new Map((state.runs ?? []).filter((run) => users.has(run.user_message_id) || users.has(run.id)).map((run) => [run.id, run]));
    const byMessage = new Map([...paired.values()].map((run) => [run.user_message_id, run]));
    const answers = new Map(state.messages.filter((m) => m.role === 'assistant').map((m) => [m.run_id, m]));
    const messages = state.pendingSend && !state.messages.some(m => m.client_request_id && m.client_request_id === state.pendingSend?.client_request_id) ? [...state.messages, state.pendingSend] : state.messages;
    const visibleMessages = messages.filter(message => !(message.role !== 'user' && message.run_id && paired.has(message.run_id)));
    return <>{visibleMessages.map((message, index) => {
        const latest = index === visibleMessages.length - 1;
        const run = message.role === 'user' ? (byMessage.get(message.id) ?? paired.get(message.run_id ?? '')) : undefined;
        const answer = run ? answers.get(run.id) : undefined;
        const inlineSkillIDs = message.role === 'user' ? new Set(positionedMessageSkills(message).map((item) => item.skill_id)) : new Set<string>();
        return <div key={message.id} data-reading-anchor={message.id}
            data-message-nav={message.role === 'user' ? messageExcerpt(message.content, message.content_meta?.images?.length ? '图片消息' : '消息') : undefined}
            data-message-role="用户" data-message-time={message.created_at} data-message-status={run ? runNotice(run)?.title ?? labels[run.status] : undefined}>
            <div className={`cli-message-group${message.role === 'user' ? ' cli-message-group-user' : ''}`}>
                <article data-reading-anchor={`${message.id}:message`} className={message.role === 'user' ? 'cli-user-message' : 'cli-assistant-message'}><MessageImages images={message.content_meta?.images} />{message.role === 'user' ? <MessageResources meta={message.content_meta && { ...message.content_meta, skills: message.content_meta.skills?.filter((skill) => !inlineSkillIDs.has(skill.id ?? '')) }} /> : <>{message.content_meta?.agent && <small>@ {message.content_meta.agent.name} </small>}{message.content_meta?.skills?.map((skill, index) => <small key={index}>{skill.name} </small>)}{message.content_meta?.materials?.map((item) => <small className="cli-message-material" key={item.id} title={`发送时的资料快照 · ${item.version || ''}`}>{item.name}</small>)}</>}{inlineSkillIDs.size ? <MessageSkillContent message={message} /> : <ConversationMarkdown previewHTML={message.role === 'assistant'} onOpenFile={onOpenFile} runID={run?.id ?? message.run_id}>{message.role === 'assistant' ? presentReply(message.content, message.run_id) : message.content}</ConversationMarkdown>}</article>
                {message.role === 'assistant' && <ReplyFooter runId={message.run_id} />}
                {message.delivery && <SendStatus message={message} retry={onRetrySend} />}
                <MessageActions content={message.role === 'assistant' ? presentReply(message.content, message.run_id) : message.content} timestamp={message.created_at} assistant={message.role === 'assistant'} alwaysVisible={latest && (!run || run.status === 'queued')} />
            </div>
            {run?.status === 'queued' && <div className="cli-send-status" role="status">{state.queuePaused ? '已发送，队列已暂停' : '已发送，等待启动'}</div>}
            {run && run.status !== 'queued' && <RunTimeline latest={latest} loadRunEvents={loadRunEvents} key={run.id} onCheck={onCheck} refreshing={refreshing} run={run} state={state} answer={answer?.content} answerCreatedAt={answer?.created_at} onOpenFile={onOpenFile} onCancel={() => onCancel(run)} />}
        </div>;
    })}</>;
}
