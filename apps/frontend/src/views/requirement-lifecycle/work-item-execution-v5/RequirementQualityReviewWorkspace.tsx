import { ConcentricRing as Loading } from '@/ui/ConcentricRing';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { IconArrowLeft, IconArrowRight, IconCircleCheckFilled, IconCircleXFilled } from '@/ui/icons';
import { Alert as GateAlert, Button as GateButton, Textarea as GateTextarea, showNotification } from '@gate/gate-ui';
import {
    useApplyQualityFindingMutation,
    useConfirmAllQualityFindingsMutation,
    useConfirmExternalQualityFindingMutation,
    useConfirmQualityFailureMutation,
    useNotApplicableQualityFindingMutation,
    useSaveManualQualityFindingMutation,
    useQualityLarkAuthStatusQuery,
    useQualityRoundQuery,
    useRequirementQualityReviewQuery,
    useRetryQualityReviewMutation,
    useStartQualityReviewMutation,
    startQualityLarkOAuth,
    requirementQualityReviewQueryKey,
    useReselectQualityReviewMutation,
    type QualityAIResult,
    type QualityFinding,
    type QualityLarkContext,
    type QualityLocation,
    type QualityLocationOverrideInput,
    type QualityMutationGuard,
    type ConfirmQualityFailureGuard,
    type QualityPatchChange,
    type QualityResolution,
    type QualityReviewDetail,
    type QualityRoundSummary,
} from '@/api/requirementQualityReviewApi';
import {
    fetchRequirementArtifactContent,
    invalidateRequirementCollectionQueries,
} from '@/api/requirementApi';
import { ArtifactPreviewBody } from '@/components/ArtifactPreviewBody';
import { MarkdownPreviewEditor, type MarkdownPreviewEditorHandle } from '@/components/MarkdownPreviewEditor';
import type { WorkItem } from '@/types/requirementWorkflow';
import { getErrorMessage, showErrorToast } from '@/utils/errorToast';
import { getApiErrorCode } from '@/utils/request';
import { RequirementReviewAiIcon } from '../RequirementReviewAiIcon';
import { QualityReviewMaterialSelectDialog } from '../QualityReviewMaterialSelectDialog';
import type { QualityReviewMaterialCandidate } from '../qualityReviewMaterialSelect';
import {
    QualityReviewAlertIcon,
    QualityReviewFailureIcon,
    QualityReviewForwardArrowIcon,
    QualityReviewLocatePrdIcon,
    QualityReviewSuccessIcon,
} from './QualityReviewFindingIcons';
import { QualityReviewPendingIcon } from './QualityReviewPendingIcon';
import { ReviewProcessingOverlay } from './ReviewProcessingOverlay';
import { buildQualityAdviceDisplay } from './qualityAdvice';
import { resolveQualityLocationRange } from './qualityLocation';
interface RequirementQualityReviewWorkspaceProps {
    workItem: WorkItem;
}

interface EditorTrackedLocation {
    findingId: string;
    locationIndex: number;
    location: QualityLocation;
}

function effectiveWorkingLocations(finding: QualityFinding, detail?: QualityReviewDetail) {
    const artifact = detail?.workingArtifact;
    const override = detail?.workingLocationOverrides?.find((item) => (
        item.findingId === finding.id
        && item.roundId === detail.currentRoundId
        && item.artifactId === artifact?.artifactId
        && item.checksum === artifact?.checksum
    ));
    if (!override) return finding.locations;
    const byIndex = new Map(override.locations.map((item) => [item.locationIndex, item.location]));
    return finding.locations.map((location, index) => byIndex.get(index) ?? location);
}

function buildGuard(detail: ReturnType<typeof useRequirementQualityReviewQuery>['data']): QualityMutationGuard | null {
    if (!detail?.cycleId || !detail.currentRoundId || !detail.workingArtifact) return null;
    return {
        cycleId: detail.cycleId,
        roundId: detail.currentRoundId,
        expectedArtifactId: detail.workingArtifact.artifactId,
        expectedChecksum: detail.workingArtifact.checksum,
    };
}

function buildRetryGuard(detail: ReturnType<typeof useRequirementQualityReviewQuery>['data']): QualityMutationGuard | null {
    if (!detail?.cycleId || !detail.workingArtifact) return null;
    return {
        cycleId: detail.cycleId,
        roundId: detail.currentRoundId ?? '',
        expectedArtifactId: detail.workingArtifact.artifactId,
        expectedChecksum: detail.workingArtifact.checksum,
    };
}

function buildFailureConfirmationGuard(detail: ReturnType<typeof useRequirementQualityReviewQuery>['data']): ConfirmQualityFailureGuard | null {
    if (!detail?.cycleId) return null;
    return {
        cycleId: detail.cycleId,
        roundId: detail.currentRoundId ?? '',
    };
}

function findingStandard(finding: QualityFinding) {
    const standard = finding.standards[0];
    return standard ? `${standard.section} ${standard.label}`.trim() : '';
}

function findingBadge(finding: QualityFinding) {
    return finding.tags[0] || findingStandard(finding) || finding.role;
}

function formatFindingStatusNote(statusNote: string) {
    return statusNote
        .replace(/\bstructured_patch\b/g, '自动写入')
        .replace(/\bmanual_decision\b/g, '人工编辑')
        .replace(/\bno_write\b/g, '无需写入');
}

function formatRoundTime(value?: string) {
    if (!value) return '';
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return '';
    return new Intl.DateTimeFormat('zh-CN', {
        hour: '2-digit',
        minute: '2-digit',
        hour12: false,
    }).format(date);
}

function formatManualPassTime(value?: string | null) {
    if (!value) return '';
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return value;
    return new Intl.DateTimeFormat('zh-CN', {
        year: 'numeric',
        month: '2-digit',
        day: '2-digit',
        hour: '2-digit',
        minute: '2-digit',
        second: '2-digit',
        hour12: false,
    }).format(date);
}

function RoundSwitcher({
    rounds,
    selectedRoundId,
    onSelect,
}: {
    rounds: QualityRoundSummary[];
    selectedRoundId: string;
    onSelect: (roundId: string) => void;
}) {
    const viewportRef = useRef<HTMLDivElement | null>(null);
    const roundButtonRefs = useRef(new Map<string, HTMLButtonElement>());

    const scrollRoundIntoPosition = useCallback((roundId: string) => {
        const viewport = viewportRef.current;
        const selectedButton = roundButtonRefs.current.get(roundId);
        const roundIndex = rounds.findIndex((round) => round.roundId === roundId);
        if (!viewport || !selectedButton || roundIndex < 0) return;
        const maxScrollLeft = Math.max(0, viewport.scrollWidth - viewport.clientWidth);
        let targetScrollLeft = 0;

        if (roundIndex === rounds.length - 1) {
            targetScrollLeft = maxScrollLeft;
        } else if (roundIndex > 0) {
            const viewportRect = viewport.getBoundingClientRect();
            const selectedRect = selectedButton.getBoundingClientRect();
            const selectedLeft = viewport.scrollLeft + selectedRect.left - viewportRect.left;
            targetScrollLeft = selectedLeft - (viewport.clientWidth - selectedButton.offsetWidth) / 2;
        }

        viewport.scrollTo({
            left: Math.min(maxScrollLeft, Math.max(0, targetScrollLeft)),
            behavior: 'smooth',
        });
    }, [rounds]);

    useEffect(() => {
        if (!selectedRoundId) return;
        const frame = window.requestAnimationFrame(() => scrollRoundIntoPosition(selectedRoundId));
        return () => window.cancelAnimationFrame(frame);
    }, [rounds.length, scrollRoundIntoPosition, selectedRoundId]);

    if (rounds.length <= 1) return null;

    return (
        <div className="min-w-0 max-w-[400px] overflow-hidden rounded-[8px] bg-[var(--color-bg-secondary,#f5f6f7)] p-1">
            <div
                ref={viewportRef}
                className="min-w-0 max-w-full overflow-x-auto [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
            >
                <div className="flex w-max flex-nowrap">
                    {rounds.map((round) => {
                        const selected = selectedRoundId === round.roundId;
                        return (
                            <button
                                key={round.roundId}
                                ref={(node) => {
                                    if (node) roundButtonRefs.current.set(round.roundId, node);
                                    else roundButtonRefs.current.delete(round.roundId);
                                }}
                                type="button"
                                onClick={() => {
                                    if (selected) scrollRoundIntoPosition(round.roundId);
                                    onSelect(round.roundId);
                                }}
                                className={`flex h-7 shrink-0 items-center justify-center gap-1.5 whitespace-nowrap rounded-[6px] border-0 px-3 text-[13px] font-medium transition-colors ${selected ? 'bg-[var(--color-bg-primary,var(--app-surface))] text-[var(--color-text-text-primary,var(--app-text))] shadow-sm' : 'bg-transparent text-[var(--color-text-text-secondary,var(--app-text-secondary))] hover:text-[var(--color-text-text-primary,var(--app-text))]'}`}
                            >
                                {round.passed ? (
                                    <QualityReviewSuccessIcon className="size-3 shrink-0 text-[var(--color-text-text-success,var(--app-success))]" />
                                ) : (
                                    <QualityReviewFailureIcon className="size-3 shrink-0 text-[var(--color-text-text-error,var(--app-danger))]" />
                                )}
                                第{round.roundNo}轮 {round.percentage == null ? '材料不足' : `评分${round.percentage}`}
                            </button>
                        );
                    })}
                </div>
            </div>
        </div>
    );
}

function ScoreStatusBar({
    review,
    processedCount,
    passed,
}: {
    review: QualityAIResult;
    processedCount: number;
    passed: boolean;
}) {
    if (!review.score) return null;
    const { percentage, passThreshold } = review.score;
    const total = review.findings.length;
    const neutralTag = 'inline-flex items-center justify-center rounded-[999px] bg-[var(--tag-status-muted-bg,var(--app-neutral-soft))] px-2 py-1 text-[12px] font-medium leading-[1.3] text-[var(--tag-status-muted-fg,var(--color-text-text-secondary,var(--app-text-secondary)))]';
    return (
        <div className="flex flex-wrap items-center gap-1">
            <span className={neutralTag}>第{review.meta.roundNo}轮 评分{percentage}</span>
            <span className={neutralTag}>评分 {percentage}/100</span>
            <span className={neutralTag}>{processedCount}/{total}</span>
            {passed ? (
                <span className="inline-flex items-center gap-1 rounded-[999px] bg-[color-mix(in_srgb,var(--codrive-v5-tag-status-success)_10%,transparent)] px-2 py-1 text-[12px] font-medium leading-[1.3] text-[var(--codrive-v5-tag-status-success)]">
                    <IconCircleCheckFilled size={12} aria-hidden />已通过
                </span>
            ) : (
                <span className="inline-flex items-center justify-center rounded-[999px] bg-[var(--tag-priority-p0-bg,var(--app-danger-soft))] px-2 py-1 text-[12px] font-medium leading-[1.3] text-[var(--tag-priority-p0-fg,var(--app-danger))]">
                    未通过 {percentage}&lt;{passThreshold}
                </span>
            )}
        </div>
    );
}

function HistoricalReview({
    review,
    resolutions,
    createdAt,
    passed,
    onLocate,
}: {
    review: QualityAIResult;
    resolutions: QualityResolution[];
    createdAt?: string;
    passed: boolean;
    onLocate: (finding: QualityFinding, locationIndex: number) => void;
}) {
    const resolvedIds = new Set(resolutions.map((resolution) => resolution.findingId));
    const processedCount = review.findings.filter((finding) => (
        resolvedIds.has(finding.id) || finding.status !== 'pending'
    )).length;
    const time = formatRoundTime(createdAt);

    return (
        <div className="flex flex-col gap-4">
            {review.findings.length > 0 ? (
                <div className="flex flex-col gap-4">
                    {review.findings.map((finding) => {
                        const resolved = resolvedIds.has(finding.id) || finding.status !== 'pending';
                        return (
                            <div key={finding.id} className="flex flex-wrap items-center gap-3">
                                {resolved ? (
                                    <QualityReviewSuccessIcon className="size-5 shrink-0 text-[var(--color-text-text-success,var(--app-success))]" />
                                ) : (
                                    <IconCircleXFilled size={16} aria-hidden className="shrink-0 text-[var(--color-text-text-error,var(--app-danger))]" />
                                )}
                                <span className="shrink-0 text-[14px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{finding.id}</span>
                                <span className="min-w-0 flex-1 text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">{finding.title}</span>
                                <span className="text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{findingBadge(finding)}</span>
                                <GateButton
                                    type="text"
                                    size="xs"
                                    className="!text-[var(--color-text-text-brand,#0068ff)] hover:!text-[var(--color-link-pressed,#004fd9)]"
                                    onClick={() => onLocate(finding, 0)}
                                >
                                    <QualityReviewLocatePrdIcon className="size-3.5 shrink-0" /> 定位PRD
                                </GateButton>
                            </div>
                        );
                    })}
                </div>
            ) : (
                <div className="flex min-h-8 items-center gap-2" role="status">
                    <IconCircleCheckFilled size={16} aria-hidden className="shrink-0 text-[var(--color-text-text-success,var(--app-success))]" />
                    <span className="text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">本轮无质量缺口，评分已达门槛</span>
                </div>
            )}
            <div className="rounded-[4px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] px-2 py-2 text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                历史轮次 · 只读快照{time ? ` · ${time}` : ''}
            </div>
            <ScoreStatusBar review={review} processedCount={processedCount} passed={passed} />
        </div>
    );
}

function buildLarkLocateUrl(sourceUrl: string | undefined | null, blockId?: string | null): string {
    const base = String(sourceUrl || '').trim().split('#')[0];
    if (!base) return '';
    const anchor = String(blockId || '').trim();
    return anchor ? `${base}#${anchor}` : base;
}

function FindingCard({
    finding,
    workItemId,
    guard,
    readonly,
    suggestionOnly,
    permissions,
    lark,
    larkWriteAuthorized,
    resolved,
    expanded,
    onToggle,
    onLocate,
    onEdit,
    onExternalEdit,
    onViewApplied,
}: {
    finding: QualityFinding;
    workItemId: string;
    guard: QualityMutationGuard | null;
    readonly: boolean;
    suggestionOnly: boolean;
    permissions: QualityReviewDetail['permissions'];
    lark: QualityLarkContext | null;
    larkWriteAuthorized: boolean;
    resolved?: QualityResolution;
    expanded: boolean;
    onToggle: () => void;
    onLocate: (finding: QualityFinding, locationIndex: number) => void;
    onEdit: (finding: QualityFinding) => void;
    onExternalEdit: (finding: QualityFinding) => void;
    onViewApplied: (finding: QualityFinding, resolution: QualityResolution) => void;
}) {
    const applyMutation = useApplyQualityFindingMutation(workItemId, finding.id);
    const notApplicableMutation = useNotApplicableQualityFindingMutation(workItemId, finding.id);
    const [changes, setChanges] = useState<QualityPatchChange[]>(finding.writePlan.changes);
    const [notApplicableOpen, setNotApplicableOpen] = useState(false);
    const [notApplicableReason, setNotApplicableReason] = useState('');
    const [oauthPending, setOauthPending] = useState(false);

    useEffect(() => {
        setChanges(finding.writePlan.changes);
        setNotApplicableOpen(false);
        setNotApplicableReason('');
        setOauthPending(false);
    }, [finding.id, finding.writePlan.planId, finding.writePlan.changes]);

    const isPending = finding.status === 'pending' && !resolved && !suggestionOnly;
    const canAct = !readonly && isPending && Boolean(guard);
    const isLark = Boolean(lark);
    const hasReplaceChanges = finding.writePlan.mode === 'structured_patch'
        && finding.writePlan.changes.some((change) => change.action === 'replace');
    const canMergeStructured = canAct
        && permissions.canApplyStructured
        && finding.writePlan.mode === 'structured_patch'
        && finding.writePlan.changes.length > 0
        && (!isLark || (Boolean(lark?.writeSupported) && hasReplaceChanges));
    const canEditManual = !readonly
        && Boolean(guard)
        && permissions.canEditManual
        && finding.writePlan.mode === 'manual_decision'
        && (isPending || resolved?.action === 'applied');
    const canConfirmExternal = canAct
        && Boolean(permissions.canConfirmExternalEdit)
        && finding.writePlan.mode === 'manual_decision'
        && isLark;
    const canMarkNotApplicable = canAct && permissions.canMarkNotApplicable;
    const busy = applyMutation.isPending
        || notApplicableMutation.isPending
        || oauthPending;

    const ensureLarkWriteAuth = async (): Promise<boolean> => {
        if (!isLark || !lark?.writeSupported) return true;
        if (larkWriteAuthorized || permissions.larkWriteAuthorized) return true;
        setOauthPending(true);
        try {
            const { authorizeUrl } = await startQualityLarkOAuth(workItemId);
            showNotification({ type: 'information', message: '即将跳转飞书授权写权限' });
            window.location.assign(authorizeUrl);
            return false;
        } catch (error) {
            showErrorToast(error, '发起飞书授权失败');
            return false;
        } finally {
            setOauthPending(false);
        }
    };

    const applyStructured = async () => {
        if (!guard) return;
        if (!(await ensureLarkWriteAuth())) return;
        try {
            await applyMutation.mutateAsync({ guard, changes });
            showNotification({
                type: 'success',
                message: isLark ? `${finding.id} 已合并到飞书文档` : `${finding.id} 已写入 PRD 草稿`,
            });
        } catch (error) {
            const code = getApiErrorCode(error);
            if (code === 'QUALITY_LARK_WRITE_AUTH_REQUIRED') {
                await ensureLarkWriteAuth();
                return;
            }
            showErrorToast(error, isLark ? '合并到飞书失败，请重试' : '写入 PRD 失败，请重试');
        }
    };

    const markNotApplicable = async () => {
        if (!guard || !notApplicableReason.trim()) return;
        try {
            await notApplicableMutation.mutateAsync({ ...guard, reason: notApplicableReason.trim() });
            showNotification({ type: 'success', message: `${finding.id} 已标记不适用` });
        } catch (error) {
            showErrorToast(error, '标记不适用失败');
        }
    };

    const appliedContent = (resolved?.changes ?? [])
        .map((change) => change.newContent)
        .filter((content): content is string => Boolean(content))
        .join('\n');
    const adviceDisplay = buildQualityAdviceDisplay(finding);

    return (
        <article className={expanded ? 'mb-2' : undefined}>
            <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
                <button
                    type="button"
                    className="flex min-w-0 flex-1 items-center gap-2 border-0 bg-transparent p-0 text-left"
                    aria-expanded={expanded}
                    onClick={onToggle}
                >
                    {isPending ? (
                        <QualityReviewPendingIcon className="size-5 shrink-0 text-[var(--color-line-border-strong,#c4c7ca)]" />
                    ) : (
                        <QualityReviewSuccessIcon className="size-5 shrink-0 text-[var(--color-text-text-success,var(--app-success))]" />
                    )}
                    <span className="shrink-0 text-[14px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{finding.id}</span>
                    <span className="min-w-0 flex-1 text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">{finding.title}</span>
                </button>
                <div className="ml-9 flex shrink-0 items-center gap-3 sm:ml-0">
                    <span className="text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{findingBadge(finding)}</span>
                    {isLark && lark?.objType ? (
                        <span className="rounded-[4px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] px-2 py-1 text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                            {lark.objType}
                        </span>
                    ) : null}
                    {suggestionOnly ? (
                        <span className="rounded-[4px] bg-[var(--tag-status-success-bg,var(--app-success-soft))] px-2 py-1 text-[12px] text-[var(--tag-status-success-fg,var(--app-success))]">建议项</span>
                    ) : null}
                    <GateButton
                        type="text"
                        size="xs"
                        className="!text-[var(--color-text-text-brand,#0068ff)] hover:!text-[var(--color-link-pressed,#004fd9)]"
                        onClick={() => onLocate(finding, 0)}
                    >
                        <QualityReviewLocatePrdIcon className="size-3.5 shrink-0" /> 定位PRD
                    </GateButton>
                </div>
            </div>

            {expanded ? (
                <div className="ml-9 mt-4 flex flex-col gap-2">
                    <div className="flex flex-wrap items-center gap-1 text-[12px]">
                        <span className="font-medium text-[var(--color-text-text-primary,var(--app-text))]">{finding.locationLabel}</span>
                        {findingStandard(finding) ? (
                            <>
                                <QualityReviewForwardArrowIcon className="size-3.5 shrink-0 text-[var(--color-icon-icon-secondary,#84888c)]" />
                                <span className="text-[var(--color-text-text-tertiary,var(--app-text-muted))]">质量标准 {findingStandard(finding)}</span>
                            </>
                        ) : null}
                    </div>
                    {finding.excerpt ? (
                        <div className="flex w-fit max-w-full items-center gap-2 rounded-[4px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] px-2 py-2 text-[12px] leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
                            <span className="min-w-0 whitespace-pre-wrap break-words">{finding.excerpt}</span>
                            <span className="inline-flex h-4 min-w-4 shrink-0 items-center justify-center whitespace-nowrap rounded-[3px] bg-[var(--color-text-text-warning,var(--app-warning))] px-1 text-[11px] font-semibold text-white">
                                {Math.abs(finding.deduction) * 10}
                            </span>
                        </div>
                    ) : null}
                    {finding.statusNote ? (
                        <div className="rounded-[4px] bg-[var(--app-warning-soft)] px-2 py-2 text-[12px] leading-5 text-[var(--color-text-text-warning,var(--app-warning))]">
                            {formatFindingStatusNote(finding.statusNote)}
                        </div>
                    ) : null}

                    {resolved ? (
                        <div className="flex flex-col gap-2">
                            {resolved.action === 'applied' ? (
                                <>
                                    <div className="flex min-h-7 flex-wrap items-center justify-between gap-2 text-[13px] font-medium text-[var(--color-text-text-success,var(--app-success))]">
                                        <span className="flex items-center gap-1"><QualityReviewSuccessIcon className="size-4 shrink-0" />已确认</span>
                                        {canEditManual ? (
                                            <GateButton type="secondary" size="xxs" onClick={() => onEdit(finding)}>重新编辑</GateButton>
                                        ) : null}
                                    </div>
                                    <div className="flex min-h-10 items-center rounded-[6px] bg-[var(--color-cmpt-input,var(--app-surface-alt))] px-2 py-2.5 text-[13px] leading-5 text-[var(--color-text-text-primary,var(--app-text))]">
                                        {finding.writePlan.mode === 'manual_decision'
                                            ? (isLark ? '已在飞书中修改并确认' : 'PRD 已编辑并保存')
                                            : <>已写入 · <span className="whitespace-pre-wrap">{appliedContent || finding.suggestion}</span></>}
                                    </div>
                                    {finding.writePlan.mode === 'structured_patch' && !isLark ? (
                                        <div className="flex flex-wrap gap-2">
                                            <GateButton type="secondary" size="xxs" onClick={() => onViewApplied(finding, resolved)}>
                                                查看写入后
                                            </GateButton>
                                        </div>
                                    ) : null}
                                </>
                            ) : (
                                <>
                                    <div className="flex items-center gap-1 text-[13px] font-medium text-[var(--color-text-text-warning,var(--app-warning))]">
                                        <QualityReviewAlertIcon className="size-4 shrink-0" />本问题不适用
                                    </div>
                                    <div className="flex min-h-10 items-center rounded-[6px] bg-[var(--color-cmpt-input,var(--app-surface-alt))] px-2 py-2.5 text-[13px] leading-5 text-[var(--color-text-text-primary,var(--app-text))]">
                                        原因：{resolved.reason || '未填写'} · 本条不处理
                                    </div>
                                </>
                            )}
                        </div>
                    ) : notApplicableOpen ? (
                        <div className="flex flex-col gap-2">
                            <div className="flex flex-wrap items-end justify-between gap-3">
                                <div>
                                    <div className="text-[13px] font-medium text-[var(--color-text-text-primary,var(--app-text))]">本条缺口将不处理。请说明为何本问题不适用此质量标准（必填）。</div>
                                    <div className="mt-1 text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">反馈用于筛选不合理标准、持续改进与自进化。</div>
                                </div>
                                <div className="flex gap-2">
                                    <GateButton type="secondary" size="xxs" disabled={busy} onClick={() => setNotApplicableOpen(false)}>取消</GateButton>
                                    <GateButton type="primary" size="xxs" loading={notApplicableMutation.isPending} disabled={busy || !notApplicableReason.trim()} onClick={() => void markNotApplicable()}>
                                        确认不适用
                                    </GateButton>
                                </div>
                            </div>
                            <GateTextarea
                                value={notApplicableReason}
                                minRows={3}
                                placeholder="例如：本需求为内部配置项，无对外成功指标口径，该质量标准对本需求不适用…"
                                onChange={(event) => setNotApplicableReason(event.target.value)}
                            />
                        </div>
                    ) : (
                        <div className="flex flex-col gap-2">
                            <div className="flex flex-wrap items-center justify-between gap-3">
                                <div className="flex items-center gap-1 bg-gradient-to-r from-[#901dc6] to-[#1e5efe] bg-clip-text text-[14px] font-medium text-transparent">
                                    <RequirementReviewAiIcon />
                                    <span>建议</span>
                                </div>
                                <div className="flex flex-wrap items-center justify-end gap-2">
                                    {canMarkNotApplicable ? (
                                        <GateButton type="secondary" size="xxs" disabled={busy} onClick={() => setNotApplicableOpen(true)}>
                                            本问题不适用
                                        </GateButton>
                                    ) : null}
                                    {canMergeStructured ? (
                                        <GateButton type="primary" size="xxs" loading={applyMutation.isPending || oauthPending} disabled={busy} onClick={() => void applyStructured()}>
                                            {isLark ? '确认并写入Lark' : '确认并写入'}
                                        </GateButton>
                                    ) : null}
                                    {canEditManual && isPending ? (
                                        <GateButton type="primary" size="xxs" disabled={busy} onClick={() => onEdit(finding)}>
                                            去编辑
                                        </GateButton>
                                    ) : null}
                                    {canConfirmExternal ? (
                                        <GateButton type="primary" size="xxs" disabled={busy} onClick={() => onExternalEdit(finding)}>
                                            去编辑
                                        </GateButton>
                                    ) : null}
                                </div>
                            </div>

                            {canMergeStructured ? (
                                <div className="flex flex-col gap-2">
                                    {changes.map((change, index) => (
                                        <div key={change.changeId} className="flex flex-col gap-1">
                                            {changes.length > 1 && change.changeSummary ? (
                                                <div className="text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{change.changeSummary}</div>
                                            ) : null}
                                            {change.action !== 'delete' ? (
                                                <GateTextarea
                                                    value={change.newContent ?? ''}
                                                    minRows={2}
                                                    onChange={(event) => setChanges((current) => current.map((item, itemIndex) => (
                                                        itemIndex === index ? { ...item, newContent: event.target.value } : item
                                                    )))}
                                                />
                                            ) : (
                                                <div className="flex min-h-10 items-center rounded-[6px] bg-[var(--color-cmpt-input,var(--app-surface-alt))] px-2 py-2.5 text-[13px] text-[var(--color-text-text-primary,var(--app-text))]">{finding.suggestion}</div>
                                            )}
                                        </div>
                                    ))}
                                </div>
                            ) : null}

                            {(!canMergeStructured || finding.writePlan.mode !== 'structured_patch') ? (
                                <div className="min-h-10 rounded-[6px] bg-[var(--color-cmpt-input,var(--app-surface-alt))] px-2 py-2.5 text-[13px] leading-5 text-[var(--color-text-text-primary,var(--app-text))]">
                                    {adviceDisplay.showSuggestion ? (
                                        <div className="whitespace-pre-wrap">{finding.suggestion}</div>
                                    ) : null}
                                    {adviceDisplay.manualItems.length > 0 ? (
                                        <ol className={`mb-0 flex list-decimal flex-col gap-1 pl-5 ${adviceDisplay.showSuggestion ? 'mt-2' : 'mt-0'}`}>
                                            {adviceDisplay.manualItems.map((item) => (
                                                <li key={item.itemId}>{item.instruction}</li>
                                            ))}
                                        </ol>
                                    ) : null}
                                </div>
                            ) : null}
                        </div>
                    )}
                </div>
            ) : null}
        </article>
    );
}

export function RequirementQualityReviewWorkspace({ workItem }: RequirementQualityReviewWorkspaceProps) {
    const queryClient = useQueryClient();
    const detailQuery = useRequirementQualityReviewQuery(workItem.id);
    const detail = detailQuery.data;
    const [selectedRoundId, setSelectedRoundId] = useState('');
    const [requestedRoundId, setRequestedRoundId] = useState('');
    const [expandedFindingId, setExpandedFindingId] = useState('');
    const [locatedFinding, setLocatedFinding] = useState<QualityFinding | null>(null);
    const [locationIndex, setLocationIndex] = useState(0);
    const [externalEditFinding, setExternalEditFinding] = useState<QualityFinding | null>(null);
    const [editingFinding, setEditingFinding] = useState<QualityFinding | null>(null);
    const [editorLocationIndex, setEditorLocationIndex] = useState(0);
    const [editorInitialContent, setEditorInitialContent] = useState('');
    const [editorContent, setEditorContent] = useState('');
    const [editorLoading, setEditorLoading] = useState(false);
    const [editorLoadError, setEditorLoadError] = useState('');
    const [editorLocationFound, setEditorLocationFound] = useState(true);
    const [appliedPreview, setAppliedPreview] = useState<{
        finding: QualityFinding;
        resolution: QualityResolution;
    } | null>(null);
    const [appliedPreviewContent, setAppliedPreviewContent] = useState('');
    const [appliedPreviewLoading, setAppliedPreviewLoading] = useState(false);
    const [appliedPreviewError, setAppliedPreviewError] = useState('');
    const [appliedPreviewChangeIndex, setAppliedPreviewChangeIndex] = useState(0);
    const [actionError, setActionError] = useState<unknown>(null);
    const [materialSelectOpen, setMaterialSelectOpen] = useState(false);
    const markdownEditorRef = useRef<MarkdownPreviewEditorHandle | null>(null);
    const appliedPreviewRequestId = useRef(0);
    const previousCurrentRoundId = useRef('');
    const refreshedProjectionKey = useRef('');
    const followCurrentRound = useRef(true);
    const retryMutation = useRetryQualityReviewMutation(workItem.id);
    const startMutation = useStartQualityReviewMutation(workItem.id);
    const reselectMutation = useReselectQualityReviewMutation(workItem.id);
    const confirmFailureMutation = useConfirmQualityFailureMutation(workItem.id);
    const confirmAllMutation = useConfirmAllQualityFindingsMutation(workItem.id);
    const saveManualMutation = useSaveManualQualityFindingMutation(workItem.id, editingFinding?.id ?? '');
    const confirmExternalMutation = useConfirmExternalQualityFindingMutation(workItem.id, externalEditFinding?.id ?? '');
    const larkAuthQuery = useQualityLarkAuthStatusQuery(
        workItem.id,
        Boolean(detailQuery.data?.lark?.writeSupported),
    );

    useEffect(() => {
        if (detail?.status !== 'passed' || detail.taskStatus !== 'completed') return;
        const refreshKey = `${detail.workItemId}:${detail.updatedAt}`;
        if (refreshedProjectionKey.current === refreshKey) return;
        refreshedProjectionKey.current = refreshKey;
        invalidateRequirementCollectionQueries(queryClient);
        void Promise.all([
            queryClient.invalidateQueries({ queryKey: ['work-item', workItem.id] }),
            queryClient.invalidateQueries({ queryKey: ['work-items'] }),
            queryClient.invalidateQueries({ queryKey: ['requirement', workItem.requirementId] }),
        ]);
    }, [detail?.status, detail?.taskStatus, detail?.updatedAt, detail?.workItemId, queryClient, workItem.id, workItem.requirementId]);

    useEffect(() => {
        const params = new URLSearchParams(window.location.search);
        const oauthResult = params.get('lark_oauth');
        if (!oauthResult) return;
        params.delete('lark_oauth');
        params.delete('message');
        const next = `${window.location.pathname}${params.toString() ? `?${params.toString()}` : ''}${window.location.hash}`;
        window.history.replaceState({}, '', next);
        void queryClient.invalidateQueries({ queryKey: requirementQualityReviewQueryKey(workItem.id) });
        void larkAuthQuery.refetch();
        if (oauthResult === 'success') {
            showNotification({ type: 'success', message: '飞书写权限授权成功' });
        } else {
            showNotification({ type: 'error', message: '飞书写权限授权失败，请重试' });
        }
    }, [larkAuthQuery, queryClient, workItem.id]);

    useEffect(() => {
        if (!detail?.currentRoundId) return;
        const previousRoundId = previousCurrentRoundId.current;
        const shouldFollowNewRound = followCurrentRound.current
            && Boolean(previousRoundId)
            && previousRoundId !== detail.currentRoundId;
        setSelectedRoundId((current) => (
            !current || shouldFollowNewRound ? detail.currentRoundId : current
        ));
        if (shouldFollowNewRound) {
            setRequestedRoundId('');
            setLocatedFinding(null);
            setAppliedPreview(null);
        }
        previousCurrentRoundId.current = detail.currentRoundId;
    }, [detail?.currentRoundId]);

    const historical = Boolean(selectedRoundId && selectedRoundId !== detail?.currentRoundId);
    const roundQuery = useQualityRoundQuery(
        workItem.id,
        selectedRoundId,
        Boolean(selectedRoundId) && requestedRoundId === selectedRoundId,
    );
    const activeReview: QualityAIResult | null = historical
        ? roundQuery.data?.round.aiResult ?? null
        : detail?.review ?? null;
    const activeResolutions = historical
        ? roundQuery.data?.round.resolutions ?? []
        : detail?.resolutions ?? [];
    const resolutionMap = useMemo(
        () => new Map(activeResolutions.map((item) => [item.findingId, item])),
        [activeResolutions],
    );
    const editorTrackedLocations = useMemo<EditorTrackedLocation[]>(() => {
        if (!editingFinding || historical || !activeReview) return [];
        return activeReview.findings
            .filter((finding) => {
                if (finding.status !== 'pending' || finding.writePlan.mode !== 'manual_decision') return false;
                const resolution = resolutionMap.get(finding.id);
                return !resolution || resolution.action === 'applied';
            })
            .flatMap((finding) => effectiveWorkingLocations(finding, detail).map((location, locationIndex) => ({
                findingId: finding.id,
                locationIndex,
                location,
            })));
    }, [activeReview, detail, editingFinding, historical, resolutionMap]);
    const editorLocateTargets = useMemo(
        () => editorTrackedLocations.map((item) => ({
            quote: item.location.quote,
            headingPath: item.location.headingPath,
            occurrence: item.location.occurrence,
        })),
        [editorTrackedLocations],
    );
    const editorActiveLocateIndex = useMemo(
        () => editorTrackedLocations.findIndex((item) => (
            item.findingId === editingFinding?.id && item.locationIndex === editorLocationIndex
        )),
        [editingFinding?.id, editorLocationIndex, editorTrackedLocations],
    );
    const editorVisibleLocateIndexes = useMemo(
        () => editorTrackedLocations
            .map((item, index) => item.findingId === editingFinding?.id ? index : -1)
            .filter((index) => index >= 0),
        [editingFinding?.id, editorTrackedLocations],
    );
    const guard = buildGuard(detail);
    const suggestionOnly = Boolean(activeReview?.score && activeReview.score.percentage >= 90 && activeReview.score.reviewable);
    const pendingCount = activeReview?.findings.filter((finding) => (
        finding.status === 'pending' && !resolutionMap.has(finding.id) && !suggestionOnly
    )).length ?? 0;
    const hasCurrentCompletedRound = !historical
        && Boolean(detail?.currentRoundId && detail.review?.reviewState === 'completed');
    const failedWithRound = detail?.status === 'failed' && hasCurrentCompletedRound;
    const submitFailedWithRound = detail?.status === 'pending_actions'
        && hasCurrentCompletedRound
        && Boolean(actionError);
    const actionFailedWithRound = failedWithRound || submitFailedWithRound;
    const actionLoading = reselectMutation.isPending
        || retryMutation.isPending
        || confirmAllMutation.isPending
        || detail?.status === 'waiting_ai';
    const readonly = historical || detail?.status === 'passed' || detail?.status === 'invalidated' || actionFailedWithRound;
    const previewText = roundQuery.data?.preview ?? '';
    const selectedLocation = locatedFinding?.locations[locationIndex]
        ?? externalEditFinding?.locations[0];
    const larkSourceUrl = detail?.lark?.sourceUrl
        || activeReview?.source.sourceUrl
        || '';
    const larkLocateUrl = detail?.lark
        ? buildLarkLocateUrl(larkSourceUrl, selectedLocation?.blockId)
        : '';
    const larkEmbeddable = Boolean(detail?.lark?.embeddable && larkLocateUrl);
    const larkWriteAuthorized = Boolean(
        detail?.permissions.larkWriteAuthorized || larkAuthQuery.data?.authorized,
    );
    const previewHighlightRange = useMemo(
        () => resolveQualityLocationRange(previewText, locatedFinding?.locations[locationIndex]) ?? undefined,
        [previewText, locatedFinding, locationIndex],
    );
    const appliedPreviewChanges = useMemo(
        () => appliedPreview?.resolution.changes ?? [],
        [appliedPreview],
    );
    const appliedPreviewChange = appliedPreviewChanges[appliedPreviewChangeIndex];
    const appliedPreviewArtifact = appliedPreview?.resolution.artifact ?? detail?.workingArtifact;
    const appliedPreviewHighlightRange = useMemo(() => {
        if (!appliedPreview || !appliedPreviewChange || !appliedPreviewContent) return undefined;
        const location = appliedPreview.finding.locations[appliedPreviewChange.locationIndex];
        if (!location) return undefined;
        const newContent = appliedPreviewChange.newContent?.trim() ?? '';
        if (!newContent) {
            return resolveQualityLocationRange(appliedPreviewContent, {
                ...location,
                quote: null,
            }) ?? undefined;
        }
        const occurrence = appliedPreviewChanges
            .slice(0, appliedPreviewChangeIndex + 1)
            .filter((change) => change.newContent?.trim() === newContent)
            .length;
        return resolveQualityLocationRange(appliedPreviewContent, {
            ...location,
            quote: newContent,
            occurrence,
        }) ?? undefined;
    }, [appliedPreview, appliedPreviewChange, appliedPreviewChangeIndex, appliedPreviewChanges, appliedPreviewContent]);
    const selectedRoundSummary = detail?.roundSummaries.find((round) => round.roundId === selectedRoundId);
    const activePassed = historical
        ? Boolean(selectedRoundSummary?.passed)
        : detail?.status === 'passed' && !detail.manualPass;

    useEffect(() => {
        if (historical || !activeReview?.findings.length) {
            setExpandedFindingId('');
            return;
        }
        setExpandedFindingId((current) => {
            const currentFinding = activeReview.findings.find((finding) => finding.id === current);
            const firstPending = activeReview.findings.find((finding) => (
                finding.status === 'pending' && !resolutionMap.has(finding.id) && !suggestionOnly
            ));
            if (!currentFinding) return firstPending?.id ?? activeReview.findings[0].id;
            if (resolutionMap.has(currentFinding.id) && firstPending) return firstPending.id;
            return current;
        });
    }, [activeReview, historical, resolutionMap, suggestionOnly]);

    const selectRound = (roundId: string) => {
        followCurrentRound.current = roundId === detail?.currentRoundId;
        setSelectedRoundId(roundId);
        setLocatedFinding(null);
        setAppliedPreview(null);
        setRequestedRoundId(roundId !== detail?.currentRoundId ? roundId : '');
    };

    const locate = (finding: QualityFinding, index: number) => {
        setAppliedPreview(null);
        setExternalEditFinding(null);
        setEditingFinding(null);
        setLocatedFinding(finding);
        setLocationIndex(index);
        if (!detail?.lark) {
            const roundId = selectedRoundId || detail?.currentRoundId || '';
            setRequestedRoundId(roundId);
        }
    };

    const openExternalEdit = (finding: QualityFinding) => {
        setLocatedFinding(null);
        setAppliedPreview(null);
        setEditingFinding(null);
        setExternalEditFinding(finding);
        setLocationIndex(0);
    };

    const confirmExternalEdit = async () => {
        const latestGuard = buildGuard(detail);
        if (!externalEditFinding || !latestGuard) return;
        try {
            await confirmExternalMutation.mutateAsync(latestGuard);
            showNotification({ type: 'success', message: `${externalEditFinding.id} 已确认外部修改` });
            setExternalEditFinding(null);
        } catch (error) {
            showErrorToast(error, '确认外部修改失败');
        }
    };

    const openEditor = async (finding: QualityFinding) => {
        if (detail?.lark) {
            openExternalEdit(finding);
            return;
        }
        const artifact = detail?.workingArtifact;
        if (!artifact || artifact.format !== 'md') {
            showErrorToast(new Error('只有 Markdown PRD 支持在线编辑'), '无法打开 PRD 编辑器');
            return;
        }
        setLocatedFinding(null);
        setExternalEditFinding(null);
        setAppliedPreview(null);
        setEditingFinding(finding);
        setEditorLocationIndex(0);
        setEditorContent('');
        setEditorInitialContent('');
        setEditorLoadError('');
        setEditorLocationFound(true);
        setEditorLoading(true);
        try {
            const content = await fetchRequirementArtifactContent(workItem.requirementId, artifact.artifactId);
            setEditorContent(content.content);
            setEditorInitialContent(content.content);
        } catch (error) {
            setEditorLoadError(getErrorMessage(error, 'PRD 内容加载失败，请关闭后重试'));
        } finally {
            setEditorLoading(false);
        }
    };

    const closeEditor = () => {
        if (saveManualMutation.isPending) return;
        setEditingFinding(null);
        setEditorLoadError('');
    };

    const openAppliedPreview = async (finding: QualityFinding, resolution: QualityResolution) => {
        const artifact = resolution.artifact ?? detail?.workingArtifact;
        if (!artifact || artifact.format !== 'md') {
            showErrorToast(new Error('写入后的 Markdown PRD 不存在'), '无法查看写入结果');
            return;
        }
        const requestId = appliedPreviewRequestId.current + 1;
        appliedPreviewRequestId.current = requestId;
        setLocatedFinding(null);
        setEditingFinding(null);
        setAppliedPreview({ finding, resolution });
        setAppliedPreviewContent('');
        setAppliedPreviewError('');
        setAppliedPreviewChangeIndex(0);
        setAppliedPreviewLoading(true);
        try {
            const content = await fetchRequirementArtifactContent(workItem.requirementId, artifact.artifactId);
            if (appliedPreviewRequestId.current === requestId) {
                setAppliedPreviewContent(content.content);
            }
        } catch (error) {
            if (appliedPreviewRequestId.current === requestId) {
                setAppliedPreviewError(getErrorMessage(error, '写入后的 PRD 加载失败，请关闭后重试'));
            }
        } finally {
            if (appliedPreviewRequestId.current === requestId) {
                setAppliedPreviewLoading(false);
            }
        }
    };

    const closeAppliedPreview = () => {
        appliedPreviewRequestId.current += 1;
        setAppliedPreview(null);
        setAppliedPreviewContent('');
        setAppliedPreviewError('');
        setAppliedPreviewLoading(false);
    };

    const saveEditor = async () => {
        const latestGuard = buildGuard(detail);
        const content = markdownEditorRef.current?.getMarkdown() ?? editorContent;
        if (!editingFinding || !latestGuard || content === editorInitialContent) return;
        const groupedOverrides = new Map<string, QualityLocationOverrideInput>();
        for (const mapped of markdownEditorRef.current?.getMappedLocations() ?? []) {
            const tracked = editorTrackedLocations[mapped.locationIndex];
            if (!tracked) continue;
            const override = groupedOverrides.get(tracked.findingId) ?? {
                findingId: tracked.findingId,
                locations: [],
            };
            override.locations.push({
                locationIndex: tracked.locationIndex,
                location: mapped.location,
            });
            groupedOverrides.set(tracked.findingId, override);
        }
        try {
            await saveManualMutation.mutateAsync({
                ...latestGuard,
                content,
                locationOverrides: Array.from(groupedOverrides.values()),
            });
            setEditingFinding(null);
            setEditorLoadError('');
            setExpandedFindingId(editingFinding.id);
        } catch (error) {
            showErrorToast(error, '保存 PRD 失败，请重试');
        }
    };

    const handleEditorLocateResult = useCallback((found: boolean) => {
        setEditorLocationFound((current) => current === found ? current : found);
    }, []);

    const reconcileActionFailure = async (error: unknown, previousUpdatedAt?: string) => {
        const refreshed = await detailQuery.refetch();
        const latest = refreshed.data;
        if (latest?.status === 'waiting_ai') {
            setActionError(null);
            return;
        }
        if (latest?.status === 'failed' && latest.updatedAt !== previousUpdatedAt) {
            setActionError(null);
            return;
        }
        setActionError(refreshed.error ?? error);
    };

    const confirmAll = async () => {
        if (!guard || pendingCount > 0) return;
        const previousUpdatedAt = detail?.updatedAt;
        followCurrentRound.current = true;
        setActionError(null);
        try {
            await confirmAllMutation.mutateAsync(guard);
            setActionError(null);
        } catch (error) {
            await reconcileActionFailure(error, previousUpdatedAt);
        }
    };

    const retryCurrentReview = async () => {
        setActionError(null);
        const refreshed = await detailQuery.refetch();
        if (refreshed.error || !refreshed.data) {
            setActionError(refreshed.error ?? new Error('刷新审查状态失败，请稍后重试'));
            return;
        }
        const latest = refreshed.data;
        if (latest.status === 'waiting_ai' || latest.status === 'passed') return;

        const retryAI = latest.status === 'failed'
            || (latest.status === 'pending_actions' && latest.review?.reviewState !== 'completed');
        const nextGuard = retryAI ? buildRetryGuard(latest) : buildGuard(latest);
        if (!nextGuard) {
            setActionError(new Error('当前审查状态已变化，请刷新页面后重试'));
            return;
        }
        try {
            if (retryAI) {
                await retryMutation.mutateAsync(nextGuard);
            } else if (latest.status === 'pending_actions') {
                followCurrentRound.current = true;
                await confirmAllMutation.mutateAsync(nextGuard);
            } else {
                setActionError(new Error('当前状态不支持重试'));
                return;
            }
            setActionError(null);
        } catch (error) {
            await reconcileActionFailure(error, latest.updatedAt);
        }
    };

    const skipFailedReview = async () => {
        setActionError(null);
        const refreshed = await detailQuery.refetch();
        if (refreshed.error || !refreshed.data) {
            setActionError(refreshed.error ?? new Error('刷新审查状态失败，请稍后重试'));
            return;
        }
        const latest = refreshed.data;
        const failureGuard = buildFailureConfirmationGuard(latest);
        if (!latest.permissions.canConfirmFailure || !failureGuard) {
            setActionError(new Error('当前质量审查状态已变化，请刷新页面'));
            return;
        }
        try {
            await confirmFailureMutation.mutateAsync(failureGuard);
            setActionError(null);
        } catch (error) {
            setActionError(error);
        }
    };

    const reselectPRD = async (artifactId: string) => {
        if (!detail || !detail.permissions.canReselect) return;
        setActionError(null);
        try {
            await reselectMutation.mutateAsync({
                cycleId: detail.cycleId,
                roundId: detail.currentRoundId,
                expectedArtifactId: detail.workingArtifact?.artifactId ?? '',
                expectedChecksum: detail.workingArtifact?.checksum ?? '',
                artifactId,
            });
            followCurrentRound.current = true;
            setSelectedRoundId('');
            showNotification({ type: 'success', message: '已指定 PRD，正在重新审查' });
        } catch (error) {
            setActionError(error);
        }
    };

    if (detailQuery.isLoading && !detail) {
        return (
            <section className="relative min-h-[180px] rounded-[8px] border border-solid border-[var(--color-line-border-subtle,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))]">
                <ReviewProcessingOverlay message="正在加载质量审查" />
            </section>
        );
    }
    if (detailQuery.isError && !detail) {
        return (
            <div>
                <GateAlert type="error" title="PRD 质量审查加载失败" rightSection={<GateButton type="secondary" size="xs" onClick={() => void detailQuery.refetch()}>重试</GateButton>}>
                    请稍后重试
                </GateAlert>
            </div>
        );
    }
    if (!detail) return null;

    const selectionCandidates: QualityReviewMaterialCandidate[] = (detail.candidates ?? []).map((item) => ({
        artifactId: item.artifactId,
        title: item.title || item.fileName,
        kind: item.kind === 'link' ? 'link' : 'md',
        category: item.category || 'PRD',
        isFinal: true,
    }));
    const needsArtifactSelection = Boolean(detail.needsArtifactSelection && selectionCandidates.length > 0);
    const showReviewContent = detail.status !== 'waiting_source'
        && (detail.status !== 'invalidated' || historical)
        && !detail.autoPassReason
        && (detail.status !== 'failed' || failedWithRound || historical)
        && activeReview?.reviewState === 'completed';
    const processedCount = activeReview
        ? activeReview.findings.length - pendingCount
        : 0;
    const actionErrorMessage = actionError
        ? getErrorMessage(actionError, 'AI 评分失败，请稍后重试')
        : null;
    const bottomFailureMessage = actionErrorMessage
        ?? detail.error?.message
        ?? (detail.permissions.canConfirmFailure ? 'AI 评分失败，可重试或跳过' : '操作失败，请稍后重试');
    const classificationRequired = !actionLoading && activeReview?.reviewState === 'awaiting_classification';
    const standaloneFailureMessage = actionErrorMessage
        ?? detail.error?.message
        ?? (activeReview?.messages.filter(Boolean).join('；') || 'AI 未能完成质量审查，可重试或跳过');
    const standaloneFailure = !detail.manualPass && !actionLoading && (
        (detail.status === 'failed' && !failedWithRound)
        || activeReview?.reviewState === 'insufficient_material'
    );
    const canRetryFailure = detail.permissions.canRetry || submitFailedWithRound;
    const failureActions = canRetryFailure || detail.permissions.canConfirmFailure ? (
        <div className="flex items-center gap-2">
            {canRetryFailure ? (
                <GateButton
                    type="primary"
                    size="xs"
                    loading={retryMutation.isPending}
                    disabled={confirmFailureMutation.isPending}
                    onClick={() => void retryCurrentReview()}
                >
                    重试
                </GateButton>
            ) : null}
            {detail.permissions.canConfirmFailure ? (
                <GateButton
                    type="secondary"
                    size="xs"
                    loading={confirmFailureMutation.isPending}
                    disabled={retryMutation.isPending}
                    onClick={() => void skipFailedReview()}
                >
                    跳过
                </GateButton>
            ) : null}
        </div>
    ) : undefined;

    return (
        <section className={`relative flex min-w-0 flex-col gap-8 rounded-[8px] border border-solid border-[var(--color-line-border-subtle,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] p-6 text-[var(--color-text-text-primary,var(--app-text))] ${actionLoading ? 'min-h-[180px]' : ''}`}>
            <header className="flex flex-wrap items-center justify-between gap-3">
                <div className="flex items-center gap-1">
                    <h2 className="m-0 text-[16px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
                        {historical ? '需求质量审查历史回看' : '需求质量审查工作区'}
                    </h2>
                </div>
                <RoundSwitcher rounds={detail.roundSummaries} selectedRoundId={selectedRoundId} onSelect={selectRound} />
            </header>

            {!historical && detail.status !== 'waiting_source' ? (
                <div className="rounded-[8px] border border-solid border-[var(--color-line-border-subtle,var(--app-border))] p-4 text-[13px]">
                    <div className="font-medium">本次主审 PRD：{detail.workingArtifact?.fileName || '尚未指定'}</div>
                    {detail.permissions.canReselect ? (
                        <div className="mt-3 flex flex-wrap items-center gap-2">
                            <span>选择当前任务中的 Markdown PRD 并重新审查：</span>
                            {(detail.availableArtifacts ?? []).map((artifact) => (
                                <GateButton key={artifact.artifactId} type="secondary" size="xs" loading={reselectMutation.isPending} onClick={() => void reselectPRD(artifact.artifactId)}>
                                    {artifact.fileName}
                                </GateButton>
                            ))}
                            {!detail.availableArtifacts?.length ? <span>当前产品设计任务没有可用 Markdown 文档，请先上传 PRD。</span> : null}
                        </div>
                    ) : null}
                </div>
            ) : null}

            {detail.status === 'waiting_source' ? (
                <div className="flex min-h-[180px] flex-col items-center justify-center gap-4 rounded-[6px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] px-6 text-center text-[14px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                    {needsArtifactSelection ? (
                        <>
                            <p className="m-0">请选择要审查的物料后开始 PRD 质量审查。</p>
                            {detail.permissions.canStartArtifactSelection ? (
                                <GateButton type="primary" size="sm" onClick={() => setMaterialSelectOpen(true)}>
                                    选择审查物料
                                </GateButton>
                            ) : null}
                        </>
                    ) : (
                        <p className="m-0">来源普通任务完成后，将自动展示并开始 PRD 质量审查。</p>
                    )}
                </div>
            ) : null}
            {standaloneFailure ? (
                <GateAlert
                    type="error"
                    title={activeReview?.reviewState === 'insufficient_material' ? 'PRD 信息不足，无法评分' : 'PRD 质量审查失败'}
                    rightSection={failureActions}
                >
                    {standaloneFailureMessage}
                </GateAlert>
            ) : null}
            {classificationRequired ? (
                <GateAlert type="warning" title="PRD 分类信息待确认">
                    {activeReview?.messages.join('；') || '当前 PRD 尚未完成分类，分类完成后将继续质量审查。'}
                </GateAlert>
            ) : null}
            {detail.autoPassReason ? (
                <GateAlert type="success" title="无需审查，已自动通过">
                    {detail.autoPassReason === 'FINAL_NOT_FOUND' ? '来源任务没有最终产物' : '最终产物不是 Markdown 格式文档'}
                </GateAlert>
            ) : null}
            {detail.manualPass ? (
                <GateAlert type="success" title="PRD 质量审查已跳过">
                    AI 质量审查失败，已由「{detail.manualPassedBy?.userName || detail.manualPassedBy?.userId || '未知用户'}」于「{formatManualPassTime(detail.manualPassedAt)}」跳过本次审查。
                </GateAlert>
            ) : null}

            {historical && roundQuery.isLoading ? (
                <div className="flex min-h-[180px] items-center justify-center"><Loading size={20} /></div>
            ) : null}

            {showReviewContent && activeReview ? (
                historical ? (
                    <HistoricalReview
                        review={activeReview}
                        resolutions={activeResolutions}
                        createdAt={roundQuery.data?.round.createdAt ?? selectedRoundSummary?.createdAt}
                        passed={activePassed}
                        onLocate={locate}
                    />
                ) : (
                    <div className="flex flex-col gap-8">
                        {activeReview.findings.length > 0 ? (
                            <div className="flex flex-col gap-4">
                                {activeReview.findings.map((finding) => (
                                    <FindingCard
                                        key={`${finding.id}-${finding.writePlan.planId}`}
                                        finding={finding}
                                        workItemId={workItem.id}
                                        guard={guard}
                                        readonly={readonly}
                                        suggestionOnly={suggestionOnly}
                                        permissions={detail.permissions}
                                        lark={detail.lark}
                                        larkWriteAuthorized={larkWriteAuthorized}
                                        resolved={resolutionMap.get(finding.id)}
                                        expanded={expandedFindingId === finding.id}
                                        onToggle={() => setExpandedFindingId((current) => current === finding.id ? '' : finding.id)}
                                        onLocate={locate}
                                        onEdit={(item) => void openEditor(item)}
                                        onExternalEdit={openExternalEdit}
                                        onViewApplied={(item, resolution) => void openAppliedPreview(item, resolution)}
                                    />
                                ))}
                            </div>
                        ) : (
                            <div className="flex min-h-8 items-center gap-2" role="status">
                                <IconCircleCheckFilled size={16} aria-hidden className="shrink-0 text-[var(--color-text-text-success,var(--app-success))]" />
                                <span className="text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">本轮无质量缺口，评分已达门槛</span>
                            </div>
                        )}

                        <footer className="flex flex-wrap items-end justify-between gap-4">
                            <ScoreStatusBar review={activeReview} processedCount={processedCount} passed={activePassed} />
                            {!readonly && detail.permissions.canConfirmAll && detail.status === 'pending_actions' ? (
                                <GateButton type="primary" size="md" loading={confirmAllMutation.isPending} disabled={pendingCount > 0} onClick={() => void confirmAll()}>
                                    一键确认全部
                                </GateButton>
                            ) : null}
                        </footer>
                        {actionFailedWithRound ? (
                            <GateAlert
                                type="error"
                                title="AI 评分失败"
                                rightSection={failureActions}
                            >
                                {bottomFailureMessage}
                            </GateAlert>
                        ) : null}
                    </div>
                )
            ) : null}

            {locatedFinding ? (
                <div className="fixed inset-y-0 right-0 z-[1200] flex w-[min(860px,92vw)] flex-col border-0 border-l border-solid border-[var(--color-line-border-subtle,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] text-[var(--color-text-text-primary,var(--app-text))] shadow-[-8px_0_24px_var(--app-shadow-pop)]">
                    <div className="flex flex-wrap items-center justify-between gap-2 border-0 border-b border-solid border-[var(--color-line-border-subtle,var(--app-border))] px-5 py-4">
                        <div>
                            <div className="font-semibold">PRD 预览 · {locatedFinding.id}</div>
                        </div>
                        <div className="flex items-center gap-2">
                            <span className="text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{locationIndex + 1}/{locatedFinding.locations.length}</span>
                            <GateButton type="secondary" size="xs" disabled={locationIndex <= 0} onClick={() => setLocationIndex((value) => value - 1)}><IconArrowLeft size={14} stroke={1.5} aria-hidden /></GateButton>
                            <GateButton type="secondary" size="xs" disabled={locationIndex >= locatedFinding.locations.length - 1} onClick={() => setLocationIndex((value) => value + 1)}><IconArrowRight size={14} stroke={1.5} aria-hidden /></GateButton>
                            {larkLocateUrl ? (
                                <GateButton type="secondary" size="xs" onClick={() => window.open(larkLocateUrl, '_blank', 'noopener,noreferrer')}>
                                    新标签打开
                                </GateButton>
                            ) : null}
                            <GateButton type="secondary" size="xs" onClick={() => setLocatedFinding(null)}>关闭</GateButton>
                        </div>
                    </div>
                    {detail.lark ? (
                        larkEmbeddable ? (
                            <iframe
                                key={larkLocateUrl}
                                title="飞书 PRD"
                                src={larkLocateUrl}
                                className="min-h-0 flex-1 border-0"
                                referrerPolicy="no-referrer"
                            />
                        ) : (
                            <div className="flex min-h-0 flex-1 flex-col items-start justify-center gap-3 p-5">
                                <GateAlert type="warning" title="当前类型不便内嵌预览">
                                    请在新标签打开飞书文档查看定位内容。
                                </GateAlert>
                                {larkLocateUrl ? (
                                    <GateButton type="primary" size="sm" onClick={() => window.open(larkLocateUrl, '_blank', 'noopener,noreferrer')}>
                                        打开飞书文档
                                    </GateButton>
                                ) : (
                                    <div className="text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">缺少飞书文档链接</div>
                                )}
                            </div>
                        )
                    ) : roundQuery.isLoading ? (
                        <div className="flex min-h-0 flex-1 items-center justify-center gap-2 text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                            <Loading size={16} />正在加载该轮 PRD 快照…
                        </div>
                    ) : (
                        <ArtifactPreviewBody
                            fileName={activeReview?.source.title || detail.workingArtifact?.fileName || 'PRD.md'}
                            body={previewText}
                            scrollClassName="min-h-0 flex-1 overflow-auto px-5 py-4"
                            plainPreClassName="m-0 whitespace-pre-wrap break-words text-[13px] leading-6 text-[var(--app-text-secondary)]"
                            previewSource="task-result"
                            format="markdown"
                            mimeType="text/markdown"
                            highlightRange={previewHighlightRange}
                            highlightRequested={Boolean(locatedFinding.locations[locationIndex])}
                            highlightFallbackText={locatedFinding.locations[locationIndex]?.quote || locatedFinding.excerpt}
                        />
                    )}
                </div>
            ) : null}

            {externalEditFinding && detail.lark ? (
                <div className="fixed inset-y-0 right-0 z-[1200] flex w-[min(860px,92vw)] flex-col border-0 border-l border-solid border-[var(--color-line-border-subtle,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] text-[var(--color-text-text-primary,var(--app-text))] shadow-[-8px_0_24px_var(--app-shadow-pop)]">
                    <div className="flex flex-wrap items-center justify-between gap-2 border-0 border-b border-solid border-[var(--color-line-border-subtle,var(--app-border))] px-5 py-[10px]">
                        <div className="font-semibold leading-[1.3]">在飞书中编辑 · {externalEditFinding.id}</div>
                        <div className="flex items-center gap-2">
                            {larkLocateUrl ? (
                                <GateButton type="secondary" size="xs" onClick={() => window.open(larkLocateUrl, '_blank', 'noopener,noreferrer')}>
                                    新标签打开
                                </GateButton>
                            ) : null}
                            <GateButton type="secondary" size="xs" disabled={confirmExternalMutation.isPending} onClick={() => setExternalEditFinding(null)}>
                                取消
                            </GateButton>
                            <GateButton
                                type="primary"
                                size="xs"
                                loading={confirmExternalMutation.isPending}
                                onClick={() => void confirmExternalEdit()}
                            >
                                我已改完，确认
                            </GateButton>
                        </div>
                    </div>
                    {larkEmbeddable ? (
                        <iframe
                            key={`edit-${larkLocateUrl}`}
                            title="飞书 PRD 编辑"
                            src={larkLocateUrl}
                            className="min-h-0 flex-1 border-0"
                            referrerPolicy="no-referrer"
                        />
                    ) : (
                        <div className="flex min-h-0 flex-1 flex-col items-start justify-center gap-3 p-5">
                            <GateAlert type="warning" title="请在飞书中完成编辑">
                                当前文档类型不支持内嵌编辑，请用新标签打开后修改，再点击「我已改完，确认」。
                            </GateAlert>
                        </div>
                    )}
                </div>
            ) : null}

            {appliedPreview ? (
                <div className="fixed inset-y-0 right-0 z-[1200] flex w-[min(680px,72vw)] flex-col border-0 border-l border-solid border-[var(--color-line-border-subtle,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] text-[var(--color-text-text-primary,var(--app-text))] shadow-[-8px_0_24px_var(--app-shadow-pop)]">
                    <div className="flex flex-wrap items-center justify-between gap-2 border-0 border-b border-solid border-[var(--color-line-border-subtle,var(--app-border))] px-5 py-4">
                        <div>
                            <div className="font-semibold">写入后 PRD · {appliedPreview.finding.id}</div>
                            <div className="mt-1 text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">展示本次确认写入后生成的 PRD 版本</div>
                        </div>
                        <div className="flex items-center gap-2">
                            {appliedPreviewChanges.length > 0 ? (
                                <>
                                    <span className="text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{appliedPreviewChangeIndex + 1}/{appliedPreviewChanges.length}</span>
                                    <GateButton
                                        type="secondary"
                                        size="xs"
                                        disabled={appliedPreviewChangeIndex <= 0}
                                        onClick={() => setAppliedPreviewChangeIndex((value) => value - 1)}
                                    >
                                        <IconArrowLeft size={14} stroke={1.5} aria-hidden />
                                    </GateButton>
                                    <GateButton
                                        type="secondary"
                                        size="xs"
                                        disabled={appliedPreviewChangeIndex >= appliedPreviewChanges.length - 1}
                                        onClick={() => setAppliedPreviewChangeIndex((value) => value + 1)}
                                    >
                                        <IconArrowRight size={14} stroke={1.5} aria-hidden />
                                    </GateButton>
                                </>
                            ) : null}
                            <GateButton type="secondary" size="xs" onClick={closeAppliedPreview}>关闭</GateButton>
                        </div>
                    </div>
                    {appliedPreviewLoading ? (
                        <div className="flex min-h-0 flex-1 items-center justify-center gap-2 text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                            <Loading size={16} />正在加载写入后的 PRD…
                        </div>
                    ) : appliedPreviewError ? (
                        <div className="p-5"><GateAlert type="error" title="写入后的 PRD 加载失败">{appliedPreviewError}</GateAlert></div>
                    ) : (
                        <ArtifactPreviewBody
                            fileName={appliedPreviewArtifact?.fileName || activeReview?.source.title || 'PRD.md'}
                            body={appliedPreviewContent}
                            scrollClassName="min-h-0 flex-1 overflow-auto px-5 py-4"
                            plainPreClassName="m-0 whitespace-pre-wrap break-words text-[13px] leading-6 text-[var(--app-text-secondary)]"
                            previewSource="task-result"
                            format="markdown"
                            mimeType="text/markdown"
                            highlightRange={appliedPreviewHighlightRange}
                            highlightRequested={Boolean(appliedPreviewChange)}
                            highlightFallbackText={
                                appliedPreviewChange?.newContent
                                || appliedPreviewChange?.changeSummary
                                || appliedPreviewChange?.expectedTargetText
                            }
                        />
                    )}
                </div>
            ) : null}

            {editingFinding ? (
                <div className="fixed inset-y-0 right-0 z-[1200] flex w-[min(860px,82vw)] flex-col border-0 border-l border-solid border-[var(--color-line-border-subtle,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] text-[var(--color-text-text-primary,var(--app-text))] shadow-[-8px_0_24px_var(--app-shadow-pop)]">
                    <div className="flex flex-wrap items-center justify-between gap-2 border-0 border-b border-solid border-[var(--color-line-border-subtle,var(--app-border))] px-5 py-4">
                        <div>
                            <div className="font-semibold">编辑 PRD · {editingFinding.id}</div>
                            <div className="mt-1 text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">保存后仅将当前问题标记为已处理</div>
                        </div>
                        <div className="flex items-center gap-2">
                            <span className="text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{editorLocationIndex + 1}/{editingFinding.locations.length}</span>
                            <GateButton type="secondary" size="xs" disabled={editorLocationIndex <= 0} onClick={() => setEditorLocationIndex((value) => value - 1)}><IconArrowLeft size={14} stroke={1.5} aria-hidden /></GateButton>
                            <GateButton type="secondary" size="xs" disabled={editorLocationIndex >= editingFinding.locations.length - 1} onClick={() => setEditorLocationIndex((value) => value + 1)}><IconArrowRight size={14} stroke={1.5} aria-hidden /></GateButton>
                            <GateButton type="secondary" size="xs" disabled={saveManualMutation.isPending} onClick={closeEditor}>取消</GateButton>
                            <GateButton
                                type="primary"
                                size="xs"
                                loading={saveManualMutation.isPending}
                                disabled={editorLoading || Boolean(editorLoadError) || editorContent === editorInitialContent}
                                onClick={() => void saveEditor()}
                            >
                                保存
                            </GateButton>
                        </div>
                    </div>
                    {!editorLocationFound && !editorLoading ? (
                        <GateAlert type="warning" title="原定位已失效">
                            未能在当前 PRD 中找到该问题的原位置，你仍可继续编辑并保存。
                        </GateAlert>
                    ) : null}
                    {editorLoading ? (
                        <div className="flex min-h-0 flex-1 items-center justify-center gap-2 text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]"><Loading size={16} />正在加载最新 PRD…</div>
                    ) : editorLoadError ? (
                        <div className="p-5"><GateAlert type="error" title="PRD 加载失败">{editorLoadError}</GateAlert></div>
                    ) : (
                        <div className="min-h-0 flex-1 p-4">
                            <MarkdownPreviewEditor
                                key={`${detail.workingArtifact?.artifactId}-${detail.workingArtifact?.checksum}-${editingFinding.id}`}
                                ref={markdownEditorRef}
                                value={editorInitialContent}
                                onChange={setEditorContent}
                                minHeight={600}
                                className="h-full"
                                locateTargets={editorLocateTargets}
                                activeLocateIndex={editorActiveLocateIndex}
                                visibleLocateIndexes={editorVisibleLocateIndexes}
                                locateRequestKey={`${editingFinding.id}-${detail.workingArtifact?.checksum}`}
                                onLocateResult={handleEditorLocateResult}
                            />
                        </div>
                    )}
                </div>
            ) : null}

            {actionLoading ? (
                <ReviewProcessingOverlay
                    message="AI质量审查中，预计5-15分钟，请稍后"
                    startedAt={detail.status === 'waiting_ai' ? detail.currentAttemptStartedAt : null}
                />
            ) : null}
            <QualityReviewMaterialSelectDialog
                open={materialSelectOpen && needsArtifactSelection}
                candidates={selectionCandidates}
                loading={startMutation.isPending}
                onOpenChange={setMaterialSelectOpen}
                onConfirm={(artifactId) => {
                    void (async () => {
                        try {
                            await startMutation.mutateAsync({ artifactId });
                            setMaterialSelectOpen(false);
                            showNotification({ type: 'success', message: '已提交质量审查' });
                        } catch (error) {
                            showErrorToast(error, '提交质量审查失败');
                        }
                    })();
                }}
            />
        </section>
    );
}
