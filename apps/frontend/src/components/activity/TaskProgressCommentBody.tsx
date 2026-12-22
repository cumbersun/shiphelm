import type { ReactNode } from 'react';
import dayjs from 'dayjs';
import type { ActivityTimelineItem } from '@/api/activityApi';
import { taskProgressResultLabels, taskProgressStatusLabel, taskProgressTone } from '@/utils/taskProgressPresentation';
import { formatAbsoluteTime } from './activityTimelineShared';

export function TaskProgressCommentBody({ item, handlerName, evidenceUnavailable, feedback }: {
    item: Pick<ActivityTimelineItem, 'taskProgress' | 'bugProgress' | 'origin' | 'deletedAt' | 'content'>;
    handlerName?: string;
    evidenceUnavailable?: boolean;
    feedback?: ReactNode;
}) {
    const progress = item.bugProgress ?? item.taskProgress;
    if (!progress || item.deletedAt) return null;
    const tone = taskProgressTone(progress.urgency);
    const source = item.bugProgress ? 'Bug 推进判断' : item.origin?.type === 'task_progress_daily' ? '每日任务检查' : '评论变化判断';
    const evidenceCount = item.taskProgress?.evidenceCommentIds?.length ?? 0;
    const evidence = item.bugProgress ? '缺陷状态、优先级与处理时限' : evidenceUnavailable ? '原依据暂不可查看'
        : evidenceCount ? `任务评论（${evidenceCount}条）`
            : ['BLOCKED', 'POSSIBLE_BLOCKER'].includes(progress.resultType) ? '原依据暂不可查看'
                : ['ARTIFACT_PENDING_RETURN', 'CONFIRM_COMPLETE'].includes(progress.resultType) ? '任务产物与任务状态'
                    : '任务排期与任务状态';
    const evaluatedAt = dayjs(progress.evaluatedAt);
    const params = item.bugProgress?.actionParams;
    const guidance = [
        params?.verifyRelease ? '确认已发布正式环境' : '',
        params?.recordVerifiedVersion ? '记录验证版本' : '',
        params?.reopenOnFailure ? '验证不通过时重新打开' : '',
    ].filter(Boolean).join('；');
    const rows = [
        ['下一步处理人', handlerName || '—'],
        ['待处理动作', [progress.actionText || (item.bugProgress ? '—' : '按计划推进'), guidance].filter(Boolean).join('；')],
        ['判断依据', progress.reasonText || '—'],
        ['引用来源', evidence],
    ];
    return (
        <section className="flex min-w-0 flex-col gap-[8px]" data-testid={item.bugProgress ? 'bug-progress-comment' : 'task-progress-comment'} aria-label={source}>
            <div className="flex items-center gap-[4px] text-[12px] font-medium leading-[18px]" style={{ color: tone.color }} title={`${taskProgressResultLabels[progress.resultType] ?? progress.resultType} · ${source}`}>
                <span aria-hidden className="size-[6px] shrink-0 rounded-full bg-current" />
                <span>{taskProgressStatusLabel(progress, true)}</span>
            </div>
            <dl className="m-0 flex flex-col gap-[8px] text-[12px] leading-[16px]">
                {rows.map(([label, value]) => <div className="flex min-w-0 items-start gap-[8px]" key={label}>
                    <dt className="shrink-0 font-normal text-[var(--color-text-text-secondary)]">{label}</dt>
                    <dd className="m-0 min-w-0 break-words font-medium text-[var(--color-text-text-primary)]">{value}</dd>
                </div>)}
                <div className="flex items-center gap-[8px]" data-task-progress-evaluated-at>
                    <dt className="shrink-0 font-normal text-[var(--color-text-text-secondary)]">判断时间</dt>
                    <dd className="m-0 flex min-w-0 flex-1 flex-wrap items-center gap-x-[12px] gap-y-[4px] font-medium text-[var(--color-text-text-primary)]">
                        <time className="shrink-0" dateTime={progress.evaluatedAt} title={evaluatedAt.isValid() ? formatAbsoluteTime(evaluatedAt.valueOf()) : undefined}>
                            {evaluatedAt.isValid() ? evaluatedAt.format(evaluatedAt.isSame(dayjs(), 'day') ? '今天 HH:mm' : 'YYYY/MM/DD HH:mm') : '—'}
                        </time>
                        {feedback ? <div className="ms-auto font-normal">{feedback}</div> : null}
                    </dd>
                </div>
            </dl>
            {item.taskProgress?.aiPluginStatus === 'FAILED' || (!item.bugProgress && item.content?.raw?.includes('评论分析未完成，本次基于已有信息判断')) ? <p className="m-0 text-[12px] leading-[16px] text-[var(--color-text-text-secondary)]">评论分析未完成，本次基于已有信息判断</p> : null}
        </section>
    );
}
