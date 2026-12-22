import { useEffect, useRef, useState } from 'react';
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, Input, Select } from '@gate/gate-ui';
import { Dialog } from '@/ui/Dialog';
import { EmptyState } from '@/ui/EmptyState';
import { SectionLoading } from '@/ui/SectionLoading';
import { InlineLoading } from '@/ui/InlineLoading';
import { AcceptanceTestBench } from './AcceptanceTestBench';
import { AcceptanceReviewerSelect } from './AcceptanceReviewerSelect';
import { createRuntimeUuid } from '@/utils/runtimeUuid';
import { getAcceptanceManagementCapabilities, getAcceptanceDiagnostics, createManualAcceptanceReview, overrideAcceptanceAssignee, type AcceptanceDiagnostic, type AcceptanceManagementOutcome } from '@/api/productAcceptanceReviewApi';

const uuidPattern = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
export function acceptanceRequirementID(value: string): string | null {
    let candidate = value.trim();
    if (!uuidPattern.test(candidate)) {
        try { const url = new URL(candidate); candidate = url.searchParams.get('previewRequirementId') ?? url.searchParams.get('requirementId') ?? url.pathname.split('/').filter(Boolean).slice(-1)[0] ?? ''; }
        catch { return null; }
    }
    return uuidPattern.test(candidate) && candidate.replace(/-/g, '') !== '0'.repeat(32) ? candidate.toLowerCase() : null;
}
function taskLink(missionId?: string, spaceId?: string) {
    return missionId && spaceId ? `/project-space/tasks?spaceId=${encodeURIComponent(spaceId)}&independentTask=${encodeURIComponent(missionId)}` : null;
}
const failureStatus = (error: unknown) => (error as {status?: number; response?: {status?: number}})?.status ?? (error as {response?: {status?: number}})?.response?.status;
const errorText = (error: unknown) => error instanceof Error ? error.message : '加载失败，请重试';
const diagnosticLabels: Record<string,string> = {
    primary_pd_missing: '需求尚未明确主执行 PD。', primary_pd_ambiguous: '需求存在多名主执行 PD，需要明确唯一主执行人。',
    primary_pd_invalid: '主执行 PD 当前不满足人员资格。', report_evidence_missing: '缺少 PD 验收完成时的报告依据。',
    grade_invalid: '需求等级缺失或无效。', business_missing: '需求主导业务线缺失或无效。',
    notification_failed: '通知投递暂未成功，系统将自动重试。',
    source_reconciliation_failed: '需求资格重核暂未完成，系统将自动重试。',
    identity_reconciliation_failed: '人员变更重核暂未完成，系统将自动重试。',
};

export function AcceptanceManagementEntry({ userId, enabled = true }: {userId: string; enabled?: boolean}) {
    const client = useQueryClient();
    const [open, setOpen] = useState(false);
    const [testOpen, setTestOpen] = useState(false);
    const [busy, setBusy] = useState(false);
    const [hasDraft, setHasDraft] = useState(false);
    const [discardClose, setDiscardClose] = useState(false);
    useEffect(() => { setTestOpen(false); setOpen(false); setBusy(false); setHasDraft(false); setDiscardClose(false); }, [userId]);
    const prefix = ['acceptance-management', userId];
    const capabilities = useQuery({queryKey: [...prefix, 'capabilities'], queryFn: ({signal}) => getAcceptanceManagementCapabilities(signal), enabled: enabled && Boolean(userId), retry: false});
    useEffect(() => () => { client.removeQueries({queryKey: ['acceptance-management', userId]}); }, [client, userId]);
    const clearPrivate = () => { client.removeQueries({queryKey: [...prefix, 'diagnostics']}); client.removeQueries({queryKey: [...prefix, 'reviewers']}); client.removeQueries({queryKey: [...prefix, 'missed-schedules']}); };
    useEffect(() => { if (!enabled || !userId || capabilities.isError || capabilities.data?.canManage === false) { clearPrivate(); setOpen(false); setDiscardClose(false); } }, [capabilities.data?.canManage, capabilities.isError, userId, enabled]);
    useEffect(() => { if (!capabilities.data?.canTest || !enabled) setTestOpen(false); }, [capabilities.data?.canTest, enabled]);
    if (!enabled || !userId) return null;
    if (capabilities.isError) return <Button type="text" size="xs" onClick={() => void capabilities.refetch()}>验收管理权限加载失败，重试</Button>;
    if (!capabilities.data?.canManage) return null;
    return <>
        <Button size="xs" onClick={() => setOpen(true)}>产品验收复核管理</Button>
        {capabilities.data.canTest && <Button size="xs" onClick={() => setTestOpen(true)}>验收测试台</Button>}
        <Dialog open={testOpen} onOpenChange={setTestOpen}><Dialog.Content title="产品验收复核测试台" type="lg" zIndex={1400} styles={{content: {width: 'min(1200px, calc(100vw - 32px))', maxWidth: 'min(1200px, calc(100vw - 32px))'}}}>
            {testOpen && <AcceptanceTestBench key={userId} userId={userId} onForbidden={() => { setTestOpen(false); void capabilities.refetch(); }} />}
        </Dialog.Content></Dialog>
        <Dialog open={open} onOpenChange={next => { if (!busy) { if (!next && hasDraft) { setDiscardClose(true); return; } setOpen(next); if (!next) clearPrivate(); } }}>
            <Dialog.Content title="产品验收复核管理" type="lg" zIndex={1400} closeOnEscape={!busy && !discardClose} closeOnClickOutside={!busy && !discardClose}>
                {open && <AcceptanceManagementBody key={userId} userId={userId} onDraftChange={setHasDraft} onBusyChange={setBusy} onForbidden={() => { clearPrivate(); void capabilities.refetch(); }} />}
            </Dialog.Content>
        </Dialog>
        <Dialog open={discardClose} onOpenChange={setDiscardClose}><Dialog.Content title="放弃未保存的处置原因？" type="sm" zIndex={1450}>
            <p>关闭后将清除尚未提交的原因。</p>
            <Dialog.Footer><Button onClick={() => setDiscardClose(false)}>继续填写</Button><Button onClick={() => { setDiscardClose(false); setHasDraft(false); setOpen(false); clearPrivate(); }}>放弃并关闭</Button></Dialog.Footer>
        </Dialog.Content></Dialog>
    </>;
}

function AcceptanceManagementBody({userId, onBusyChange, onDraftChange, onForbidden}: {userId: string; onBusyChange: (busy: boolean) => void; onDraftChange: (dirty: boolean) => void; onForbidden: () => void}) {
    const [mode, setMode] = useState<'list' | 'manual' | 'assign'>('list');
    const [selected, setSelected] = useState<AcceptanceDiagnostic>();
    const [outcome, setOutcome] = useState<AcceptanceManagementOutcome>();
    const diagnostics = useInfiniteQuery({
        queryKey: ['acceptance-management', userId, 'diagnostics'], initialPageParam: undefined as string | undefined,
        queryFn: ({pageParam, signal}) => getAcceptanceDiagnostics({cursor: pageParam, pageSize: 25}, signal),
        getNextPageParam: last => last.hasMore ? last.nextCursor : undefined, retry: false,
    });
    const forbidden = failureStatus(diagnostics.error) === 403;
    useEffect(() => { if (forbidden) { setSelected(undefined); setOutcome(undefined); onForbidden(); } }, [forbidden]);
    const onSaved = (response: AcceptanceManagementOutcome) => { setOutcome(response); setSelected(undefined); setMode('list'); void diagnostics.refetch(); window.dispatchEvent(new Event('aicp:list-refresh')); };
    const link = taskLink(outcome?.missionId, outcome?.spaceId);
    if (forbidden) return <div role="alert">当前无权查看产品验收复核管理，请重新加载权限。</div>;
    if (mode !== 'list') return <AcceptanceAssignmentForm key={selected?.id ?? 'manual'} userId={userId} selected={mode === 'assign' ? selected : undefined} onCancel={() => { setSelected(undefined); setMode('list'); }} onSaved={onSaved} onBusyChange={onBusyChange} onDraftChange={onDraftChange} onForbidden={onForbidden} />;
    return <div className="flex flex-col gap-3">
        <div className="flex items-center justify-between gap-2"><span>异常与待处理</span><div className="flex gap-2"><Button size="xs" disabled={diagnostics.isFetching} onClick={() => void diagnostics.refetch()}>刷新</Button><Button size="xs" onClick={() => { setSelected(undefined); setOutcome(undefined); setMode('manual'); }}>人工新增</Button></div></div>
        {outcome && <div role="status">{outcome.existing ? '已有复核安排，已保留原安排。' : outcome.missionId ? '已创建验收复核任务。' : '已保存指派，系统将继续创建任务。'}{link && <a className="ml-2" href={link} target="_blank" rel="noopener noreferrer">查看任务</a>}</div>}
        {diagnostics.isPending ? <SectionLoading /> : diagnostics.isError ? <div role="alert">{errorText(diagnostics.error)}<Button size="xs" type="text" onClick={() => void diagnostics.refetch()}>重试加载</Button></div> : <>
            {!diagnostics.data?.pages.some(page => page.entries.length) ? <EmptyState label="暂无待处理异常" /> : <ul className="m-0 flex max-h-[480px] list-none flex-col gap-3 overflow-auto p-0">
                {diagnostics.data.pages.flatMap(page => page.entries).map(entry => {
                    const href = taskLink(entry.missionId, entry.spaceId);
                    return <li key={`${entry.kind}:${entry.id}`} className="rounded-lg border border-solid border-[var(--color-line-divider-strong)] p-3">
                        <div className="font-medium">{entry.requirementNo} {entry.title}</div>
                        <div className="mt-1 text-xs text-[var(--color-text-text-secondary)]">{entry.kind === 'candidate' ? '资格异常' : entry.kind === 'delivery' ? '通知异常' : entry.kind === 'source_change' ? '需求重核异常' : entry.kind === 'identity_change' ? '人员重核异常' : '复核安排待处理'}{entry.role ? ` · ${entry.role === 'owner' ? 'Owner' : 'Leader'}` : ''}</div>
                        {entry.message && <p className="my-2 break-words text-xs">{diagnosticLabels[entry.message] ?? entry.message}</p>}
                        {(entry.kind === 'delivery' || entry.kind === 'source_change' || entry.kind === 'identity_change') && <div className="my-2 text-xs text-[var(--color-text-text-secondary)]">
                            {Number.isSafeInteger(entry.attempts) && entry.attempts! > 0 ? entry.kind === 'delivery' ? `已尝试 ${entry.attempts} 次。` : `连续失败 ${entry.attempts} 次。` : '重试进度暂不可用。'}
                            {entry.nextAttemptAt && Number.isFinite(Date.parse(entry.nextAttemptAt)) ? <span>下次重试时间：<time dateTime={entry.nextAttemptAt}>{new Date(entry.nextAttemptAt).toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai', hour12: false })}（上海时间）</time></span> : null}
                        </div>}
                        {entry.kind === 'source_change' || entry.kind === 'identity_change' ? <span className="text-xs text-[var(--color-text-text-secondary)]">重核成功后自动移出异常列表，不改变已冻结的抽选结果。</span> : href ? <a href={href} target="_blank" rel="noopener noreferrer">打开任务处理</a> : entry.kind === 'selection' && entry.selectionId && !entry.missionId ? <Button size="xs" onClick={() => { setSelected(entry); setOutcome(undefined); setMode('assign'); }}>指派复核人</Button> : <span className="text-xs text-[var(--color-text-text-secondary)]">{entry.missionId ? '任务链接暂不可用，请刷新后重试。' : entry.kind === 'candidate' ? '补齐验收依据或修复资格后进入后续批次。' : '修复通知配置后按原任务重试，不重复建单。'}</span>}
                    </li>;
                })}
            </ul>}
            {diagnostics.hasNextPage && <Button size="xs" disabled={diagnostics.isFetchingNextPage} onClick={() => void diagnostics.fetchNextPage()}>{diagnostics.isFetchingNextPage ? <InlineLoading /> : null}加载更多异常</Button>}
        </>}
    </div>;
}

function AcceptanceAssignmentForm({userId, selected, onSaved, onCancel, onBusyChange, onDraftChange, onForbidden}: {userId: string; selected?: AcceptanceDiagnostic; onSaved: (outcome: AcceptanceManagementOutcome) => void; onCancel: () => void; onBusyChange: (busy: boolean) => void; onDraftChange: (dirty: boolean) => void; onForbidden: () => void}) {
    const [requirement, setRequirement] = useState('');
    const [role, setRole] = useState<'owner' | 'leader'>('owner');
    const [reviewer, setReviewer] = useState<string | null>(null);
    const [reason, setReason] = useState('');
    const [busy, setBusy] = useState(false);
    const [discardBack, setDiscardBack] = useState(false);
    const [error, setError] = useState('');
    const lock = useRef(false);
    const attempt = useRef<{signature: string; key: string}>();
    useEffect(() => { onBusyChange(busy); }, [busy, onBusyChange]);
    useEffect(() => () => onBusyChange(false), [onBusyChange]);
    useEffect(() => { onDraftChange(Boolean(reason)); }, [reason, onDraftChange]);
    useEffect(() => () => onDraftChange(false), [onDraftChange]);
    const submit = async () => {
        if (lock.current) return;
        const requirementId = selected?.requirementId ?? acceptanceRequirementID(requirement);
        if (!requirementId) { setError('请输入有效的需求 ID 或需求链接'); return; }
        if (!reviewer || !reason.trim()) { setError('请选择实际复核人并填写原因'); return; }
        if (selected && (!selected.selectionId || !Number.isSafeInteger(selected.assignmentVersion) || selected.assignmentVersion < 0 || selected.missionId)) { setError('当前安排不可在此指派，请刷新后重试'); return; }
        const overrideInput = {reviewerId: reviewer, reason: reason.trim(), expectedVersion: selected?.assignmentVersion ?? 0};
        const manualInput = {requirementId, role, reviewerId: reviewer, reason: reason.trim()};
        const input = selected ? overrideInput : manualInput;
        const signature = JSON.stringify(input);
        if (attempt.current?.signature !== signature) attempt.current = {signature, key: createRuntimeUuid()};
        lock.current = true; setBusy(true); setError('');
        try {
            const response = selected ? await overrideAcceptanceAssignee(selected.selectionId!, {...overrideInput, idempotencyKey: attempt.current.key}) : await createManualAcceptanceReview({...manualInput, idempotencyKey: attempt.current.key});
            attempt.current = undefined; onSaved(response);
        } catch (failure) {
            if (failureStatus(failure) === 403) { setError('当前无权处理该复核安排'); onForbidden(); }
            else if (failureStatus(failure) === 409) { attempt.current = undefined; setError('复核安排已更新，请返回列表刷新后重新选择。'); }
            else setError(errorText(failure));
        } finally { lock.current = false; setBusy(false); }
    };
    return <><div className="flex flex-col gap-3">
        <div className="font-medium">{selected ? `指派复核人 · ${selected.requirementNo} ${selected.title}` : '人工新增验收复核'}</div>
        {!selected && <><label>需求 ID 或链接<Input aria-label="需求 ID 或链接" value={requirement} disabled={busy} onChange={event => setRequirement(event.target.value)} /></label><label>复核角色<Select aria-label="复核角色" value={role} data={[{value: 'owner', label: 'Owner'}, {value: 'leader', label: 'Leader'}]} disabled={busy} onChange={(value: string | null) => { if (value === 'owner' || value === 'leader') setRole(value); }} /></label></>}
        <label>实际复核人<AcceptanceReviewerSelect userId={userId} value={reviewer} onChange={setReviewer} disabled={busy} onForbidden={onForbidden} /></label>
        <label>操作原因<Input aria-label="操作原因" value={reason} maxLength={2000} disabled={busy} onChange={event => setReason(event.target.value)} /></label>
        {error && <div role="alert">{error}</div>}
        <div className="flex justify-end gap-2"><Button type="text" disabled={busy} onClick={() => { if (reason) setDiscardBack(true); else onCancel(); }}>返回列表</Button><Button disabled={busy || !reviewer || !reason.trim() || (!selected && !acceptanceRequirementID(requirement))} onClick={() => void submit()}>{busy ? <InlineLoading /> : null}{selected ? '确认指派' : '创建验收复核任务'}</Button></div>
    </div><Dialog open={discardBack} onOpenChange={setDiscardBack}><Dialog.Content title="放弃未保存的处置原因？" type="sm" zIndex={1450}>
        <p>返回后将清除尚未提交的原因。</p>
        <Dialog.Footer><Button onClick={() => setDiscardBack(false)}>继续填写</Button><Button onClick={onCancel}>放弃并返回</Button></Dialog.Footer>
    </Dialog.Content></Dialog></>;
}
