import { useEffect, useId, useRef, useState } from 'react';
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, Input, Select } from '@gate/gate-ui';
import { Dialog } from '@/ui/Dialog';
import { EmptyState } from '@/ui/EmptyState';
import { SectionLoading } from '@/ui/SectionLoading';
import { InlineLoading } from '@/ui/InlineLoading';
import styles from './AcceptanceTestBench.module.css';
import { actTestBench, getTestBenchPage, getTestBenchSettings, type TestBenchAction, type TestBenchRow, type TestBenchView } from '@/api/acceptanceTestBenchApi';

const labels: Record<string, string> = {
    eligible: '符合条件', paused: '暂停入池', quarantined: '资格异常', excluded: '不参与', participated: '已参与', manual: '人工指定', reserved: '已冻结',
    snapshotting: '已冻结待抽样', sampled: '抽样完成', generating: '正在建单', completed: '已完成', completed_with_errors: '部分建单失败',
    owner: 'Owner', leader: 'Leader', mandatory: '必检', random: '随机抽检', not_selected: '未抽中', selected: '已抽中', assigned: '已指派', needs_assignment: '待 PMO 指派', created: '已建单', error: '处理失败',
    pending: '待处理', processing: '处理中', passed: '通过', conditional_passed: '条件通过', failed: '不通过', not_required: '不需要复验',
    generation_failed: '建单失败，请检查后端日志并恢复原批次', primary_pd_missing: '主执行 PD 缺失', primary_pd_ambiguous: '主执行 PD 不唯一',
    report_evidence_missing: '缺少完成时报告快照', grade_invalid: '需求等级无效', business_missing: '业务线缺失', primary_pd_invalid: '主执行 PD 无效',
};
const text = (value?: string) => value ? labels[value] ?? value : '—';
const taskHref = (row: TestBenchRow) => row.missionId && row.spaceId
    ? `/project-space/tasks?spaceId=${encodeURIComponent(row.spaceId)}&independentTask=${encodeURIComponent(row.missionId)}`
    : undefined;
const taskNumber = (number?: string) => number && /^\d+$/.test(number) ? `MIS-${number.padStart(4, '0')}` : number;

async function getBatchDecisions(runId: string, signal: AbortSignal) {
    const decisions: TestBenchRow[] = [];
    let cursor: string | undefined;
    for (;;) {
        const page = await getTestBenchPage({kind: 'selections', runId, cursor}, signal);
        decisions.push(...page.entries);
        if (!page.hasMore) return decisions;
        if (!page.nextCursor || page.nextCursor === cursor) throw new Error('批次日志分页无效');
        cursor = page.nextCursor;
    }
}
const formatTime = (value?: string) => value && Number.isFinite(Date.parse(value)) ? new Date(value).toLocaleString('zh-CN', {timeZone: 'Asia/Shanghai', hour12: false}) : '—';
const status = (error: unknown) => (error as {response?: {status?: number}; status?: number})?.response?.status ?? (error as {status?: number})?.status;
type TestBenchCommand = TestBenchAction | {action: 'run-all'; scenario: string; runDate: string} | {action: 'run-draw'; scenario: string; runDate: string};

function nextFriday() {
    const date = new Date();
    const local = new Date(date.toLocaleString('en-US', {timeZone: 'Asia/Shanghai'}));
    local.setDate(local.getDate() + (5 - local.getDay() + 7) % 7);
    return `${local.getFullYear()}-${String(local.getMonth() + 1).padStart(2, '0')}-${String(local.getDate()).padStart(2, '0')}`;
}
export function AcceptanceTestBench({userId, onForbidden}: {userId: string; onForbidden: () => void}) {
    const client = useQueryClient();
    const hintId = useId();
    const prefix = ['acceptance-testbench', userId];
    const [view, setView] = useState<TestBenchView>('candidates');
    const [runId, setRunId] = useState('');
    const [logRunId, setLogRunId] = useState('');
    const [scenario, setScenario] = useState('qa-flow');
    const [runDate, setRunDate] = useState(nextFriday);
    const runDateEdited = useRef(false);
    const [filter, setFilter] = useState('');
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const [message, setMessage] = useState('');
    const [confirmation, setConfirmation] = useState<TestBenchCommand>();
    const [denied, setDenied] = useState(false);
    const lock = useRef(false);
    const alive = useRef(true);
    useEffect(() => { alive.current = true; return () => { alive.current = false; client.removeQueries({queryKey: ['acceptance-testbench', userId]}); }; }, [client, userId]);
    const settings = useQuery({queryKey: [...prefix, 'settings'], queryFn: ({signal}) => getTestBenchSettings(signal), retry: false, enabled: !denied});
    useEffect(() => {
        if (!runDateEdited.current && settings.data?.nextScheduledDate) setRunDate(settings.data.nextScheduledDate);
    }, [settings.data?.nextScheduledDate]);
    const runs = useInfiniteQuery({queryKey: [...prefix, 'runs'], initialPageParam: undefined as string | undefined,
        queryFn: ({pageParam, signal}) => getTestBenchPage({kind: 'runs', cursor: pageParam}, signal), getNextPageParam: last => last.hasMore ? last.nextCursor : undefined, retry: false, enabled: !denied});
    const rows = useInfiniteQuery({queryKey: [...prefix, view, runId, filter], initialPageParam: undefined as string | undefined,
        queryFn: ({pageParam, signal}) => getTestBenchPage({kind: view, runId: runId || undefined, state: view === 'candidates' ? filter : undefined, cursor: pageParam}, signal),
        enabled: !denied && (view === 'candidates' || Boolean(runId)), getNextPageParam: last => last.hasMore ? last.nextCursor : undefined, retry: false});
    const showLog = Boolean(runId && runId === logRunId);
    const executionLog = useQuery({
        queryKey: [...prefix, 'execution-log', runId],
        queryFn: ({signal}) => getBatchDecisions(runId, signal),
        enabled: !denied && showLog && !busy,
        retry: false,
    });
    const failClosed = () => { setDenied(true); setRunId(''); setConfirmation(undefined); client.removeQueries({queryKey: prefix}); onForbidden(); };
    useEffect(() => {
        if ([settings.error, runs.error, rows.error, executionLog.error].some(failure => [403, 404].includes(status(failure) ?? 0))) failClosed();
    }, [settings.error, runs.error, rows.error, executionLog.error]);
    const runRows = runs.data?.pages.flatMap(page => page.entries) ?? [];
    const selectedRun = runRows.find(row => row.id === runId);
    const runState = selectedRun?.state;
    const mutate = async (input: TestBenchCommand) => {
        if (lock.current) return;
        lock.current = true; setBusy(true); setError(''); setMessage(''); setConfirmation(undefined);
        const oneClick = input.action === 'run-all' || input.action === 'run-draw';
        if (oneClick || input.action === 'clear') {
            setRunId('');
        }
        if (oneClick) setLogRunId('');
        let runAllBatchId: string | undefined;
        try {
            let outcome;
            let alreadyCompleted = false;
            if (input.action === 'run-all' || input.action === 'run-draw') {
                await actTestBench({action: 'refresh'});
                if (!alive.current) return;
                const batch = await actTestBench({action: 'establish', scenario: input.scenario, runDate: input.runDate});
                if (!alive.current) return;
                if (!batch.runId) throw new Error('测试批次未返回编号');
                runAllBatchId = batch.runId;
                setRunId(batch.runId);
                alreadyCompleted = batch.state === 'completed';
                if (input.action === 'run-draw') {
                    // Draw-only never invokes generation/recovery, including retries.
                    setLogRunId(batch.runId);
                    setView('selections');
                    outcome = batch.state === 'snapshotting' ? await actTestBench({action: 'sample', runId: batch.runId}) : batch;
                } else {
                    outcome = alreadyCompleted ? batch : await actTestBench({action: 'resume', runId: batch.runId});
                }
            } else {
                outcome = await actTestBench(input);
            }
            if (!alive.current) return;
            if (outcome.runId) setRunId(outcome.runId);
            if (input.action === 'run-all') {
                setLogRunId(runAllBatchId ?? '');
                setView('tasks');
            }
            if (input.action === 'clear') {
                setRunId('');
                setLogRunId('');
                setView('candidates');
                setFilter('');
                setMessage(outcome.cleared ? `已清空 ${outcome.cleared} 个测试批次，原需求可重新参与抽选。` : '当前没有测试批次可清空。');
            } else if (input.action === 'run-draw') {
                setMessage(outcome.state === 'sampled'
                    ? '抽选已完成，已停在创建任务前。本次未创建任务或发送通知。'
                    : '该场景本周的批次已进入建单阶段，以下展示原批次结果。本次未执行建单；如需仅验证抽选，请使用新的场景名。');
            } else if (alreadyCompleted) {
                setMessage(canDelete ? '该场景本周的批次已完成，以下是原批次结果。清空测试数据后可用同一场景重跑。' : '该场景本周的批次已完成。验证新需求时，请更换场景名后再执行。');
            } else if (input.action === 'refresh') {
                setMessage('抽选配置检查通过；资格将在冻结测试批次时判断。');
            } else {
                const showCounts = input.action === 'generate' || input.action === 'resume' || input.action === 'run-all';
                setMessage(`批次状态：${text(outcome.state)}${showCounts ? `；本次建单 ${outcome.created} 条，失败 ${outcome.failed} 条。` : '。'}`);
            }
            await client.invalidateQueries({queryKey: prefix});
            window.dispatchEvent(new Event('aicp:list-refresh'));
        } catch (failure) {
            if (!alive.current) return;
            if ([403, 404].includes(status(failure) ?? 0)) failClosed();
            else if (input.action === 'clear') {
                if (status(failure) === 409) setRunId(runId);
                setError(status(failure) === 409 ? '有测试批次正在执行，请等操作结束后再清空。' : '清空结果未确认，请刷新批次列表后重试。');
            }
            else if (oneClick && !runAllBatchId) setError('检查抽选配置或冻结测试批次的请求失败或超时，尚未确认批次；这不代表需求池为空。请用相同的场景名和模拟日期重试，避免重复创建批次。');
            else if (input.action === 'run-draw') setError('抽选结果尚未确认，请刷新查看原批次，或用相同场景和日期重试「一键模拟复验抽选」。本操作不会自动继续建单。');
            else setError(status(failure) === 409 ? '批次正在处理或已更新，请刷新；中断后恢复原批次。' : '操作未确认成功，请刷新查看原批次状态；已有批次请恢复执行。');
            void client.invalidateQueries({queryKey: prefix});
        } finally { lock.current = false; if (alive.current) setBusy(false); }
    };
    if (denied) return <div role="alert">测试台已关闭或当前账号无权访问。</div>;
    const canDelete = settings.data?.canDelete === true;
    const ready = settings.data?.ready === true;
    const tableRows = rows.data?.pages.flatMap(page => page.entries) ?? [];
    const configurationReason = settings.isPending ? '正在读取配置，请稍候。' : settings.isError ? '配置加载失败，请点击「重试配置」。' : !ready ? '请先补齐上方提示的执行配置。' : '';
    const batchReason = !runId ? '请先冻结并选择测试批次。' : !runState ? runs.isError ? '批次加载失败，请刷新列表。' : runs.isFetching ? '正在读取所选批次，请稍候。' : '所选批次不可用，请刷新列表并重新选择。' : '';
    const actionReasons = {
        refresh: busy ? '正在执行操作，请等待完成。' : configurationReason,
        establish: busy ? '正在执行操作，请等待完成。' : configurationReason || (!/^[A-Za-z0-9][A-Za-z0-9_-]{0,31}$/.test(scenario) ? '场景名须为 1–32 位字母、数字、下划线或短横线，并以字母或数字开头。' : !runDate ? '请先选择模拟抽选日期。' : ''),
        sample: busy ? '正在执行操作，请等待完成。' : batchReason || (runState === 'completed' ? '该批次已完成，不能重复抽样；请查看抽选结果或生成任务。' : runState !== 'snapshotting' ? '该批次已抽样，不能重抽；请继续创建临时任务或恢复原批次。' : ''),
        generate: busy ? '正在执行操作，请等待完成。' : batchReason || (runState === 'snapshotting' ? '请先执行「3. 执行抽样」。' : runState === 'completed' ? '该批次已完成，不能重复建单；请查看「生成任务」。' : !['sampled', 'generating', 'completed_with_errors'].includes(runState ?? '') ? '当前批次状态不支持建单，请刷新列表确认。' : ''),
        resume: busy ? '正在执行操作，请等待完成。' : batchReason || (runState === 'completed' ? '该批次已完成，无需恢复。' : ''),
    };
    const nextStep = busy ? '正在执行，请等待；若执行中断，请先刷新批次状态。' : !runId ? '先检查抽选配置，再冻结测试批次；已有批次可直接在下拉框选择。' : runState === 'snapshotting' ? '批次已冻结，下一步点击「3. 执行抽样」。' : runState === 'sampled' ? '抽选已完成，仅验证抽选可在此停止；需要建单时，再点击「4. 创建临时任务」。' : ['generating', 'completed_with_errors'].includes(runState ?? '') ? '下一步点击「4. 创建临时任务」；中断或失败时可恢复原批次。' : runState === 'completed' ? (canDelete ? '批次已完成，可查看任务或清空测试数据后重跑。' : '批次已完成，可查看抽选结果和生成任务；下一轮请使用新的测试需求。') : '请刷新列表并确认所选批次状态。';
    return <div className={styles.bench}>
        <section className={styles.panel} aria-label="验证设置">
            <h3 className={styles.heading}>验证设置</h3>
            <div className={styles.description}>
                范围：整个测试环境。复用正式流程，建单后可在任务管理操作，并按正常通知配置发送 Lark 通知给经办人。
                <br />仅验证抽选时，点击「一键模拟复验抽选」，完成后停在创建任务前，不发送通知。
                <br />同一场景、同一周复用原批次。{canDelete ? '清空测试数据后可用原需求重跑。' : '已参与需求不重复入池。同一周验证新需求时，请使用新的场景名。'}
                <br />抽样截止使用所选抽选日期及配置时刻（上海时间）；任务排期从实际创建日起计算，必检 3 个、抽检 5 个工作日。
            </div>
            {settings.isPending ? <SectionLoading /> : settings.isError ? <div role="alert">配置加载失败。<Button size="xs" onClick={() => void settings.refetch()}>重试配置</Button></div> : <div className={styles.settings}>
                首批范围起始：{settings.data?.initialWeekStart || '未配置'} · 调度规则（上海时间）：{settings.data?.schedule || '未配置'} · 自动抽选：{settings.data?.automaticEnabled ? '已开启（请关闭后测试）' : '未开启'}
                {!ready && <div role="alert">配置未就绪：{settings.data?.problem}</div>}
            </div>}
            <div className={styles.formRow}>
                <label className={styles.field}>场景名<Input size="sm" aria-label="场景名" value={scenario} maxLength={32} disabled={busy} onChange={e => setScenario(e.target.value)} /></label>
                <label className={styles.field}>模拟抽选日期<input className={styles.dateInput} type="date" aria-label="模拟抽选日期" value={runDate} disabled={busy} onChange={e => { runDateEdited.current = true; setRunDate(e.target.value); }} /></label>
                <Button size="sm" type="primary" disabled={Boolean(actionReasons.establish)} title={actionReasons.establish || undefined} aria-describedby={actionReasons.establish ? `${hintId}-establish` : undefined} onClick={() => setConfirmation({action: 'run-draw', scenario, runDate})}>一键模拟复验抽选</Button>
                <Button size="sm" type="secondary" disabled={Boolean(actionReasons.establish)} aria-describedby={actionReasons.establish ? `${hintId}-establish` : undefined} onClick={() => setConfirmation({action: 'run-all', scenario, runDate})}>一键执行复验</Button>
            </div>
        </section>
        <section className={styles.panel} aria-label="分步验证">
            <h3 className={styles.heading}>分步验证</h3>
            <div className={styles.batchToolbar}>
                <Select size="sm" className={styles.batchSelect} aria-label="测试批次" placeholder="选择测试批次" value={runId || null} data={runRows.map(row => ({value: row.id, label: `${row.title?.replace('testbench-v1/', '')} · ${formatTime(row.scheduledAt)} · ${text(row.state)}`}))} disabled={busy} onChange={(value: string | null) => setRunId(value ?? '')} />
                <Button size="xs" disabled={busy || runs.isFetching} onClick={() => void client.invalidateQueries({queryKey: prefix})}>刷新列表</Button>
                {runs.hasNextPage && <Button size="xs" disabled={runs.isFetchingNextPage} onClick={() => void runs.fetchNextPage()}>更多批次</Button>}
            </div>
            <div className={styles.steps}>
                <Button size="sm" type="secondary" disabled={Boolean(actionReasons.refresh)} title={actionReasons.refresh || undefined} aria-describedby={actionReasons.refresh ? `${hintId}-refresh` : undefined} onClick={() => setConfirmation({action: 'refresh'})}>1. 检查抽选配置</Button>
                <Button size="sm" type="secondary" disabled={Boolean(actionReasons.establish)} title={actionReasons.establish || undefined} aria-describedby={actionReasons.establish ? `${hintId}-establish` : undefined} onClick={() => setConfirmation({action: 'establish', scenario, runDate})}>2. 冻结测试批次</Button>
                <Button size="sm" type="secondary" disabled={Boolean(actionReasons.sample)} title={actionReasons.sample || undefined} aria-describedby={actionReasons.sample ? `${hintId}-sample` : undefined} onClick={() => setConfirmation({action: 'sample', runId})}>3. 执行抽样</Button>
                <Button size="sm" type="secondary" disabled={Boolean(actionReasons.generate)} title={actionReasons.generate || undefined} aria-describedby={actionReasons.generate ? `${hintId}-generate` : undefined} onClick={() => setConfirmation({action: 'generate', runId})}>4. 创建临时任务</Button>
                <Button size="sm" type="text" disabled={Boolean(actionReasons.resume)} title={actionReasons.resume || undefined} aria-describedby={actionReasons.resume ? `${hintId}-resume` : undefined} onClick={() => setConfirmation({action: 'resume', runId})}>恢复原批次至建单完成</Button>
                {canDelete && <Button className={styles.clearAction} size="sm" type="text" disabled={busy} onClick={() => setConfirmation({action: 'clear'})}>一键清空测试数据</Button>}
            </div>
            <div aria-label="操作提示" aria-live="polite" className={styles.hints}>
                <p className={styles.nextStep}>下一步：{nextStep}</p>
                {([['refresh', '检查抽选配置'], ['establish', '冻结测试批次'], ['sample', '执行抽样'], ['generate', '创建临时任务'], ['resume', '恢复原批次']] as const).map(([action, label]) => actionReasons[action] && <p key={action} id={`${hintId}-${action}`} className="m-0">{label}：{actionReasons[action]}</p>)}
            </div>
            {selectedRun && <div className={styles.batchIdentity}>批次：{runId} · {text(runState)} · 配置指纹：{selectedRun.configFingerprint}</div>}
        </section>
        {runs.isError && <div role="alert">批次加载失败，请刷新列表。</div>}
        {busy && <InlineLoading label="正在执行，请等待；中断后请先刷新批次状态" />}
        {error && <div role="alert" className={styles.error}>{error}</div>}{message && <div role="status" className={styles.notice}>{message}</div>}
        <section className={styles.panel} aria-label="验证结果">
            <h3 className={styles.heading}>验证结果</h3>
            <div className={styles.resultToolbar} aria-label="测试数据视图">
                {([['candidates', '需求池'], ['selections', '抽选结果'], ['tasks', '生成任务']] as const).map(([key, label]) => <Button key={key} size="xs" type={view === key ? 'primary' : 'text'} aria-pressed={view === key} onClick={() => setView(key)}>{label}</Button>)}
                {view === 'candidates' && <Select size="sm" className={styles.filterSelect} aria-label="需求资格" value={filter || null} placeholder="全部资格" data={['eligible', 'paused', 'quarantined', 'excluded', 'participated', 'manual'].map(value => ({value, label: text(value)}))} onChange={(value: string | null) => setFilter(value ?? '')} />}
            </div>
            {view !== 'candidates' && !runId ? <EmptyState label="请选择测试批次" /> : rows.isPending ? <SectionLoading /> : rows.isError ? <div role="alert">数据加载失败。<Button size="xs" onClick={() => void rows.refetch()}>重试数据</Button></div> : tableRows.length === 0 ? <EmptyState /> : <div className={styles.tableViewport}>
                <table className={styles.table}><thead className={styles.tableHead}><tr>{['需求', '业务线 / 执行 PD', view === 'candidates' ? '资格 / 参与情况' : '抽选与分组统计', view === 'candidates' ? '完成时间 / 可参与日期' : '复核人 / 临时任务', '诊断'].map(label => <th key={label} className={styles.columnHeading}>{label}</th>)}</tr></thead><tbody>
                    {tableRows.map(row => <TestBenchTableRow key={row.id} row={row} candidates={view === 'candidates'} />)}
                </tbody></table>
            </div>}
            {rows.hasNextPage && <Button size="xs" disabled={rows.isFetchingNextPage} onClick={() => void rows.fetchNextPage()}>加载更多数据</Button>}
            {showLog && <section aria-label="复验执行日志" className={styles.executionLog}>
                <h3 className={styles.heading}>复验执行日志</h3>
                {executionLog.isError ? <div role="alert">执行日志加载失败。<Button size="xs" onClick={() => void executionLog.refetch()}>重试日志</Button></div>
                    : executionLog.isPending ? <InlineLoading label="正在读取本批次明细" />
                    : <ExecutionLog decisions={executionLog.data} />}
            </section>}
        </section>
        <Dialog open={Boolean(confirmation)} onOpenChange={open => { if (!open) setConfirmation(undefined); }}><Dialog.Content title={confirmation?.action === 'clear' ? '确认清空测试数据' : '确认执行测试步骤'} type="sm" zIndex={1450}>
            <p>{confirmation?.action === 'clear' ? '将清空当前测试环境中所有测试批次的抽选记录和临时任务，释放参与记录。原需求和验收报告保留，可再次抽选。此操作不可撤销。' : confirmation?.action === 'run-draw' ? `将以「${confirmation.scenario}」场景模拟 ${confirmation.runDate} 的复验，仅检查配置、冻结批次并抽选，停在创建任务前，不创建任务或发送通知。抽选会保存结果及参与记录，已参与需求不会再次入池；相同场景和周次复用原批次。` : confirmation?.action === 'run-all' ? `将以「${confirmation.scenario}」场景模拟 ${confirmation.runDate} 的复验，刷新资格、冻结批次、抽样并创建测试任务，按正常通知配置发送 Lark 通知给经办人。相同场景和周次会复用原批次。` : confirmation?.action === 'refresh' ? '将重新核对整个测试环境的需求资格，不创建任务。' : confirmation?.action === 'establish' ? '将按所选日期及配置时刻冻结符合条件的需求和人员配置。冻结后不能重新抽样。' : confirmation?.action === 'sample' ? '将按正式算法抽选，结果落账后不能重抽。' : '将按原批次继续执行并创建真实测试任务和动态，按正常通知配置发送 Lark 通知给经办人。'}</p>
            <Dialog.Footer><Button onClick={() => setConfirmation(undefined)}>返回</Button><Button disabled={busy} onClick={() => confirmation && void mutate(confirmation)}>{confirmation?.action === 'clear' ? '确认清空' : '确认执行'}</Button></Dialog.Footer>
        </Dialog.Content></Dialog>
    </div>;
}
function ExecutionLog({decisions}: {decisions: TestBenchRow[]}) {
    // The batch records a decision for every candidate and role, including misses.
    const candidates = [...new Map(decisions.map(row => [row.requirementId ?? row.id, row])).values()];
    const selected = decisions.filter(row => row.mode === 'random' || row.mode === 'mandatory');
    const created = selected.filter(row => row.missionId);
    const missingTasks = selected.filter(row => !row.missionId);
    const requirement = (row: TestBenchRow) => [row.requirementNo, row.title].filter(Boolean).join(' ') || row.requirementId || row.id;
    const selection = (row: TestBenchRow) => `${requirement(row)} · ${text(row.role)} · ${text(row.mode)}`;
    const stages = [
        {label: '进入抽检池', rows: candidates, line: (row: TestBenchRow) => `${requirement(row)} · ${row.business || '—'} · ${row.grade ? `L${row.grade}` : '—'}`},
        {label: '抽中记录', rows: selected, line: selection},
        {label: '已创建任务', rows: created, expanded: true, line: (row: TestBenchRow) => {
            const number = taskNumber(row.missionNo) || row.missionId;
            const href = taskHref(row);
            return <>{number} · {selection(row)} · 复核人 {row.reviewer || '未指派'} {href && <a href={href} target="_blank" rel="noopener noreferrer" aria-label={`打开任务 ${number}`}>打开任务</a>}</>;
        }},
        {label: '未建单记录', rows: missingTasks, expanded: missingTasks.length > 0, line: (row: TestBenchRow) => `${selection(row)} · ${text(row.state)}${row.reason ? ` · ${text(row.reason)}` : ''}`},
    ];
    return <div className={styles.logGrid}>
        {stages.map(({label, rows, line, expanded}) => <details className={styles.logStage} key={label} open={expanded}>
            <summary className={styles.logSummary}>{label}（{rows.length}）</summary>
            {rows.length === 0 ? <EmptyState /> : <ul className={styles.logList}>
                {rows.map(row => <li key={row.id}>{line(row)}</li>)}
            </ul>}
        </details>)}
    </div>;
}
function TestBenchTableRow({row, candidates}: {row: TestBenchRow; candidates: boolean}) {
    const reqHref = row.requirementId ? `/board/${encodeURIComponent(row.requirementId)}${row.spaceId ? `?spaceId=${encodeURIComponent(row.spaceId)}` : ''}` : undefined;
    const href = taskHref(row);
    return <tr className={styles.dataRow}>
        <td className={styles.requirementCell}>{reqHref ? <a className="text-[var(--color-link-default,var(--color-text-text-brand))] no-underline hover:underline" href={reqHref} target="_blank" rel="noopener noreferrer">{row.requirementNo} {row.title}</a> : row.title || '—'}</td>
        <td className={styles.cell}>{row.business || '—'}{row.grade ? ` · L${row.grade}` : ''}<div className="mt-1">{row.pd || '—'}</div></td>
        <td className={styles.cell}>{text(row.state)} · {candidates ? text(row.participation) : `${text(row.role)} / ${text(row.mode)}`}
            {!candidates && row.group && <div className="mt-1 leading-5">比例 {row.group.Percent}% · 有效基数 {row.group.Population} · PD {row.group.DistinctPDs}<br />应抽 {row.group.Requested} · 实抽 {row.group.Actual} · PD 数不足 {row.group.PDShortfall} · 跨级名额不足 {row.group.SharedPDShortfall}</div>}
        </td>
        <td className={styles.cell}>{candidates ? <>{formatTime(row.pdCompletedAt)}<div className="mt-1">{row.eligibleFrom || '—'}</div></> : <>{row.reviewer || '未指派'}<div className="mt-1">{href ? <a className="text-[var(--color-link-default,var(--color-text-text-brand))] no-underline hover:underline" href={href} target="_blank" rel="noopener noreferrer">{taskNumber(row.missionNo) || '打开任务'}</a> : row.missionId ? '任务链接不可用' : '尚未建单'} · {text(row.missionStatus)} · {text(row.result)}</div></>}</td>
        <td className={styles.reasonCell}>{text(row.reason)}</td>
    </tr>;
}
