import { useImperativeHandle, useLayoutEffect, useRef, useState, type Ref } from 'react';
import { Dialog } from '@/ui/Dialog';
import { Button as GateButton, Skeleton as GateSkeleton, Tooltip as GateTooltip } from '@gate/gate-ui';
import { DetailHeaderActions } from '@/ui/DetailHeaderActions';
import type { Requirement, WorkItem } from '@/types/requirementWorkflow';
import { useDocumentTitle } from '@/views/navigation';
import { DetailNumberCopy, copyDetailNumber } from '../DetailNumberCopy';
import { AcceptanceReportWorkspace, type AcceptanceDraftHandle } from '../work-item-execution-v5/AcceptanceReportWorkspace';

export type AcceptanceCloseGuard = (close: () => void) => void;

interface AcceptanceReportViewProps {
    requirement: Requirement;
    workItem: WorkItem | undefined;
    loading?: boolean;
    error?: boolean;
    onRetry?: () => void;
    onBack: () => void;
    onReturnToList?: () => void;
    closeGuardRef?: Ref<AcceptanceCloseGuard>;
    onCopyLink?: () => void;
    fullscreen?: boolean;
    embeddedPreview?: boolean;
    documentView?: boolean;
    onToggleFullscreen?: () => void;
}

function AcceptanceReportBackIcon() {
    return (
        <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden focusable="false">
            <path d="m12 19-7-7 7-7" />
            <path d="M19 12H5" />
        </svg>
    );
}

/**
 * PD 验收的独立详情视图。
 * 它不复用任务执行抽屉：没有任务属性栏、通用任务面板或动态区。
 */
export function AcceptanceReportView({
    requirement,
    workItem,
    loading = false,
    error = false,
    onRetry,
    onBack,
    onReturnToList,
    closeGuardRef,
    onCopyLink,
    fullscreen = false,
    embeddedPreview = false,
    documentView = false,
    onToggleFullscreen,
}: AcceptanceReportViewProps) {
    useDocumentTitle(workItem?.title ? `${workItem.title} · 验收文档` : 'PD验收文档');
    const draft = useRef<AcceptanceDraftHandle>(null);
    const main = useRef<HTMLElement>(null);
    const [pendingClose, setPendingClose] = useState<(() => void) | null>(null);
    const [saving, setSaving] = useState(false);
    useLayoutEffect(() => { if (main.current) main.current.scrollTop = 0; }, [workItem?.id]);
    function requestClose(close: () => void) {
        if (draft.current?.busy || pendingClose) return;
        if (draft.current?.dirty) setPendingClose(() => close);
        else close();
    }
    useImperativeHandle(closeGuardRef, () => requestClose);
    async function saveAndClose() {
        setSaving(true);
        try {
            if (await draft.current?.saveDraft()) pendingClose?.();
        } finally {
            setSaving(false);
            setPendingClose(null);
        }
    }
    return (
        <div className="requirement-detail-surface acceptance-report-view flex min-h-0 min-w-0 flex-1 flex-col bg-[var(--detail-drawer-bg,var(--color-bg-primary))] text-[var(--color-text-text-primary,#202124)]">
            <header data-detail-header="" className="requirement-detail-header flex h-[60px] shrink-0 items-center px-8">
                <div className="flex h-8 min-w-0 flex-1 items-center justify-between gap-3">
                    <div className="flex min-w-0 flex-1 items-center gap-2">
                        <GateTooltip label="返回" position="bottom">
                            <button
                                type="button"
                                aria-label={onReturnToList ? '返回列表' : '返回需求详情'}
                                className="flex h-7 w-7 shrink-0 cursor-pointer items-center justify-center rounded-full border-0 bg-[var(--color-cmpt-button-soft,#f5f6f7)] p-0 text-[var(--color-icon-icon-secondary,#85888e)] transition-colors hover:bg-[var(--color-cmpt-button-soft-active,#dfe0e2)] hover:text-[var(--color-text-text-primary,#070808)]"
                                onClick={() => requestClose(onReturnToList ?? onBack)}
                            >
                                <AcceptanceReportBackIcon />
                            </button>
                        </GateTooltip>
                        <div className="requirement-detail-title detail-header-title truncate rounded px-1 text-[20px] font-semibold leading-8 text-[var(--color-text-text-primary,#202124)]">
                            {onReturnToList ? (
                                <button type="button" className="block max-w-full truncate border-0 bg-transparent p-0 text-left font-[inherit]" onClick={() => requestClose(onBack)}>
                                    {requirement.title || '需求'}
                                </button>
                            ) : requirement.title || '需求'}
                        </div>
                        {requirement.requirementNo ? (
                            <DetailNumberCopy className="requirement-detail-number" value={requirement.requirementNo} label="需求编号" />
                        ) : null}
                    </div>
                    <div className="requirement-detail-toolbar detail-header-toolbar flex shrink-0 items-center">
                        <DetailHeaderActions
                            numberCopy={requirement.requirementNo ? { label: '复制需求编号', onClick: () => copyDetailNumber(requirement.requirementNo!) } : undefined}
                            copy={onCopyLink ? { label: '复制任务链接', onClick: onCopyLink } : undefined}
                            fullscreen={onToggleFullscreen ? { expanded: fullscreen, onToggle: onToggleFullscreen } : undefined}
                            close={{ label: '关闭验收文档', onClick: () => requestClose(onReturnToList ?? onBack) }}
                        />
                    </div>
                </div>
            </header>
            <div className="h-px shrink-0 bg-[var(--color-line-divider-strong)]" aria-hidden />
            <main ref={main} className="min-h-0 flex-1 overflow-y-auto px-5 pb-16 pt-4">
                {loading ? <div className="mx-auto w-full max-w-[1280px]"><GateSkeleton h={256} radius={8} aria-label="正在加载验收任务" /></div> : null}
                {!loading && (error || !workItem) ? (
                    <div className="flex min-h-64 flex-col items-center justify-center gap-3 text-[14px] text-[var(--color-text-text-secondary,#84888c)]">
                        <span>{error ? '验收任务加载失败' : '未找到验收任务'}</span>
                        {onRetry ? <GateButton type="secondary" onClick={onRetry}>重试</GateButton> : null}
                    </div>
                ) : null}
                {!loading && !error && workItem ? <div className="mx-auto w-full max-w-[1280px]"><AcceptanceReportWorkspace requirement={requirement} workItem={workItem} draftRef={draft} embeddedPreview={embeddedPreview} documentView={documentView} onSubmitted={onBack} /></div> : null}
            </main>
            <Dialog open={Boolean(pendingClose)} onOpenChange={(open) => { if (!open && !saving) setPendingClose(null); }}>
                <Dialog.Content type="sm" title={<span className="text-[16px] font-semibold">要保存对验收报告的修改吗？</span>} zIndex={1600}>
                    <Dialog.Footer>
                        <div className="flex w-full flex-wrap items-center justify-end gap-2">
                            <GateButton type="text" size="sm" className="me-auto !h-[36px] !text-[14px]" disabled={saving} onClick={() => { setPendingClose(null); pendingClose?.(); }}>放弃修改</GateButton>
                            <GateButton type="secondary" size="sm" className="!h-[36px] !text-[14px]" disabled={saving} onClick={() => setPendingClose(null)}>继续填写</GateButton>
                            <GateButton type="primary" size="sm" className="!h-[36px] !text-[14px]" loading={saving} onClick={() => void saveAndClose()}>保存草稿并关闭</GateButton>
                        </div>
                    </Dialog.Footer>
                </Dialog.Content>
            </Dialog>
        </div>
    );
}
