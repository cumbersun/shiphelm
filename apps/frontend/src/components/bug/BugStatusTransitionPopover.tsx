import { cloneElement, isValidElement, useMemo, useState, type MouseEvent, type ReactElement } from 'react';
import { Button, Input as GateInput, Select as GateSelect, showNotification } from '@gate/gate-ui';
import { RichTextEditor } from '@/components/RichTextEditor';
import { useBugEnumsQuery, usePatchBugMutation, useUpdateBugStatusMutation, type BugEnumItem, type BugEnumsMap } from '@/api/bugApi';
import { PopupMenu, type PopupMenuContentProps } from '@/ui';
import {
    BUG_RESOLUTION_REASON_LABEL,
    getBugStatusTransitionOptions,
    type BugResolution,
    type BugRetrospective,
    type BugStatus,
} from '@/types/bug';
import {
    BUG_RETROSPECTIVE_RICH_TEXT_MAX_CHARACTERS,
    isRichTextOverLimit,
    richTextCharCountClassName,
    richTextCharacterCount,
} from '@/views/project-space/bugs/retrospective/retrospectiveRichTextLimit';
import {
    clearBugStatusTransitionDraft,
    planBugStatusTransitionSave,
    readBugStatusTransitionDraft,
    rememberBugStatusTransitionDraft,
    requestRetrospectiveRequiredFields,
    retrospectivePlainText,
    shouldRequireResolveDetails,
    shouldShowResolutionPanel,
    shouldShowResolveExtras,
} from './bugStatusTransitionPanel';

export interface BugStatusTransitionTarget {
    id: string;
    title: string;
    bugNo?: string;
    status: BugStatus;
    discoveryPhase?: string;
    note?: string;
    resolution?: BugResolution;
    retrospective?: BugRetrospective | null;
}

export interface BugStatusTransitionPopoverProps {
    bug: BugStatusTransitionTarget;
    children: ReactElement;
    onSuccess?: () => void;
    zIndex?: number;
    onOpen?: () => void;
    onOpenChange?: (open: boolean) => void;
    enums?: BugEnumsMap;
    align?: PopupMenuContentProps['align'];
    side?: PopupMenuContentProps['side'];
}

function StatusTransitionCharCount({ value }: { value: string }) {
    const maxCharacters = BUG_RETROSPECTIVE_RICH_TEXT_MAX_CHARACTERS;
    const overLimit = isRichTextOverLimit(value, maxCharacters);
    return (
        <output aria-live="polite" className={richTextCharCountClassName(overLimit)}>
            {richTextCharacterCount(value)}/{maxCharacters}
        </output>
    );
}

function StatusTransitionFieldLabel({
    required,
    children,
    countValue,
}: {
    required?: boolean;
    children: string;
    countValue: string;
}) {
    return (
        <div className="flex w-full items-center justify-between gap-2">
            <span className="text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">
                {required ? (
                    <span className="text-[var(--color-function-error,var(--app-danger))]">*</span>
                ) : null}
                {required ? ' ' : null}
                {children}
            </span>
            <StatusTransitionCharCount value={countValue} />
        </div>
    );
}

function StatusTransitionRichText({
    value,
    onChange,
    placeholder,
}: {
    value: string;
    onChange: (next: string) => void;
    placeholder: string;
}) {
    return (
        <div className="bug-status-rich-text">
            <RichTextEditor
                value={value}
                onChange={onChange}
                placeholder={placeholder}
                showToolbar={false}
                minHeight={84}
            />
        </div>
    );
}

function toEnumOptions(items?: BugEnumItem[]) {
    return (items ?? []).map((item) => ({ value: item.key, label: item.cnValue || item.key }));
}

export function BugStatusTransitionPopover({
    bug,
    children,
    onSuccess,
    zIndex = 1300,
    onOpen,
    onOpenChange,
    enums,
    align = 'start',
    side = 'bottom',
}: BugStatusTransitionPopoverProps) {
    const { data: enumsData } = useBugEnumsQuery();
    const [open, setOpen] = useState(false);
    const [editorEpoch, setEditorEpoch] = useState(0);
    const [targetStatus, setTargetStatus] = useState<BugStatus | ''>('');
    const [resolutionDraft, setResolutionDraft] = useState({
        reason: 'fixed',
        fixDurationHours: '',
        note: '',
        impactScope: '',
        solution: '',
    });
    const showResolutionPanel = shouldShowResolutionPanel(targetStatus, bug.discoveryPhase);

    const statusOptions = useMemo(
        () => getBugStatusTransitionOptions(bug.status),
        [bug.status],
    );
    const reasonOptions = useMemo(() => {
        const enumOptions = toEnumOptions(enums?.resolveResult ?? enumsData?.resolveResult);
        if (enumOptions.length) return enumOptions;
        return Object.entries(BUG_RESOLUTION_REASON_LABEL).map(([value, label]) => ({ value, label }));
    }, [enums?.resolveResult, enumsData?.resolveResult]);

    const updateStatus = useUpdateBugStatusMutation(bug.id);
    const patchBug = usePatchBugMutation(bug.id);
    const saving = updateStatus.isPending || patchBug.isPending;

    const resetDraft = (nextReason: string) => {
        setResolutionDraft({
            reason: nextReason,
            fixDurationHours: bug.resolution?.fixDurationHours != null
                ? String(bug.resolution.fixDurationHours)
                : '',
            // 缺陷根因与复盘共用 note，线上为纯文本；历史富文本残留先抽成纯文本再展示
            note: retrospectivePlainText(bug.note),
            impactScope: bug.retrospective?.impactScope?.trim() ?? '',
            solution: bug.retrospective?.solution?.trim() ?? '',
        });
    };

    const setPopoverOpen = (next: boolean) => {
        setOpen(next);
        onOpenChange?.(next);
    };

    const stashUnsavedDraft = () => {
        rememberBugStatusTransitionDraft(bug.id, {
            targetStatus,
            draft: resolutionDraft,
        });
    };

    const applyDraftOnOpen = () => {
        const cached = readBugStatusTransitionDraft(bug.id);
        if (cached) {
            setTargetStatus(cached.targetStatus || statusOptions[0]?.value || '');
            setResolutionDraft(cached.draft);
        } else {
            setTargetStatus(statusOptions[0]?.value ?? '');
            resetDraft(reasonOptions[0]?.value ?? bug.resolution?.reason ?? 'fixed');
        }
        setEditorEpoch((epoch) => epoch + 1);
    };

    const handleOpenChange = (next: boolean) => {
        if (saving) return;
        if (next) {
            if (statusOptions.length === 0) {
                showNotification({ type: 'information', message: '当前 Bug 状态暂无可流转目标' });
                return;
            }
            onOpen?.();
            applyDraftOnOpen();
        } else {
            // 误触关闭 / 点遮罩：暂存未流转内容，下次打开同 Bug 可恢复
            stashUnsavedDraft();
        }
        setPopoverOpen(next);
    };

    const requireResolveDetails = shouldRequireResolveDetails(bug.discoveryPhase, resolutionDraft.reason);
    const showResolveExtras = shouldShowResolveExtras(resolutionDraft.reason);
    const resolutionOverLimit = isRichTextOverLimit(resolutionDraft.note, BUG_RETROSPECTIVE_RICH_TEXT_MAX_CHARACTERS)
        || (showResolveExtras && (
            isRichTextOverLimit(resolutionDraft.impactScope, BUG_RETROSPECTIVE_RICH_TEXT_MAX_CHARACTERS)
            || isRichTextOverLimit(resolutionDraft.solution, BUG_RETROSPECTIVE_RICH_TEXT_MAX_CHARACTERS)
        ));

    const saveStatus = async () => {
        if (resolutionOverLimit) return;
        const plan = planBugStatusTransitionSave(
            targetStatus,
            bug.discoveryPhase,
            resolutionDraft,
            bug.retrospective,
            bug.resolution?.reason,
        );
        if (!plan.ok) {
            if (plan.missingRetrospectiveFields?.length) {
                requestRetrospectiveRequiredFields(plan.missingRetrospectiveFields);
                stashUnsavedDraft();
                setPopoverOpen(false);
            }
            showNotification({ type: 'warning', message: plan.message });
            return;
        }
        try {
            if (plan.patch) {
                await patchBug.mutateAsync(plan.patch);
            }
            await updateStatus.mutateAsync({
                status: plan.status,
                ...(plan.resolution ? { resolution: plan.resolution } : {}),
                ...(plan.note ? { note: plan.note } : {}),
            });
            showNotification({ type: 'success', message: 'Bug状态已更新' });
            clearBugStatusTransitionDraft(bug.id);
            setPopoverOpen(false);
            onSuccess?.();
        } catch (error) {
            showNotification({
                type: 'error',
                // 后端业务规则错误带固定前缀（业务线缺失、复盘未填等），去掉后只留给用户看的那句
                message: error instanceof Error
                    ? error.message.replace(/^agent business rule blocked:\s*/, '')
                    : '状态更新失败',
            });
        }
    };

    const trigger = isValidElement<{ onClick?: (event: MouseEvent<HTMLElement>) => void }>(children)
        ? cloneElement(children, {
            onClick: (event: MouseEvent<HTMLElement>) => {
                children.props.onClick?.(event);
                if (event.defaultPrevented) return;
                event.stopPropagation();
            },
        })
        : children;

    const panel = (
        <div
            className="flex w-[360px] max-w-[calc(100vw-32px)] flex-col overflow-hidden rounded-[8px]"
            style={{ maxHeight: 'min(600px, calc(100dvh - 32px), var(--radix-popover-content-available-height, calc(100dvh - 32px)))' }}
        >
            <div role="region" aria-label="状态流转表单" className={`min-h-0 flex-1 overflow-x-hidden overflow-y-auto overscroll-contain px-4 pt-5 ${showResolutionPanel ? 'flex flex-col gap-4' : ''}`}>
                <div className="flex flex-col gap-2">
                    <div className="text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">
                        状态变更为
                    </div>
                    <div className="flex flex-wrap gap-3">
                        {statusOptions.map((option) => {
                            const selected = targetStatus === option.value;
                            return (
                                <button
                                    key={option.value}
                                    type="button"
                                    className={`flex h-8 items-center justify-center rounded-[6px] border border-solid bg-[var(--color-cmpt-input,#f5f6f7)] px-3 text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)] transition-colors ${
                                        selected
                                            ? 'border-[var(--color-text-text-primary,#070808)]'
                                            : 'border-transparent hover:border-[var(--color-line-border-strong,var(--app-border))]'
                                    }`}
                                    onClick={() => {
                                        setTargetStatus(option.value);
                                        if (option.value !== 'resolved') return;
                                        setResolutionDraft((prev) => ({
                                            ...prev,
                                            reason: prev.reason || (reasonOptions[0]?.value ?? 'fixed'),
                                        }));
                                    }}
                                >
                                    {option.label}
                                </button>
                            );
                        })}
                    </div>
                </div>
                {showResolutionPanel ? (
                    <div className="flex flex-col gap-4">
                        <label className="flex flex-col gap-1">
                            <span className="text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">
                                <span className="text-[var(--color-function-error,var(--app-danger))]">*</span> 解决结果
                            </span>
                            <GateSelect
                                size="sm"
                                h={32}
                                data={reasonOptions.map((option) => ({
                                    value: option.value,
                                    label: option.label,
                                }))}
                                value={resolutionDraft.reason || null}
                                placeholder="请选择"
                                allowDeselect={false}
                                defaultArrowType="line"
                                popoverWidth="target"
                                dropdownPosition="bottom-start"
                                withinPortal
                                zIndex={zIndex + 100}
                                className="w-full"
                                classNames={{
                                    input: '!h-8 !border-0 !bg-[var(--color-cmpt-input,#f5f6f7)] !px-2 !text-[14px] !font-medium',
                                    option: '!text-[13px] !font-normal',
                                }}
                                onChange={(value: string | null) => {
                                    if (value) setResolutionDraft((prev) => ({ ...prev, reason: value }));
                                }}
                            />
                        </label>
                        <label className="flex flex-col gap-1">
                            <span className="text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">修复时长(h)</span>
                            <GateInput
                                size="sm"
                                h={32}
                                value={resolutionDraft.fixDurationHours}
                                placeholder="如4.5"
                                className="w-full"
                                classNames={{
                                    input: '!h-8 !border-0 !bg-[var(--color-cmpt-input,#f5f6f7)] !px-2 !text-[14px] !font-medium',
                                }}
                                onChange={(event) => {
                                    const fixDurationHours = event.currentTarget.value;
                                    setResolutionDraft((prev) => ({
                                        ...prev,
                                        fixDurationHours,
                                    }));
                                }}
                            />
                        </label>
                        <label className="flex flex-col gap-1">
                            <StatusTransitionFieldLabel required={requireResolveDetails} countValue={resolutionDraft.note}>
                                缺陷根因
                            </StatusTransitionFieldLabel>
                            <textarea
                                value={resolutionDraft.note}
                                placeholder="请描述问题引发的具体接口、代码块，或其他说明描述"
                                className="box-border min-h-[84px] w-full resize-y rounded-[8px] border-0 bg-[var(--color-cmpt-input,#f5f6f7)] px-3 py-3 text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)] outline-none placeholder:font-normal placeholder:text-[var(--color-text-text-secondary,#84888c)]"
                                onChange={(event) => {
                                    const note = event.currentTarget.value;
                                    setResolutionDraft((prev) => ({ ...prev, note }));
                                }}
                            />
                        </label>
                        {showResolveExtras ? (
                            <>
                                <label className="flex flex-col gap-1">
                                    <StatusTransitionFieldLabel required={requireResolveDetails} countValue={resolutionDraft.impactScope}>
                                        影响范围
                                    </StatusTransitionFieldLabel>
                                    <StatusTransitionRichText
                                        key={`impact-${editorEpoch}`}
                                        value={resolutionDraft.impactScope}
                                        onChange={(impactScope) => setResolutionDraft((prev) => ({ ...prev, impactScope }))}
                                        placeholder="请描述问题的影响范围"
                                    />
                                </label>
                                <label className="flex flex-col gap-1">
                                    <StatusTransitionFieldLabel required={requireResolveDetails} countValue={resolutionDraft.solution}>
                                        解决过程&方案
                                    </StatusTransitionFieldLabel>
                                    <StatusTransitionRichText
                                        key={`solution-${editorEpoch}`}
                                        value={resolutionDraft.solution}
                                        onChange={(solution) => setResolutionDraft((prev) => ({ ...prev, solution }))}
                                        placeholder="请描述问题的解决过程或方案"
                                    />
                                </label>
                            </>
                        ) : null}
                    </div>
                ) : null}
            </div>
            <div className="flex h-16 shrink-0 items-center justify-end gap-3 bg-[var(--color-layer-1,#fff)] px-4 pb-5 pt-4">
                <Button
                    type="secondary"
                    size="xs"
                    h={28}
                    px={12}
                    radius={99}
                    disabled={saving}
                    onClick={() => {
                        stashUnsavedDraft();
                        setPopoverOpen(false);
                    }}
                >
                    取消
                </Button>
                <Button
                    type="primary"
                    size="xs"
                    h={28}
                    px={12}
                    radius={99}
                    loading={saving}
                    disabled={!targetStatus || resolutionOverLimit}
                    onClick={() => void saveStatus()}
                >
                    流转
                </Button>
            </div>
        </div>
    );

    return (
        <PopupMenu open={open} onOpenChange={handleOpenChange}>
            <PopupMenu.Trigger>{trigger}</PopupMenu.Trigger>
            <PopupMenu.Content
                size="sm"
                align={align}
                side={side}
                menu={[]}
                popupRender={() => panel}
                classNames={{
                    content: 'min-w-0 rounded-[8px] border border-solid border-[var(--color-line-divider-strong,#f2f3f4)] bg-[var(--color-layer-1,#fff)] p-0 shadow-[0_4px_14px_rgba(0,0,0,0.08)]',
                }}
                styles={{ content: { zIndex } }}
            />
        </PopupMenu>
    );
}
