import { useState } from 'react';
import { Button, Checkbox, Input, Radio, RadioGroup } from '@gate/gate-ui';
import { ConversationMarkdown, type OpenConversationFile } from './ConversationMarkdown';
import { EmptyState } from '@/ui/EmptyState';

export type CursorTodo = { id: string; content: string; status: string };
type Question = { id: string; prompt: string; options: { id: string; label: string; description?: string }[]; allowMultiple?: boolean; allowText?: boolean; isSecret?: boolean };
export type InteractionResponse = { outcome: 'answered' | 'skipped' | 'accepted' | 'rejected' | 'cancelled'; answers?: { questionId: string; selectedOptionIds?: string[]; text?: string }[] };
export type CursorExtension = { method: string; details: Record<string, unknown>; response?: InteractionResponse };
const text = (value: unknown) => typeof value === 'string' ? value : '';
const statuses: Record<string, string> = { pending: '待处理', in_progress: '进行中', completed: '已完成', cancelled: '已取消' };
export function CursorTodos({ todos }: { todos: CursorTodo[] }) {
    return todos.length ? <ul className="cli-cursor-todos">{todos.map(todo => <li key={todo.id}><span>{statuses[todo.status] || '状态未知'}</span> {todo.content}</li>)}</ul> : <EmptyState />;
}
function PlanContent({ details }: { details: Record<string, unknown> }) {
    const phases = Array.isArray(details.phases) ? details.phases as { name: string; todos: CursorTodo[] }[] : [];
    return <>{text(details.overview) && <p>{text(details.overview)}</p>}<ConversationMarkdown>{text(details.plan)}</ConversationMarkdown>{Array.isArray(details.todos) && details.todos.length > 0 && <CursorTodos todos={details.todos as CursorTodo[]} />}{phases.map((phase, index) => <div key={index}><strong>{phase.name}</strong><CursorTodos todos={phase.todos} /></div>)}</>;
}
export function CursorInteractionCard({ id, kind, details, busy, onRespond }: { id: string; kind: string; details: Record<string, unknown>; busy: boolean; onRespond: (response: InteractionResponse) => void }) {
    const [freeText, setFreeText] = useState<Record<string, string>>({});
    const codex = kind === 'codex/request_user_input';
    const [selected, setSelected] = useState<Record<string, string[]>>({});
    const questions = Array.isArray(details.questions) ? details.questions as Question[] : [];
    const plan = kind === 'cursor/create_plan';
    const valid = questions.length > 0 && questions.every(question => (selected[question.id]?.length ?? 0) > 0 || (question.allowText && !!freeText[question.id]?.trim()));
    return <div className="cli-approval-card cli-cursor-interaction">
        <strong>{plan ? 'Cursor 请求确认计划' : text(details.title) || `${codex ? 'Codex' : 'Cursor'} 需要你的回答`}</strong>
        {codex && details.isBlocking === false && <p>Codex 可继续执行；请求结束前仍可提交回答。</p>}
        {plan ? <><p>{text(details.name)}</p><PlanContent details={details} /></> : questions.map(question => <fieldset key={question.id} disabled={busy}>
            <legend>{question.prompt}{question.options?.length ? question.allowMultiple ? '（可多选）' : '（单选）' : '（填写回答）'}</legend>
            {question.allowMultiple ? (question.options ?? []).map(option => <label key={option.id}><Checkbox aria-label={option.label} checked={selected[question.id]?.includes(option.id) ?? false} disabled={busy} onChange={checked => setSelected(current => ({ ...current, [question.id]: checked ? [...(current[question.id] ?? []), option.id] : (current[question.id] ?? []).filter(value => value !== option.id) }))} />{option.label}</label>) : <RadioGroup name={`${id}-${question.id}`} value={selected[question.id]?.[0] ?? ''} onChange={value => { setSelected(current => ({ ...current, [question.id]: [String(value)] })); setFreeText(current => ({ ...current, [question.id]: '' })); }}>{(question.options ?? []).map(option => <label key={option.id}><Radio value={option.id} disabled={busy} aria-label={option.label} />{option.label}{option.description && <small>{option.description}</small>}</label>)}</RadioGroup>}
            {question.allowText && <label>{question.options?.length ? '或自行填写' : '回答'}<Input aria-label={`${question.prompt}：填写回答`} htmlType={question.isSecret ? 'password' : 'text'} maxLength={8192} autoComplete="off" disabled={busy} value={freeText[question.id] ?? ''} onChange={event => { setFreeText(current => ({ ...current, [question.id]: event.target.value })); setSelected(current => ({ ...current, [question.id]: [] })); }} /></label>}
            {question.isSecret && <p>此回答仅传给本机 Codex，平台历史会隐藏内容。</p>}
        </fieldset>)}
        <div className="cli-action-group">
            <Button className="cli-secondary" disabled={busy} onClick={() => onRespond({ outcome: 'cancelled' })}>取消交互</Button>
            <Button className="cli-secondary" disabled={busy} onClick={() => onRespond({ outcome: plan ? 'rejected' : 'skipped' })}>{plan ? '拒绝计划' : '跳过问题'}</Button>
            <Button className="cli-primary" disabled={busy || (!plan && !valid)} onClick={() => onRespond(plan ? { outcome: 'accepted' } : { outcome: 'answered', answers: questions.map(question => ({ questionId: question.id, ...(freeText[question.id] ? { text: freeText[question.id] } : { selectedOptionIds: selected[question.id] }) })) })}>{busy ? '提交中…' : plan ? '批准计划' : '提交回答'}</Button>
        </div>
    </div>;
}
export function CursorExtensionRecord({ extension, settled, onOpenFile, runID }: { extension: CursorExtension; settled: boolean; onOpenFile?: OpenConversationFile; runID: string }) {
    const { method, details, response } = extension;
    if (method === 'cursor/update_todos') return <section className="cli-cursor-record" aria-label="Cursor 执行待办"><strong>执行待办</strong><CursorTodos todos={(details.todos as CursorTodo[]) ?? []} /></section>;
    if (method === 'cursor/task') return <details className="cli-tool-step"><summary>子任务：{text(details.description) || 'Cursor 子任务'}</summary>{text(details.prompt) && <p>{text(details.prompt)}</p>}{text(details.agentId) && <p>子任务 ID：{text(details.agentId)}</p>}{typeof details.durationMs === 'number' && <p>用时：{Math.max(0, details.durationMs) / 1000} 秒</p>}</details>;
    if (method === 'cursor/generate_image') return <section className="cli-cursor-record" aria-label="Cursor 图片输出"><strong>图片输出</strong><p>{text(details.description)}</p>{text(details.filePath) ? <button type="button" className="cli-file-link" disabled={!onOpenFile} onClick={() => onOpenFile?.(text(details.filePath), runID, undefined, false, true)}>查看图片：{text(details.filePath)}</button> : <p>未提供可查看的图片路径</p>}</section>;
    const outcomes: Record<string, string> = { answered: '已回答', skipped: '已跳过', accepted: '已批准', rejected: '已拒绝', cancelled: '已取消' };
    const status = response ? outcomes[response.outcome] || '已结束' : settled ? '交互已结束' : '等待你处理';
    const questions = (details.questions as Question[]) ?? [];
    return <details className="cli-tool-step"><summary>{method === 'cursor/create_plan' ? '计划确认' : '问题确认'} · {status}</summary>{method === 'cursor/create_plan' ? <PlanContent details={details} /> : questions.map(question => {
        const answer = response?.answers?.find(answer => answer.questionId === question.id);
        return <div key={question.id}><p>{question.prompt}</p>{answer && <p>回答：{answer.text || (answer.selectedOptionIds ?? []).map(id => question.options?.find(option => option.id === id)?.label || id).join('、')}</p>}</div>;
    })}</details>;
}
