import { useTranslation } from 'react-i18next';
import { Tooltip } from '@gate/gate-ui';
import { RightDrawer, Tag } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import type { CaseGraphCase } from '@/api/testCase';
import { getLifecycleLabel, getLifecycleTag, getReviewStatusLabel, getReviewStatusTag } from './enums';
import { normalizePriority, PRIO_COLORS } from './markdownFields';

/** 集合脑图只读态与用例文档脑图页共用的详情抽屉（从 TestCaseMindmapPage 抽出）。 */

function CaseFieldRow({ label, children }: { label: string; children: React.ReactNode }) {
    return (
        <div className="flex flex-col gap-1">
            <div className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{label}</div>
            <div className="text-[13px] text-[var(--color-text-text-primary,var(--app-text))]">{children}</div>
        </div>
    );
}

/** 等级 / 测试类型的弱化标签：与脑图节点标题上方的徽标同一视觉（灰底小字，P 档按优先级着色），不占字段栅格。 */
const CHIP_CLASS = 'inline-flex items-center rounded-[3px] bg-[var(--color-bg-tertiary,rgba(0,0,0,0.08))] px-1.5 text-[11px] leading-[18px] text-[var(--color-text-text-secondary,#666)]';

/** 历史版本/只读态的详情抽屉：点击用例节点展示全字段（只读）。用例文档的用例无评审态，不渲染评审标签；带 raw 时附原文块。 */
export function CaseDetailDrawer({ caseItem, onClose, showNo = true }: { caseItem: CaseGraphCase | null; onClose: () => void; showNo?: boolean }) {
    const { t } = useTranslation();
    const lifecycleTag = caseItem ? getLifecycleTag(caseItem.lifecycle) : null;
    const reviewTag = caseItem?.effective_review_state ? getReviewStatusTag(caseItem.effective_review_state) : null;
    // 等级归到 P0~P3 档只显示档位（原值进 tooltip），与节点徽标同规则
    const levelRaw = (caseItem?.data.level ?? '').trim();
    const levelGrade = normalizePriority(levelRaw);
    const testType = (caseItem?.data.test_type ?? '').trim();
    return (
        <RightDrawer
            open={Boolean(caseItem)}
            onOpenChange={(open) => {
                if (!open) onClose();
            }}
            width="min(480px, calc(100vw - 48px))"
        >
            {caseItem ? (
                <div className="flex h-full min-h-0 flex-col bg-[var(--color-bg-primary,var(--app-surface))]">
                    <div className="flex shrink-0 items-start justify-between gap-3 border-0 border-b border-solid border-[var(--color-line-divider-strong,var(--app-border))] px-5 py-4">
                        <div className="min-w-0">
                            <div className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                {t('caseManagement.mindmap.detailTitle')}{showNo ? ` · #${caseItem.display_no}` : ''}
                            </div>
                            <div className="mt-1 break-words text-[15px] font-semibold leading-[1.4] text-[var(--color-text-text-primary,var(--app-text))]">
                                {caseItem.data.title}
                            </div>
                        </div>
                        <button
                            type="button"
                            aria-label={t('caseManagement.common.close')}
                            className="flex size-[28px] shrink-0 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 text-[var(--color-text-text-secondary,var(--app-text-muted))] hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.05))]"
                            onClick={onClose}
                        >
                            <svg viewBox="0 0 16 16" width="14" height="14" fill="none" aria-hidden="true">
                                <path d="M3 3l10 10M13 3L3 13" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
                            </svg>
                        </button>
                    </div>
                    <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-5 py-4">
                        <div className="flex flex-wrap items-center gap-2">
                            {levelRaw ? (
                                <Tooltip label={`${t('caseManagement.mindmap.fieldLevel')}：${levelRaw}`}>
                                    <span className={CHIP_CLASS} style={levelGrade ? { color: PRIO_COLORS[levelGrade] } : undefined}>
                                        {levelGrade || levelRaw}
                                    </span>
                                </Tooltip>
                            ) : null}
                            {testType ? (
                                <Tooltip label={`${t('caseManagement.mindmap.fieldTestType')}：${testType}`}>
                                    <span className={CHIP_CLASS}>{testType}</span>
                                </Tooltip>
                            ) : null}
                            {lifecycleTag ? (
                                <Tag variant={lifecycleTag.variant} tone={lifecycleTag.tone}>
                                    {t('caseManagement.mindmap.fieldLifecycle')}：{getLifecycleLabel(caseItem.lifecycle)}
                                </Tag>
                            ) : null}
                            {reviewTag ? (
                                <Tag variant={reviewTag.variant} tone={reviewTag.tone}>
                                    {t('caseManagement.mindmap.fieldReviewState')}：{getReviewStatusLabel(caseItem.effective_review_state)}
                                </Tag>
                            ) : null}
                        </div>
                        <CaseFieldRow label={t('caseManagement.mindmap.fieldPrecondition')}>
                            <span className="whitespace-pre-wrap break-words">{caseItem.data.precondition || t('caseManagement.common.none')}</span>
                        </CaseFieldRow>
                        <CaseFieldRow label={t('caseManagement.mindmap.fieldSteps')}>
                            {caseItem.data.steps.length === 0 ? (
                                <EmptyState variant="compact" label={t('caseManagement.mindmap.emptySteps')} />
                            ) : (
                                <div className="overflow-x-auto rounded-[8px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))]">
                                    <table className="w-full border-collapse text-[13px]">
                                        <thead>
                                            <tr className="text-left text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                                <th className="w-8 px-2 py-2 font-normal">#</th>
                                                <th className="px-2 py-2 font-normal">{t('caseManagement.mindmap.fieldStep')}</th>
                                                <th className="px-2 py-2 font-normal">{t('caseManagement.mindmap.fieldExpected')}</th>
                                            </tr>
                                        </thead>
                                        <tbody>
                                            {caseItem.data.steps.map((step, index) => (
                                                <tr key={step.sid || index} className="border-0 border-t border-solid border-[var(--color-line-divider-strong,var(--app-border))] align-top">
                                                    <td className="px-2 py-2 text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{index + 1}</td>
                                                    <td className="whitespace-pre-wrap break-words px-2 py-2">{step.step}</td>
                                                    <td className="whitespace-pre-wrap break-words px-2 py-2">{step.expected}</td>
                                                </tr>
                                            ))}
                                        </tbody>
                                    </table>
                                </div>
                            )}
                        </CaseFieldRow>
                        <CaseFieldRow label={t('caseManagement.mindmap.fieldTestObject')}>{caseItem.data.test_object || t('caseManagement.common.none')}</CaseFieldRow>
                        <CaseFieldRow label={t('caseManagement.mindmap.fieldCustomFields')}>
                            {Object.keys(caseItem.data.custom_fields ?? {}).length === 0 ? (
                                <span className="text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{t('caseManagement.common.none')}</span>
                            ) : (
                                <div className="flex flex-col gap-1">
                                    {Object.entries(caseItem.data.custom_fields).map(([key, value]) => (
                                        <div key={key} className="flex gap-2">
                                            <span className="shrink-0 text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{key}</span>
                                            <span className="break-words">{value}</span>
                                        </div>
                                    ))}
                                </div>
                            )}
                        </CaseFieldRow>
                        <CaseFieldRow label={t('caseManagement.mindmap.fieldTags')}>
                            {(caseItem.data.tags ?? []).length === 0 ? (
                                <span className="text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{t('caseManagement.common.none')}</span>
                            ) : (
                                <div className="flex flex-wrap gap-1">
                                    {caseItem.data.tags.map((tag) => (
                                        <Tag key={tag} variant="category" tone="slate">{tag}</Tag>
                                    ))}
                                </div>
                            )}
                        </CaseFieldRow>
                        {caseItem.raw ? (
                            /* 用例文档（md 真源）：结构化字段之外的原文块原样展示，解析丢弃的内容在这里保真 */
                            <CaseFieldRow label={t('caseManagement.mindmap.fieldRaw')}>
                                <pre className="m-0 max-h-[40vh] overflow-auto whitespace-pre-wrap break-words rounded-[8px] bg-[var(--color-bg-secondary,rgba(0,0,0,0.04))] p-3 font-mono text-[12px] leading-[1.6]">
                                    {caseItem.raw}
                                </pre>
                            </CaseFieldRow>
                        ) : null}
                    </div>
                </div>
            ) : null}
        </RightDrawer>
    );
}
