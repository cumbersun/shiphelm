import { ConversationMarkdown, type OpenConversationFile } from './ConversationMarkdown';
import { CursorTodos, type CursorExtension, type CursorTodo } from './CursorExtensions';
const text = (value: unknown) => typeof value === 'string' ? value : '';
const object = (value: unknown): Record<string, unknown> => value && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : {};
const statuses: Record<string, string> = { inProgress: '执行中', pendingInit: '准备中', running: '执行中', completed: '已完成', failed: '失败', errored: '失败', shutdown: '已关闭', notFound: '未找到', interrupted: '已中断' };
const tools: Record<string, string> = { spawnAgent: '启动子 Agent', sendInput: '向子 Agent 发送消息', wait: '等待子 Agent', closeAgent: '关闭子 Agent', resumeAgent: '恢复子 Agent' };
export function CodexExtensionRecord({ extension, onOpenFile, runID }: { extension: CursorExtension; onOpenFile?: OpenConversationFile; runID: string }) {
    const { method, details } = extension;
    if (details.truncated === true) return <p role="status">Codex 执行记录过大，部分内容未展示。</p>;
    if (method === 'codex/plan_progress') return <section className="cli-cursor-record" aria-label="Codex 执行计划"><strong>执行计划</strong>{text(details.explanation) && <p>{text(details.explanation)}</p>}<CursorTodos todos={(details.todos as CursorTodo[]) ?? []} /></section>;
    if (method === 'codex/plan_text') return <section className="cli-cursor-record" aria-label="Codex 方案"><strong>{details.completed ? 'Codex 方案' : 'Codex 正在拟定方案'}</strong><ConversationMarkdown onOpenFile={onOpenFile} runID={runID} streaming={details.completed !== true}>{text(details.plan)}</ConversationMarkdown></section>;
    if (method === 'codex/task') {
        const agents = object(details.agentsStates);
        const receivers = Array.isArray(details.receiverThreadIds) ? details.receiverThreadIds.map(text) : [text(details.receiverThreadId) || text(details.newThreadId)].filter(Boolean);
        return <details className="cli-tool-step"><summary>{tools[text(details.tool)] || '子 Agent 操作'} · {statuses[text(details.status)] || text(details.status) || '状态待确认'}</summary>{text(details.prompt) && <p>{text(details.prompt)}</p>}{text(details.model) && <p>模型：{text(details.model)}</p>}{receivers.map(id => { const agent = object(agents[id]); const status = text(agent.status) || text(details.agentStatus); return <div key={id}><p>子 Agent：{id}{status && ` · ${statuses[status] || status}`}</p>{text(agent.message) && <p>{text(agent.message)}</p>}</div>; })}</details>;
    }
    if (method === 'codex/generate_image') {
        const path = text(details.savedPath);
        const failure = object(details.failure);
        return <section className="cli-cursor-record" aria-label="Codex 图片输出"><strong>图片生成 · {statuses[text(details.status)] || text(details.status) || '状态待确认'}</strong>{text(details.revisedPrompt) && <p>{text(details.revisedPrompt)}</p>}{text(failure.message) && <p role="status">{text(failure.message)}</p>}{text(details.previewError) && <p role="status">{text(details.previewError)}</p>}{details.completed === true && path ? <button type="button" className="cli-file-link" disabled={!onOpenFile} onClick={() => onOpenFile?.(path, runID, undefined, false, true)}>查看图片：{path}</button> : details.completed === true && !path && <p>{details.fileId ? 'Codex 返回了图片附件引用，当前版本未提供可读取的本机路径。' : '未提供可查看的图片路径'}</p>}</section>;
    }
    return null;
}
