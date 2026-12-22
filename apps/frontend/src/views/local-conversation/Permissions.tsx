import { CursorInteractionCard, type InteractionResponse } from './CursorExtensions';
import { useEffect, useRef, useState } from 'react';
import { Check, ChevronDown, Hand, ShieldCheck, ShieldAlert } from 'lucide-react';
import { PopupMenu, InlineLoading } from '@/ui';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { localGet } from './api';

export type PermissionMode = 'ask' | 'auto' | 'full';
export const permissionOptions = [
    { value: 'ask' as const, label: '请求批准', description: '允许修改工作目录；扩大文件写入或网络权限时询问', Icon: Hand },
    { value: 'auto' as const, label: '帮我批准', description: '由 Codex 自动审查风险，需要你决定时再询问', Icon: ShieldCheck },
    { value: 'full' as const, label: '完全访问', description: '允许访问网络及本机文件，不再请求命令和文件审批', Icon: ShieldAlert },
];
export function PermissionPicker({ value = 'ask', onChange, disabled, supportsAuto = false, supportsFull = true, needsUpgrade = false, provider = 'codex' }: { value?: PermissionMode; onChange: (value: PermissionMode) => void; disabled?: boolean; supportsAuto?: boolean; supportsFull?: boolean; needsUpgrade?: boolean; provider?: string }) {
    const [open, setOpen] = useState(false);
    const selected = permissionOptions.find(option => option.value === value) || permissionOptions[0];
    return <PopupMenu open={open && !disabled} onOpenChange={setOpen} disabled={disabled}>
        <PopupMenu.Trigger><button type="button" disabled={disabled} className={`cli-tool-trigger cli-permission-trigger ${value === 'full' ? 'cli-permission-full' : ''}`} aria-label={`执行权限：${selected.label}`}><selected.Icon size={13} /><span>{selected.label}</span><ChevronDown size={11} /></button></PopupMenu.Trigger>
        <PopupMenu.Content side="top" align="start" classNames={{ content: 'cli-request-popup cli-permission-popup' }} styles={{ content: { zIndex: APP_OVERLAY_Z_INDEX.requirementDetailModal } }} popupRender={() => <><div className="cli-request-hint">如何批准本机操作？</div>{permissionOptions.map(option => <button type="button" key={option.value} className="cli-request-option" aria-pressed={value === option.value} disabled={(option.value === 'auto' && !supportsAuto) || (option.value === 'full' && !supportsFull) || (provider === 'claude' && option.value !== 'ask')} onClick={() => { onChange(option.value); setOpen(false); }}><option.Icon size={16} /><span><strong>{option.label}</strong><small>{provider === 'claude' ? option.value === 'ask' ? '按 CLI 权限规则请求人工批准，仅允许此次操作' : '当前工具暂未支持' : <>{provider === 'cursor' ? option.value === 'auto' ? '由 Cursor 自动审查风险，需要你决定时再询问' : option.value === 'full' ? '允许访问网络及本机文件，保留 CLI 显式拒绝规则' : '按 CLI 权限规则请求人工批准，仅允许此次操作' : option.description}{(option.value === 'auto' && !supportsAuto || option.value === 'full' && !supportsFull) ? '（需更新 CLI 与 Gateway）' : ''}</>}</small></span>{value === option.value && <Check size={14} />}</button>)}<p className="cli-request-hint">{needsUpgrade ? '请更新并重启 Gateway，使权限配置生效。' : '仅对之后发送的消息生效，已排队和执行中的消息保持原配置。'}</p></>} />
    </PopupMenu>;
}

function describeApproval(details: Record<string, unknown>) {
    const labels: Record<string, string> = { action: '操作', locations: '涉及文件', truncated: '提示', changes: '文件改动', command: '执行命令', cwd: '工作目录', grantRoot: '写入目录', permissions: '申请权限', additionalPermissions: '额外权限', networkApprovalContext: '网络访问', proposedExecpolicyAmendment: '命令规则（此次不保存）', proposedNetworkPolicyAmendments: '网络规则（此次不保存）' };
    const hidden = new Set(['provider', 'threadId', 'turnId', 'itemId', 'reason', 'availableDecisions', 'environmentId', 'kind', 'startedAtMs', 'proposedExecpolicyAmendment']);
    if (details.command) hidden.add('commandActions');
    return Object.entries(details).filter(([key, value]) => !hidden.has(key) && value != null).map(([key, value]) => `${labels[key] || key}：${typeof value === 'string' ? value : JSON.stringify(value, null, 2)}`).join('\n');
}

type Approval = { id: string; run_id: string; kind: string; details: Record<string, unknown>; created_at: string };
export function ApprovalPanel({ runID }: { runID?: string }) {
    const [rows, setRows] = useState<Approval[]>([]);
    const [error, setError] = useState('');
    const [busy, setBusy] = useState('');
    const generation = useRef(0);
    const lock = useRef(false);
    const resolved = useRef(new Set<string>());
    useEffect(() => {
        const current = ++generation.current;
        setRows([]); setError(''); setBusy(''); lock.current = false; resolved.current = new Set();
        if (!runID) return;
        let loading = false;
        const refresh = async () => {
            if (loading) return; loading = true;
            try { const data = await localGet<{ items: Approval[] }>(`/approvals?run_id=${encodeURIComponent(runID)}`); if (generation.current === current) { setRows(data.items.filter(item => !resolved.current.has(item.id))); setError(''); } }
            catch { if (generation.current === current) setError('无法读取本机审批，请检查 Gateway 连接或更新 Gateway。'); }
            finally { loading = false; }
        };
        void refresh(); const timer = setInterval(() => void refresh(), 2000);
        return () => { generation.current++; clearInterval(timer); };
    }, [runID]);
    async function decide(row: Approval, decision: boolean | InteractionResponse) {
        if (lock.current) return;
        const current = generation.current; lock.current = true; setBusy(row.id); setError('');
        try { await localGet('/approvals', { run_id: row.run_id, id: row.id, ...(typeof decision === 'boolean' ? { allow: decision } : { response: decision }) }); if (generation.current === current) { resolved.current.add(row.id); setRows(items => items.filter(item => item.id !== row.id)); } }
        catch { if (generation.current === current) setError('确认失败或审批已失效，请核对当前状态后重试。'); }
        finally { if (generation.current === current) { lock.current = false; setBusy(''); } }
    }
    if (!runID || (!rows.length && !error)) return null;
    return <section className="cli-approval-panel" aria-label="操作审批" aria-live="polite">{rows.map(row => row.kind === 'cursor/ask_question' || row.kind === 'cursor/create_plan' || row.kind === 'codex/request_user_input' ? <CursorInteractionCard key={row.id} id={row.id} kind={row.kind} details={row.details} busy={!!busy} onRespond={response => void decide(row, response)} /> : <div className="cli-approval-card" key={row.id}><strong><Hand size={15} />需要你批准本机操作</strong><p>{row.kind.startsWith('cursor/') ? 'Cursor 请求执行以下操作。' : row.kind.includes('file') || row.kind.includes('Patch') ? 'Codex 请求批准文件修改。' : row.kind.includes('permissions') ? 'Codex 请求临时扩大本轮访问权限。' : row.kind.includes('elicitation') ? '工具请求你的确认。' : 'Codex 请求执行以下操作。'}</p>{typeof row.details.reason === 'string' && <p>{row.details.reason}</p>}<pre>{describeApproval(row.details)}</pre><div className="cli-action-group"><button type="button" className="cli-secondary" disabled={!!busy} onClick={() => void decide(row, false)}>拒绝</button><button type="button" className="cli-primary" disabled={!!busy} onClick={() => void decide(row, true)}>{busy === row.id ? <InlineLoading /> : row.kind.includes('permissions') ? '允许本轮所列权限' : '仅允许此次操作'}</button></div></div>)}{error && <p role="alert">{error}</p>}</section>;
}
