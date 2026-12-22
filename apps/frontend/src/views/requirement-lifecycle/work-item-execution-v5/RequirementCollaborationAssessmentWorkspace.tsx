import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { IconInfoCircle } from '@/ui/icons';
import { Alert as GateAlert, Button as GateButton, Checkbox, Radio, Tooltip } from '@gate/gate-ui';
import { Tag } from '@/ui';
import type { WorkItem } from '@/types/requirementWorkflow';
import { getErrorMessage } from '@/utils/errorToast';
import { ReviewProcessingOverlay } from './ReviewProcessingOverlay';
import {
    useCollaborationAssessmentQuery,
    useConfirmCollaborationAssessmentMutation,
    useRetryCollaborationAssessmentMutation,
    type CollaborationDecisions,
    type GatePayContractChange,
    type TsNotificationForm,
} from '@/api/requirementCollaborationAssessmentApi';

const TS_OPTIONS: Array<[TsNotificationForm, string]> = [
    ['group_message', '群消息'], ['announcement', '公告'], ['help_center_doc', '帮助中心文档'], ['special_training', '专项培训'],
];
const copyDecisions = (value: CollaborationDecisions | null | undefined): CollaborationDecisions => value ?? {
    promotion: { value: 'no', tagCode: null }, tsNotificationForms: { values: ['none'], tagCodes: [] },
    seoAcceptance: { value: 'no', tagCode: null }, riskAcceptance: { value: 'no', tagCode: null },
    securityAcceptance: { value: 'no', tagCode: null }, gatepayContractChange: { value: 'not_involved', tagCode: null },
};
const emptyManualDecisions = (): CollaborationDecisions => {
    const empty = copyDecisions(null);
    // Draft-only empty values keep the failed AI's placeholder defaults from becoming human decisions.
    return {
        ...empty,
        promotion: { ...empty.promotion, value: 'pending' as CollaborationDecisions['promotion']['value'] },
        tsNotificationForms: { values: [], tagCodes: [] },
        seoAcceptance: { ...empty.seoAcceptance, value: 'pending' as CollaborationDecisions['seoAcceptance']['value'] },
        riskAcceptance: { ...empty.riskAcceptance, value: 'pending' as CollaborationDecisions['riskAcceptance']['value'] },
        securityAcceptance: { ...empty.securityAcceptance, value: 'pending' },
        gatepayContractChange: { ...empty.gatepayContractChange, value: '' as GatePayContractChange },
    };
};
const TOTAL_DECISION_COUNT = 6;
const COLLAB_TOOLTIP_CONTENT: Record<string, string> = {
    promotion: '命中宣发四类：对外有重大产品/功能传播诉求，需运营与 SEO 协同备物料。',
    tsNotificationForms: '涉及用户侧说明与客服承接：需更新帮助中心文档，并组织 TS 专项培训。',
    seoAcceptance: '命中 SEO 七类：涉及未登录可访问页或搜索展现相关变更，上线前须 SEO 验收。',
    riskAcceptance: '不涉及资金、账户、支付、交易规则、限额、KYC/资质或风控策略变更。',
    securityAcceptance: '涉及认证/权限或敏感数据暴露面变更，上线前须安全验收。',
    gatepayContractChange: '本需求未涉及 GatePay 对外契约（开放 API / 回调 / 字段协议等商户可感知契约）。',
};

function decisionStatus(current: string | string[], ai: string | string[]) {
    const normalize = (input: string | string[]) => Array.isArray(input) ? input.join('|') : input;
    return normalize(current) === normalize(ai) ? 'AI预判' : 'PD已改';
}

function DecisionStatusTag({ status }: { status: 'AI预判' | 'PD已改' | '人工判定' }) {
    return <Tag variant="status" tone="muted">{status}</Tag>;
}

function DecisionLabel({ label, reason, tooltipKey, status }: { label: string; reason?: { reason: string; evidence: Array<{ ruleId: string; quote?: string }> }; tooltipKey: keyof typeof COLLAB_TOOLTIP_CONTENT; status: 'AI预判' | 'PD已改' | '人工判定' }) {
    const content: ReactNode = <div className="max-w-[320px]">{COLLAB_TOOLTIP_CONTENT[tooltipKey] ?? reason?.reason ?? '暂无 AI 依据'}</div>;
    return <span className="inline-flex items-center gap-1"><span>{label}</span><Tooltip label={content} multiline withinPortal zIndex={1105}><div className="inline-flex"><IconInfoCircle size={14} stroke={1.5} aria-label={`${label} 判断依据`} className="cursor-help text-[var(--app-text-muted)]" /></div></Tooltip><DecisionStatusTag status={status} /></span>;
}

function BinaryField({ label, reason, tooltipKey, manual, value, aiValue, disabled, onChange }: { label: string; reason?: { reason: string; evidence: Array<{ ruleId: string; quote?: string }> }; tooltipKey: keyof typeof COLLAB_TOOLTIP_CONTENT; manual?: boolean; value: 'yes' | 'no' | 'pending'; aiValue: 'yes' | 'no' | 'pending'; disabled: boolean; onChange: (value: 'yes' | 'no') => void }) {
    return <div className="flex items-center justify-between gap-4 py-3 text-[13px]"><DecisionLabel label={label} reason={reason} tooltipKey={tooltipKey} status={manual ? '人工判定' : decisionStatus(value, aiValue)} /><div className="flex items-center gap-4"><Radio.Group value={value === 'pending' ? undefined : value} readOnly={disabled} onChange={(next) => onChange(next as 'yes' | 'no')}><div className="flex items-center gap-4"><Radio value="yes" label="是" disabled={disabled} /><Radio value="no" label="否" disabled={disabled} /></div></Radio.Group></div></div>;
}


export function RequirementCollaborationAssessmentWorkspace({ workItem }: { workItem: WorkItem }) {
    const query = useCollaborationAssessmentQuery(workItem.id);
    const detail = query.data;
    const [decisions, setDecisions] = useState<CollaborationDecisions | null>(null);
    const confirm = useConfirmCollaborationAssessmentMutation(workItem.id);
    const retry = useRetryCollaborationAssessmentMutation(workItem.id);
    const manualConfirm = useConfirmCollaborationAssessmentMutation(workItem.id, true);
    const [manualTouched, setManualTouched] = useState<string[]>([]);
    useEffect(() => { if (detail) { setDecisions(detail.status === 'failed' && detail.permissions.canManualConfirm ? emptyManualDecisions() : copyDecisions(detail.decisions ?? detail.aiPrediction?.decisions)); setManualTouched([]); } }, [detail?.currentCycle?.roundId, detail?.status, detail?.permissions.canManualConfirm]);
    const value = decisions ?? copyDecisions(undefined);
    const guard = detail?.currentCycle && detail.source ? { cycleId: detail.currentCycle.cycleId, roundId: detail.currentCycle.roundId, sourceArtifactId: detail.source.artifactId, sourceArtifactChecksum: detail.source.artifactChecksum, sourceContentHash: detail.source.contentHash } : null;
    const manualMode = detail?.status === 'failed' && Boolean(detail.permissions.canManualConfirm);
    const manualDecision = manualMode || (detail?.status === 'confirmed' && !detail.aiPrediction);
    const canEdit = (detail?.status === 'pending_confirmation' && Boolean(detail.permissions.canConfirm)) || manualMode;
    const markManualTouched = (key: string) => { if (manualMode) setManualTouched((previous) => previous.includes(key) ? previous : [...previous, key]); };
    const hideGatePay = detail?.interactionPolicy?.hiddenDecisionCodes?.includes('gatepayContractChange') ?? false;
    const canSubmit = Boolean(guard && canEdit && value.securityAcceptance.value !== 'pending' && (!manualMode || ['promotion', 'tsNotificationForms', 'seoAcceptance', 'riskAcceptance', 'securityAcceptance', ...(hideGatePay ? [] : ['gatepayContractChange'])].every((key) => manualTouched.includes(key))));
    const tsValues = useMemo(() => value.tsNotificationForms.values, [value.tsNotificationForms.values]);
    const actionLoading = confirm.isPending || manualConfirm.isPending || retry.isPending || detail?.status === 'waiting_ai';
    const queryErrorMessage = query.error ? getErrorMessage(query.error, '协同确认加载失败，请稍后重试') : null;
    if (query.isLoading && !detail) return <section className="relative min-h-[180px] rounded-[8px] border border-solid border-[var(--color-line-border-subtle,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))]"><ReviewProcessingOverlay message="协同项 AI 预判中" subtitle="完成后将通过 Lark 通知您" /></section>;
    if (query.isError && !detail) return <section className="relative min-h-[180px] rounded-[8px] border border-solid border-[var(--color-line-border-subtle,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] p-6"><GateAlert type="error" title="协同确认加载失败" rightSection={<GateButton type="secondary" size="xs" onClick={() => void query.refetch()}>重试</GateButton>}>{queryErrorMessage ?? '请稍后重试'}</GateAlert></section>;
    if (!detail) return null;
    if (detail.qualityReview.status !== 'passed') return null;
    const aiValue = detail.aiPrediction?.decisions ?? copyDecisions(undefined);
    const setBinary = (key: 'promotion' | 'seoAcceptance' | 'riskAcceptance' | 'securityAcceptance', next: 'yes' | 'no') => { markManualTouched(key); setDecisions({ ...value, [key]: { ...value[key], value: next } }); };
    const updateTsValues = (next: string[]) => { markManualTouched('tsNotificationForms'); const previousTsValues = value.tsNotificationForms.values; const selectedNone = next.includes('none'); const normalized = selectedNone && !previousTsValues.includes('none') ? ['none'] : selectedNone ? next.filter((item) => item !== 'none') : next.length === 0 ? ['none'] : next; setDecisions({ ...value, tsNotificationForms: { values: normalized as TsNotificationForm[], tagCodes: [] } }); };
    const reasons = detail.aiPrediction?.reasons ?? {};
    const confirmedCount = detail.status === 'confirmed' ? TOTAL_DECISION_COUNT : 0;
    return <section aria-label="协同项确认" className={`relative flex flex-col gap-4 rounded-[8px] border border-solid border-[var(--color-line-border-subtle,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] p-6 ${actionLoading ? 'min-h-[180px]' : ''}`}><div className="flex items-center justify-between"><div><h3 className="m-0 text-[16px] font-semibold">协同项确认</h3></div><span className="text-[13px] text-[var(--app-text-secondary)]">已确认 {confirmedCount}/{TOTAL_DECISION_COUNT}</span></div>{detail.error ? <GateAlert type="error" title="协同预判失败">{detail.error.code === 'AI_RESPONSE_INVALID' ? 'AI 返回格式不符合要求，请重试或由负责人逐项人工确认。' : detail.error.message}</GateAlert> : null}{detail.status === 'invalidated' ? <GateAlert type="warning" title="当前 PRD 已更新">原确认结果已失效，请等待新的协同预判。</GateAlert> : null}{detail.status === 'waiting_ai' ? <div className="text-[13px]">AI 正在生成协同预判，请稍候…</div> : null}{manualMode ? <GateAlert type="warning" title="AI 预判失败，请人工确认">请逐项选择协同决策；系统会记录为人工确认，不作为 AI 判定。</GateAlert> : null}{detail.status === 'pending_confirmation' || detail.status === 'confirmed' || manualMode ? <div className="flex flex-col"><BinaryField manual={manualDecision} label="是否需要宣发" reason={reasons.promotion} tooltipKey="promotion" value={value.promotion.value} aiValue={aiValue.promotion.value} disabled={!canEdit} onChange={(v) => setBinary('promotion', v)} /><div className="flex items-center justify-between gap-4 py-3 text-[13px]"><DecisionLabel label="TS 通知形式" reason={reasons.tsNotificationForms} tooltipKey="tsNotificationForms" status={manualDecision ? '人工判定' : decisionStatus(value.tsNotificationForms.values, aiValue.tsNotificationForms.values)} /><Checkbox.Group value={tsValues} readOnly={!canEdit} onChange={updateTsValues}><div className="flex items-center gap-4"><Checkbox value="none" label="不需要" disabled={!canEdit} />{TS_OPTIONS.map(([item, label]) => <Checkbox key={item} value={item} label={label} disabled={!canEdit} />)}</div></Checkbox.Group></div><BinaryField manual={manualDecision} label="是否需要 SEO 验收" reason={reasons.seoAcceptance} tooltipKey="seoAcceptance" value={value.seoAcceptance.value} aiValue={aiValue.seoAcceptance.value} disabled={!canEdit} onChange={(v) => setBinary('seoAcceptance', v)} /><BinaryField manual={manualDecision} label="是否需要风控验收" reason={reasons.riskAcceptance} tooltipKey="riskAcceptance" value={value.riskAcceptance.value} aiValue={aiValue.riskAcceptance.value} disabled={!canEdit} onChange={(v) => setBinary('riskAcceptance', v)} /><BinaryField manual={manualDecision} label="是否需要安全验收" reason={reasons.securityAcceptance} tooltipKey="securityAcceptance" value={value.securityAcceptance.value} aiValue={aiValue.securityAcceptance.value} disabled={!canEdit} onChange={(v) => setBinary('securityAcceptance', v)} />{!hideGatePay && <div className="flex items-center justify-between gap-4 py-3 text-[13px]"><DecisionLabel label="GatePay 对外契约变更" reason={reasons.gatepayContractChange} tooltipKey="gatepayContractChange" status={manualDecision ? '人工判定' : decisionStatus(value.gatepayContractChange.value, aiValue.gatepayContractChange.value)} /><div className="flex items-center gap-4"><Radio.Group value={value.gatepayContractChange.value} readOnly={!canEdit} onChange={(next) => { markManualTouched('gatepayContractChange'); setDecisions({ ...value, gatepayContractChange: { ...value.gatepayContractChange, value: next as GatePayContractChange } }); }}><div className="flex gap-4"><Radio value="not_involved" label="不涉及" disabled={!canEdit} /><Radio value="l0" label="L0无感" disabled={!canEdit} /><Radio value="l1" label="L1潜在影响" disabled={!canEdit} /><Radio value="l2" label="L2需配合改造" disabled={!canEdit} /></div></Radio.Group></div></div>}</div> : null}<div className="flex justify-end gap-2">{detail.permissions.canRetry ? <GateButton type="secondary" onClick={() => guard && void retry.mutateAsync(guard)}>重试</GateButton> : null}{canEdit ? <GateButton type="primary" disabled={!canSubmit} loading={confirm.isPending || manualConfirm.isPending} onClick={() => guard && void (manualMode ? manualConfirm : confirm).mutateAsync({ ...guard, decisions: { promotion: value.promotion.value as 'yes' | 'no', tsNotificationForms: value.tsNotificationForms.values, seoAcceptance: value.seoAcceptance.value as 'yes' | 'no', riskAcceptance: value.riskAcceptance.value as 'yes' | 'no', securityAcceptance: value.securityAcceptance.value as 'yes' | 'no', gatepayContractChange: hideGatePay ? 'not_involved' : value.gatepayContractChange.value as GatePayContractChange } })}>{manualMode ? '人工确认' : '一键确认'}</GateButton> : null}</div>{actionLoading ? <ReviewProcessingOverlay message="协同项 AI 预判中" subtitle="完成后将通过 Lark 通知您" /> : null}</section>;
}
