import { createRuntimeUuid } from '@/utils/runtimeUuid';
import { useEffect, useRef, useState } from 'react';
import { Button, Radio, Textarea } from '@gate/gate-ui';
import { useQueryClient } from '@tanstack/react-query';
import { saveMissionAcceptanceResult, type AcceptanceResult } from '@/api/taskMissionApi';
import { InlineLoading } from '@/ui/InlineLoading';
import { TaskDetailSection } from './TaskDetailLayout';
import { useRefreshTasks } from './taskManagementRuntime';
import type { IndependentTask, TaskContext } from './taskManagementModel';
import './missionAcceptance.css';

const RESULTS: Array<{ value: AcceptanceResult; label: string }> = [
    { value: 'passed', label: '通过' }, { value: 'conditional_passed', label: '条件通过' }, { value: 'failed', label: '不通过' }, { value: 'not_required', label: '不需要复验' },
];
function hasCurrentState(next: IndependentTask, previous: IndependentTask): boolean {
    return next.version >= previous.version
        && (next.acceptance?.resultVersion ?? 0) >= (previous.acceptance?.resultVersion ?? 0);
}

export function MissionAcceptancePanel({ task, disabled = false, onBusyChange }: {
    task: IndependentTask; context: TaskContext; disabled?: boolean; onBusyChange?: (busy: boolean) => void;
}) {
    const [current, setCurrent] = useState(task);
    const [pending, setPending] = useState(false);
    const [error, setError] = useState('');
    const [editingExemption, setEditingExemption] = useState(false);
    const [explanation, setExplanation] = useState(task.acceptance?.explanation ?? '');
    useEffect(() => { setEditingExemption(false); setExplanation(current.acceptance?.explanation ?? ''); }, [current.id, current.acceptance?.resultVersion]);
    const requestKey = useRef<{ signature: string; key: string }>();
    const lock = useRef(false);
    const operationVersion = useRef(0);
    const refresh = useRefreshTasks();
    const client = useQueryClient();
    useEffect(() => {
        setCurrent(previous => previous.id !== task.id || hasCurrentState(task, previous) ? task : previous);
    }, [task]);
    useEffect(() => { onBusyChange?.(pending); }, [pending, onBusyChange]);
    useEffect(() => () => onBusyChange?.(false), [onBusyChange]);
    useEffect(() => () => { operationVersion.current += 1; }, []);
    const acceptance = current.acceptance;
    if (current.taskType !== 'acceptance') return null;
    const canceled = current.status === 'canceled';
    const assigned = acceptance?.assignmentState === 'assigned';
    const versionsReady = Number.isSafeInteger(acceptance?.resultVersion) && (acceptance?.resultVersion ?? -1) >= 0;
    const canResult = Boolean(versionsReady && acceptance?.canSubmitAcceptance && assigned && !canceled);
    const readingExemption = acceptance?.result === 'not_required' && !editingExemption;
    const savedExemption = current.status === 'completed' && acceptance?.result === 'not_required'
        && explanation.trim() === (acceptance.explanation ?? '').trim();
    const refreshEvents = async () => {
        await Promise.all([
            refresh(undefined, { throwOnError: true }),
            client.invalidateQueries({ queryKey: ['activity-timeline', 'mission', current.id] }, { throwOnError: true }),
            acceptance?.requirementId ? client.invalidateQueries({ queryKey: ['activity-timeline', 'requirement', acceptance.requirementId] }, { throwOnError: true }) : Promise.resolve(),
            client.invalidateQueries({ queryKey: ['query-platform'] }, { throwOnError: true }),
        ]);
    };
    const perform = async (signature: string, operation: (key: string) => Promise<void>) => {
        if (lock.current || disabled) return;
        const version = ++operationVersion.current;
        lock.current = true; setPending(true); setError('');
        if (requestKey.current?.signature !== signature) requestKey.current = { signature, key: createRuntimeUuid() };
        try {
            await operation(requestKey.current.key);
            requestKey.current = undefined;
            // 保存响应已更新结果和任务缓存；外围查询的耗时不计入保存中。
            // 后续操作开始后，旧刷新失败也不能覆盖新操作的反馈。
            void refreshEvents().catch(() => {
                if (operationVersion.current === version) setError('已保存，刷新失败，请重新加载。');
            });
        }
        catch (failure) {
            const status = (failure as {status?: number; response?: {status?: number}})?.status ?? (failure as {response?: {status?: number}})?.response?.status;
            if (status === 409) { requestKey.current = undefined; setError('任务已被更新，请重新加载后再操作。'); }
            else setError(failure instanceof Error ? failure.message : '操作失败，请重试');
        } finally { lock.current = false; setPending(false); }
    };
    const saveResult = (result: AcceptanceResult, explanationText = '') => {
        const reason = explanationText.trim();
        if (result === 'not_required' && !reason) return;
        if (!canResult || !acceptance || (current.status === 'completed' && acceptance.result === result && (result !== 'not_required' || acceptance.explanation === reason))) return;
        void perform(`result:${result}:${reason}:${acceptance.resultVersion}`, async idempotencyKey => {
            const response = await saveMissionAcceptanceResult(current.id, { result, ...(result === 'not_required' ? {explanation: reason} : {}), expectedVersion: acceptance.resultVersion, idempotencyKey });
            const applyResponse = (previous: IndependentTask): IndependentTask => {
                if (previous.id !== current.id || response.resultVersion < (previous.acceptance?.resultVersion ?? 0)
                    || previous.version > current.version) return previous;
                return { ...previous, status: response.status ?? previous.status,
                    acceptanceResult: response.result,
                    acceptance: previous.acceptance ? { ...previous.acceptance, result: response.result, resultVersion: response.resultVersion, explanation: response.explanation ?? reason,
                        ...(response.status === 'completed' ? {canComplete:false} : {}) } : previous.acceptance };
            };
            setCurrent(applyResponse);
            setEditingExemption(false);
            client.setQueriesData<IndependentTask | IndependentTask[]>({queryKey:['independent-tasks']}, previous =>
                Array.isArray(previous) ? previous.map(applyResponse) : previous?.id === current.id ? applyResponse(previous) : previous);

        });
    };
    return <TaskDetailSection title="验收结果">
        {!acceptance || !versionsReady ? <div role="alert">验收信息暂不可用，请重新加载任务。</div> : <>
            <div role="radiogroup" tabIndex={-1} aria-label="验收结果" aria-busy={pending} className="mission-acceptance-results">
                {RESULTS.map(item => <Radio size={14} textSize={12} gap={6} key={item.value} name={`acceptance-${current.id}`} label={item.label} value={item.value} checked={editingExemption ? item.value === 'not_required' : acceptance.result === item.value} disabled={!canResult || pending || disabled} onChange={() => { if (item.value === 'not_required') { setEditingExemption(true); setError(''); } else { setEditingExemption(false); saveResult(item.value); } }} onClick={() => { if (item.value === 'not_required') { setEditingExemption(true); setError(''); } else if (acceptance.result === item.value) saveResult(item.value); }} styles={{ radio: { borderColor: 'var(--acceptance-color)', backgroundColor: 'transparent' }, icon: { color: 'var(--acceptance-color)' }, label: { color: 'inherit' } }} className={`mission-acceptance-choice mission-acceptance-${item.value}${(editingExemption ? item.value === 'not_required' : acceptance.result === item.value) ? ' is-selected' : ''}`} />)}
            </div>
            {(editingExemption || acceptance.result === 'not_required') && <div className="mission-acceptance-explanation">
                <label htmlFor={readingExemption ? undefined : `exemption-${current.id}`}>{readingExemption ? '不需要复验说明' : '不需要复验说明（必填）'}</label>
                {readingExemption ? <div className="mission-acceptance-explanation-content">{acceptance.explanation}</div> : <Textarea size="sm" placeholder="请说明不需要复验的原因" resize="vertical" id={`exemption-${current.id}`} value={explanation} disabled={!canResult || pending || disabled} aria-required="true" rows={3} onChange={event => { setExplanation(event.target.value); setEditingExemption(true); }} />}
                <div className="mission-acceptance-explanation-footer">
                    {readingExemption && canResult && <Button size="xs" type="text" disabled={pending || disabled} onClick={() => { setEditingExemption(true); setError(''); }}>编辑说明</Button>}
                    {!readingExemption && acceptance.result === 'not_required' && <Button size="xs" radius={6} type="secondary" disabled={pending || disabled} onClick={() => { setExplanation(acceptance.explanation ?? ''); setEditingExemption(false); setError(''); }}>取消</Button>}
                    {!readingExemption && canResult && !savedExemption && <Button size="xs" radius={6} type="primary" disabled={pending || disabled || !explanation.trim()} onClick={() => saveResult('not_required', explanation)}>{current.status === 'completed' ? '保存说明' : '保存说明并完成'}</Button>}
                </div>
            </div>}
            {pending && <div className="mission-acceptance-hint" role="status" aria-live="polite" aria-atomic="true">
                <InlineLoading aria-hidden="true" role="presentation" />正在保存验收结果…
            </div>}
        </>}
        {error && <div role="alert" className="mission-acceptance-error">{error}<Button size="xs" type="text" disabled={pending || disabled} onClick={() => { requestKey.current = undefined; setError(''); void refreshEvents().catch(() => setError('刷新失败，请重新加载。')); }}>重新加载</Button></div>}
    </TaskDetailSection>;
}
