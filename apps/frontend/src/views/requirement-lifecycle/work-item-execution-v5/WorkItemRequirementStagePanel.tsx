import { ExecutionSurface } from '@/lib/analytics/executionUsage';
import { trackUsage } from '@/lib/analytics/usage';
import { useContext, useId } from 'react';
import { Button } from '@gate/gate-ui';
import { SectionHeaderTitle } from '@/ui/SectionHeaderTitle';
import { Tooltip } from '@gate/gate-ui';
import { useMulticaBindingQuery, type MulticaTarget } from '@/api/multicaApi';
import multicaLogoUrl from '@/assets/multica-logo.png';
import type { WorkItem } from '@/types/requirementWorkflow';
import { resolveMulticaBindingDisplay } from './workItemRequirementStage';

function MulticaIssueIcon() {
    return (
        <img
            src={multicaLogoUrl}
            alt="Multica"
            width={20}
            height={20}
            className="block size-5 object-contain"
        />
    );
}

function ShowIcon() {
    return (
        <svg width="20" height="20" viewBox="0 0 20 20" fill="none" aria-hidden>
            <path
                d="M2.1 10C3.78 6.83 6.42 5 10 5C13.58 5 16.22 6.83 17.9 10C16.22 13.17 13.58 15 10 15C6.42 15 3.78 13.17 2.1 10Z"
                stroke="currentColor"
                strokeWidth="1.35"
                strokeLinejoin="round"
            />
            <circle cx="10" cy="10" r="2.2" stroke="currentColor" strokeWidth="1.35" />
        </svg>
    );
}

export function WorkItemRequirementStagePanel({ workItem }: { workItem: WorkItem }) {
    return <MulticaBindingPanel target={workItem.id} issueTitle={`[Codrive] ${workItem.title?.trim() || workItem.nodeTitle?.trim() || '未命名任务'} - 需求测试`} />;
}

export function MulticaBindingPanel({ target, issueTitle }: { target: MulticaTarget | string; issueTitle: string }) {
    const surface = useContext(ExecutionSurface);
    const titleId = useId();
    const bindingQuery = useMulticaBindingQuery(target);
    const binding = bindingQuery.data;
    if (bindingQuery.isError && !binding) {
        return <div role="alert" className="flex items-center gap-2 text-[12px] text-[var(--color-text-text-secondary)]">
            Multica 信息加载失败
            <Button type="text" size="sm" onClick={() => void bindingQuery.refetch()}>重试加载 Multica 信息</Button>
        </div>;
    }
    if (!binding || binding.state !== 'bound') return null;
    const display = resolveMulticaBindingDisplay(issueTitle, binding);

    return (
        <section
            className="flex w-full flex-col gap-4"
            data-testid="work-item-requirement-stage"
            aria-labelledby={titleId}
        >
            <div className="flex min-h-8 flex-wrap items-center justify-between gap-2">
                <SectionHeaderTitle title={<span id={titleId}>Multica任务</span>} />
                <div className="flex shrink-0 items-center gap-2">
                    <span className="inline-flex h-6 max-w-[180px] items-center justify-center rounded-full bg-[var(--color-cmpt-button-soft)] px-2 text-[12px] font-medium leading-4 text-[var(--color-text-text-secondary)]">
                        <span className="truncate" title={display.workspaceName}>{display.workspaceName}</span>
                    </span>
                    <span className="inline-flex h-6 max-w-[220px] items-center justify-center rounded-full bg-[var(--color-cmpt-button-soft)] px-2 text-[12px] font-medium leading-4 text-[var(--color-text-text-secondary)]">
                        <span className="truncate" title={display.agentName}>{display.agentName}</span>
                    </span>
                </div>
            </div>

            <div className="mx-[11px] flex h-12 min-w-0 items-center gap-3 rounded-[12px] bg-[var(--color-cmpt-button-soft)] px-3">
                <div className="flex min-w-0 flex-1 items-center gap-2">
                    <span className="inline-flex size-5 shrink-0 items-center justify-center">
                        <MulticaIssueIcon />
                    </span>
                    <span
                        className="max-w-[120px] shrink-0 truncate text-[13px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]"
                        title={display.issueIdentifier}
                    >
                        {display.issueIdentifier}
                    </span>
                    <span
                        className="min-w-0 flex-1 truncate text-[13px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)]"
                        title={display.issueTitle}
                    >
                        {display.issueTitle}
                    </span>
                </div>
                {display.issueURL ? (
                    <Tooltip label={`打开 Multica Issue ${display.issueIdentifier}`}>
                        <a
                            className="inline-flex size-5 shrink-0 items-center justify-center text-[var(--color-icon-icon-secondary,#84888c)] transition-colors hover:text-[var(--color-text-text-primary,#070808)]"
                            aria-label={`打开 Multica Issue ${display.issueIdentifier}`}
                            href={display.issueURL}
                            onClick={() => trackUsage('multica_bound_open', { placement: 'binding_card', surface })}
                            target="_blank"
                            rel="noreferrer"
                        >
                            <ShowIcon />
                        </a>
                    </Tooltip>
                ) : (
                    <span className="inline-flex size-5 shrink-0 items-center justify-center text-[var(--color-icon-icon-tertiary,#a0a3a7)]" aria-hidden>
                        <ShowIcon />
                    </span>
                )}
            </div>
        </section>
    );
}
