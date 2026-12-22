import { Fragment, type CSSProperties, type ReactNode } from 'react';
import { Link } from 'react-router-dom';
import { Avatar, Tooltip, showNotification } from '@gate/gate-ui';
import type { ActivityDisplaySnapshot, ActivityEventDetail, ActivityFieldChange, ActivityTimelineItem } from '@/api/activityApi';
import { isAgentMarkdownExternalHref, resolveAgentMarkdownInternalHref } from '@/views/codrive-agent/navigation/resolveAgentMarkdownLink';
import iconCalendar from '@/assets/activity/icon-calendar.svg';
import iconIteration from '@/assets/activity/icon-iteration.svg';
import iconLost from '@/assets/activity/icon-lost.svg';
import iconPhone from '@/assets/activity/icon-phone.svg';
import iconRules from '@/assets/activity/icon-rules.svg';
import iconShow from '@/assets/activity/icon-show.svg';
import iconSubtract from '@/assets/activity/icon-subtract.svg';
import iconSuccess from '@/assets/activity/icon-success.svg';
import { formatAbsoluteTime, formatSystemEventTime } from './activityTimelineShared';
import { ActivityInlineAttachmentIcon } from './activityInlineIcons';
import { resolveActivityRelationTarget } from './activityRelationLink';

export const SYSTEM_EVENT_CHIP_TEXT = 'activity-event__value text-[12px] font-normal leading-[22px] text-[var(--activity-text,var(--color-text-text-primary))]';
export const SYSTEM_EVENT_VERB_TEXT = 'activity-event__verb text-[12px] font-normal leading-[22px] text-[var(--activity-secondary,var(--color-text-text-secondary))]';

const EVENT_ICON_ASSETS: Record<string, { src: string; inset: string }> = {
    rules: { src: iconRules, inset: '10.83% 17.08%' },
    success: { src: iconSuccess, inset: '26.72% 6.78% 17.06% 6.25%' },
    subtract: { src: iconSubtract, inset: '46.25% 12.5%' },
    show: { src: iconShow, inset: '14.05% 1.93%' },
    phone: { src: iconPhone, inset: '8.75% 19.17%' },
    lost: { src: iconLost, inset: '8.33%' },
    calendar: { src: iconCalendar, inset: '10.51% 12.92% 12.91% 12.92%' },
    iteration: { src: iconIteration, inset: '0' },
};

export function fallbackSystemEventSummary(item: ActivityTimelineItem) {
    const summary = item.summary?.trim() ?? '';
    const actorName = (item.actor ?? item.author)?.name?.trim();
    if (actorName && summary.startsWith(actorName)) {
        return summary.slice(actorName.length).trim();
    }
    return summary;
}

function hasRootCauseOldValue(change?: ActivityFieldChange) {
    if (!change) return false;
    if (change.oldDisplay) return true;
    if (typeof change.oldValue === 'string') return change.oldValue.trim().length > 0;
    return change.oldValue != null;
}

function rootCauseDisplayText(value?: ActivityDisplaySnapshot | null) {
    const display = value?.display?.trim();
    if (display) return display;
    if (typeof value?.raw === 'string') return value.raw.trim();
    return '';
}

const ACTIVITY_MARKDOWN_LINK = /\[([^\]\n]+)\]\(\s*<?([^)\s>]+)>?(?:\s+(?:"[^"]*"|'[^']*'))?\s*\)/g;
const ACTIVITY_INLINE_LINK_CLASS = 'text-[var(--color-link-default,var(--app-accent))] underline';

function ActivityInlineMarkdownLink({ href, children }: { href: string; children: string }) {
    const internalHref = resolveAgentMarkdownInternalHref(href);
    if (internalHref) {
        return <Link className={ACTIVITY_INLINE_LINK_CLASS} to={internalHref}>{children}</Link>;
    }
    if (!isAgentMarkdownExternalHref(href)) {
        return <span>{children}</span>;
    }
    return (
        <a className={ACTIVITY_INLINE_LINK_CLASS} href={href} rel="noreferrer noopener" target="_blank">
            {children}
        </a>
    );
}

function ActivityInlineMarkdownText({ text }: { text: string }) {
    const nodes: ReactNode[] = [];
    const pattern = new RegExp(ACTIVITY_MARKDOWN_LINK.source, 'g');
    let lastIndex = 0;
    let match = pattern.exec(text);
    while (match) {
        if (match.index > lastIndex) {
            nodes.push(text.slice(lastIndex, match.index));
        }
        nodes.push(
            <ActivityInlineMarkdownLink key={`${match.index}-${match[2]}`} href={match[2]}>
                {match[1]}
            </ActivityInlineMarkdownLink>,
        );
        lastIndex = match.index + match[0].length;
        match = pattern.exec(text);
    }
    if (lastIndex < text.length) {
        nodes.push(text.slice(lastIndex));
    }
    if (nodes.length === 0) return null;
    return <>{nodes}</>;
}

type ActivityIterationProgressState = 'upcoming' | 'current' | 'passed' | 'none';

const ACTIVITY_ITERATION_TRACK_COLOR = 'var(--color-icon-icon-secondary, #84888c)';
const ACTIVITY_ITERATION_PROGRESS_COLOR = 'var(--color-text-text-brand, #0068ff)';

const ACTIVITY_ITERATION_TRACK_PATH = 'M16.8333 9.99935C16.8332 6.22555 13.7737 3.16667 9.99984 3.16667C6.22615 3.16684 3.16733 6.22566 3.16715 9.99935C3.16715 13.7732 6.22604 16.8327 9.99984 16.8328C13.7738 16.8328 16.8333 13.7733 16.8333 9.99935ZM18.3332 9.99935C18.3332 14.6017 14.6022 18.3327 9.99984 18.3327C5.39761 18.3325 1.6665 14.6016 1.6665 9.99935C1.66668 5.39723 5.39772 1.66619 9.99984 1.66602C14.6021 1.66602 18.333 5.39713 18.3332 9.99935Z';
const ACTIVITY_ITERATION_CURRENT_ARC_PATH = 'M8.76821 1.75798C10.288 1.53087 11.841 1.72812 13.2555 2.32845C14.6702 2.92895 15.8917 3.90931 16.7842 5.16048C17.6766 6.41163 18.2053 7.88523 18.3125 9.41829C18.3414 9.8315 18.0299 10.1902 17.6167 10.2191C17.2037 10.2478 16.8457 9.93623 16.8167 9.52328C16.7288 8.26613 16.2945 7.05721 15.5626 6.03125C14.8309 5.00544 13.8295 4.20183 12.6696 3.70947C11.5096 3.21714 10.2359 3.05528 8.98957 3.24154C7.74329 3.42784 6.57273 3.95498 5.60741 4.76497C5.2901 5.03123 4.81734 4.98951 4.55109 4.6722C4.28495 4.35492 4.32585 3.88212 4.64305 3.61589C5.82035 2.62802 7.24824 1.98514 8.76821 1.75798Z';
const ACTIVITY_ITERATION_PASSED_RING_PATH = 'M16.8333 9.9974C16.8332 6.2236 13.7737 3.16471 9.99984 3.16471C6.22615 3.16489 3.16733 6.22371 3.16715 9.9974C3.16715 13.7712 6.22604 16.8307 9.99984 16.8309C13.7738 16.8309 16.8333 13.7713 16.8333 9.9974ZM18.3332 9.9974C18.3332 14.5998 14.6022 18.3307 9.99984 18.3307C5.39761 18.3306 1.6665 14.5997 1.6665 9.9974C1.66668 5.39528 5.39772 1.66424 9.99984 1.66406C14.6021 1.66406 18.333 5.39517 18.3332 9.9974Z';
const ACTIVITY_ITERATION_PASSED_ARC_PATH = 'M8.76821 1.75602C10.288 1.52891 11.841 1.72617 13.2555 2.3265C14.6702 2.92699 15.8917 3.90735 16.7842 5.15853C17.6766 6.40967 18.2053 7.88328 18.3125 9.41634C18.3414 9.82955 18.0299 10.1882 17.6167 10.2171C17.2037 10.2458 16.8457 9.93428 16.8167 9.52132C16.7288 8.26417 16.2945 7.05526 15.5626 6.0293C14.8309 5.00349 13.8295 4.19987 12.6696 3.70752C11.5096 3.21519 10.2359 3.05332 8.98957 3.23958C7.74329 3.42589 6.57273 3.95302 5.60741 4.76302C5.2901 5.02927 4.81734 4.98755 4.55109 4.67025C4.28495 4.35297 4.32585 3.88017 4.64305 3.61393C5.82035 2.62606 7.24824 1.98318 8.76821 1.75602Z';

function parseActivityIterationDay(value?: string) {
    const text = value?.trim();
    if (!text) return null;
    const matched = text.match(/^(\d{4})-(\d{2})-(\d{2})/);
    if (matched) {
        const [, year, month, day] = matched;
        return Date.UTC(Number(year), Number(month) - 1, Number(day));
    }
    const parsed = new Date(text);
    if (Number.isNaN(parsed.getTime())) return null;
    return Date.UTC(parsed.getFullYear(), parsed.getMonth(), parsed.getDate());
}

function getActivityTodayUTC() {
    const now = new Date();
    return Date.UTC(now.getFullYear(), now.getMonth(), now.getDate());
}

function resolveActivityIterationState(value: ActivityDisplaySnapshot): ActivityIterationProgressState {
    const start = parseActivityIterationDay(value.startAt);
    const end = parseActivityIterationDay(value.endAt);
    if (start == null || end == null || end < start) return 'none';
    const today = getActivityTodayUTC();
    if (today < start) return 'upcoming';
    if (today > end) return 'passed';
    return 'current';
}

export function systemEventTokenColor(token?: string) {
    if (!token) return 'var(--color-text-text-tertiary,var(--app-text-muted))';
    return `var(${token})`;
}

export function SystemEventIcon({ name }: { name?: string }) {
    if (!name) return null;
    const asset = EVENT_ICON_ASSETS[name];
    if (!asset) return null;
    const insetStyle: CSSProperties = { inset: asset.inset };
    return (
        <span aria-hidden className="relative size-3.5 shrink-0 overflow-clip" data-event-icon={name}>
            <span className="absolute" style={insetStyle}>
                <span
                    className="block size-full bg-[var(--color-text-text-primary,#070808)]"
                    style={{
                        maskImage: `url("${asset.src}")`,
                        WebkitMaskImage: `url("${asset.src}")`,
                        maskRepeat: 'no-repeat',
                        WebkitMaskRepeat: 'no-repeat',
                        maskSize: '100% 100%',
                        WebkitMaskSize: '100% 100%',
                    }}
                />
            </span>
        </span>
    );
}

function ActivityIterationProgressIcon({ value }: { value: ActivityDisplaySnapshot }) {
    const state = resolveActivityIterationState(value);
    if (state === 'none') {
        return <SystemEventIcon name={value.icon || 'iteration'} />;
    }
    if (state === 'passed') {
        return (
            <svg
                aria-hidden
                className="size-3.5 shrink-0"
                data-activity-iteration-progress-icon="true"
                data-iteration-state={state}
                fill="none"
                viewBox="0 0 20 20"
                xmlns="http://www.w3.org/2000/svg"
            >
                <path d={ACTIVITY_ITERATION_PASSED_RING_PATH} fill={ACTIVITY_ITERATION_PROGRESS_COLOR} />
                <path d={ACTIVITY_ITERATION_PASSED_ARC_PATH} fill={ACTIVITY_ITERATION_PROGRESS_COLOR} />
            </svg>
        );
    }
    return (
        <svg
            aria-hidden
            className="size-3.5 shrink-0"
            data-activity-iteration-progress-icon="true"
            data-iteration-state={state}
            fill="none"
            viewBox="0 0 20 20"
            xmlns="http://www.w3.org/2000/svg"
        >
            <g opacity="0.1">
                <path d={ACTIVITY_ITERATION_TRACK_PATH} fill={ACTIVITY_ITERATION_TRACK_COLOR} />
            </g>
            {state === 'current' ? <path d={ACTIVITY_ITERATION_CURRENT_ARC_PATH} fill={ACTIVITY_ITERATION_PROGRESS_COLOR} /> : null}
        </svg>
    );
}


export function SystemEventValueChip({
    value,
    resolveDisplay,
}: {
    value?: ActivityDisplaySnapshot | null;
    resolveDisplay?: (value: ActivityDisplaySnapshot) => string;
}) {
    if (!value?.display) return null;
    const display = resolveDisplay?.(value) ?? value.display;
    if (value.type === 'user') {
        const users = value.users?.length ? value.users : value.user ? [value.user] : [];
        if (users.length > 0) {
            return (
                <span className={`inline-flex flex-wrap items-center gap-2 ${SYSTEM_EVENT_CHIP_TEXT}`}>
                    {users.map((user, index) => (
                        <span key={user.id || `${user.name}-${index}`} className="inline-flex min-w-0 items-center gap-1">
                            <Avatar autoContrast name={user.name || display} rounded size={16} src={user.avatarUrl} />
                            <span>{user.name || display}</span>
                        </span>
                    ))}
                </span>
            );
        }
        return (
            <span className={`inline-flex items-center gap-1 ${SYSTEM_EVENT_CHIP_TEXT}`}>
                <Avatar autoContrast name={display} rounded size={16} />
                <span>{display}</span>
            </span>
        );
    }
    if (value.type === 'status' || value.type === 'priority') {
        return (
            <span className={`inline-flex items-center gap-1 ${SYSTEM_EVENT_CHIP_TEXT} ${value.type === 'status' ? 'activity-event__status' : 'activity-event__priority'}`} style={{ '--activity-status-color': systemEventTokenColor(value.colorToken) } as CSSProperties}>
                <span aria-hidden className="size-1.5 shrink-0 rounded-full" data-color-token={value.colorToken} style={{ background: systemEventTokenColor(value.colorToken) }} />
                <span>{display}</span>
            </span>
        );
    }
    if (value.type === 'date' || value.type === 'date_range' || value.type === 'iteration') {
        const icon = value.type === 'iteration'
            ? <ActivityIterationProgressIcon value={value} />
            : <SystemEventIcon name={value.icon || 'calendar'} />;
        return (
            <span className={`inline-flex items-center gap-1 ${SYSTEM_EVENT_CHIP_TEXT}`}>
                {icon}
                <span>{display}</span>
            </span>
        );
    }
    const icon = value.icon || (value.type === 'relation' ? 'rules' : undefined);
    if (icon && EVENT_ICON_ASSETS[icon]) {
        return (
            <span className={`inline-flex max-w-full items-center gap-1 ${SYSTEM_EVENT_CHIP_TEXT}`}>
                <SystemEventIcon name={icon} />
                <span className="truncate"><ActivityInlineMarkdownText text={display} /></span>
            </span>
        );
    }
    return <span className={SYSTEM_EVENT_CHIP_TEXT}><ActivityInlineMarkdownText text={display} /></span>;
}

export function ActivitySystemEventRow({
    item,
    renderChip,
    dataNodeId,
    renderAction,
}: {
    item: ActivityTimelineItem;
    renderChip: (value?: ActivityDisplaySnapshot | null) => ReactNode;
    dataNodeId?: string;
    renderAction?: (verb: string) => ReactNode;
}) {
    const actor = item.actor ?? item.author;
    const detail = item.detail as ActivityEventDetail | undefined;
    const target = item.detailTarget ?? detail?.detailTarget;
    const schedulingCompleted = item.eventType === 'requirement_scheduling_completed'
        || (item.eventType === 'requirement_node_completed' && actor?.type === 'system'
            && typeof target === 'object' && target !== null && 'nodeTitle' in target && target.nodeTitle === '评估排期');
    const change = detail?.changes?.[0];
    const statusSnapshot = (snapshot: ActivityDisplaySnapshot | undefined, raw: unknown): ActivityDisplaySnapshot | undefined =>
        schedulingCompleted && !snapshot?.display && typeof raw === 'string' && raw.trim()
            ? { type: 'text', display: raw.trim() }
            : snapshot;
    const oldDisplay = statusSnapshot(change?.oldDisplay, change?.oldValue);
    const newDisplay = statusSnapshot(change?.newDisplay, change?.newValue);
    const sentence = schedulingCompleted && detail?.sentence?.template === 'from_to' && (!oldDisplay?.display || !newDisplay?.display)
        ? { template: 'action', verb: '自动完成了「评估排期」', connector: undefined }
        : detail?.sentence;
    const newDisplays = (detail?.changes ?? []).map((item) => item.newDisplay).filter(Boolean);
    const rootCauseChange = item.objectType === 'bug' && item.eventType === 'bug_status_changed'
        ? detail?.changes?.find((change) => change.field === 'root_cause')
        : undefined;
    const relationTarget = resolveActivityRelationTarget(item);
    const isTaskScheduleEvent = item.eventType?.startsWith('requirement_task_schedule_') === true;
    const taskNameSnapshot = relationTarget?.objectName
        ?? (detail?.changes ?? []).map((entry) => [entry.oldDisplay, entry.newDisplay]).flat().find((value) => value?.type === 'relation')?.display;
    const renderTaskName = (): ReactNode => {
        if (!taskNameSnapshot) return null;
        if (relationTarget?.deleted) {
            return (
                <button
                    type="button"
                    className="inline-flex max-w-full cursor-pointer items-center border-0 bg-transparent p-0 text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]"
                    data-activity-relation-deleted="true"
                    onClick={() => showNotification({ type: 'warning', message: '任务已被删除，请查看其他任务' })}
                >
                    <span className="truncate">{taskNameSnapshot}</span>
                </button>
            );
        }
        if (isTaskScheduleEvent && relationTarget?.objectType === 'task' && relationTarget.taskKind === 'operation') {
            return (
                <button
                    type="button"
                    className="inline-flex max-w-full cursor-pointer items-center border-0 bg-transparent p-0 text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]"
                    data-activity-relation-unavailable="operation-task"
                    onClick={() => showNotification({ type: 'warning', message: '此任务无详情，无法跳转' })}
                >
                    <span className="truncate">{taskNameSnapshot}</span>
                </button>
            );
        }
        if (!relationTarget?.href) return <span className="truncate">{taskNameSnapshot}</span>;
        return (
            <a
                href={relationTarget.href}
                target="_blank"
                rel="noopener noreferrer"
                className="inline-flex max-w-full cursor-pointer items-center text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))] no-underline hover:text-[var(--color-link-default,var(--app-accent))]"
                data-activity-relation-link="true"
            >
                <ActivityInlineAttachmentIcon className="mr-1 size-3.5 shrink-0" />
                <span className="truncate">{taskNameSnapshot}</span>
            </a>
        );
    };
    const renderChipLinked = (value?: ActivityDisplaySnapshot | null): ReactNode => {
        const relationTarget = resolveActivityRelationTarget(item, value);
        if (!relationTarget || !value?.display) return renderChip(value);
        // Schedule event relation target belongs to the task name; dates remain non-link chips.
        if (isTaskScheduleEvent) return renderChip(value);
        if (value.type !== 'relation') return renderChip(value);
        if (relationTarget.deleted) return renderTaskName();
        if (!relationTarget.href) return renderChip(value);
        return (
            <a href={relationTarget.href} target="_blank" rel="noopener noreferrer" className="inline-flex max-w-full cursor-pointer items-center text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))] no-underline hover:text-[var(--color-link-default,var(--app-accent))]" data-activity-relation-link="true">
                <ActivityInlineAttachmentIcon className="mr-1 size-3.5 shrink-0" />
                <span className="truncate">{value.display}</span>
            </a>
        );
    };

    const renderScheduleVerb = (verb: string): ReactNode => {
        if (!isTaskScheduleEvent || !relationTarget?.objectName) return <span className={SYSTEM_EVENT_VERB_TEXT}>{verb}</span>;
        const marker = '任务';
        const index = verb.indexOf(marker);
        if (index < 0) return <span className={SYSTEM_EVENT_VERB_TEXT}>{verb}</span>;
        return (
            <>
                <span className={SYSTEM_EVENT_VERB_TEXT}>{verb.slice(0, index + marker.length)}「</span>
                {renderTaskName()}
                <span className={SYSTEM_EVENT_VERB_TEXT}>」{verb.slice(index + marker.length)}</span>
            </>
        );
    };
    const renderSentenceVerb = (verb: string): ReactNode => (
        isTaskScheduleEvent
            ? renderScheduleVerb(verb)
            : <span className={SYSTEM_EVENT_VERB_TEXT}><ActivityInlineMarkdownText text={verb} /></span>
    );

    const fragments: Array<{ key: string; node: ReactNode }> = [];

    if (sentence?.template === 'action') {
        fragments.push({ key: 'verb', node: <span className={SYSTEM_EVENT_VERB_TEXT}>{renderAction ? renderAction(sentence.verb) : <ActivityInlineMarkdownText text={sentence.verb} />}</span> });
    } else if (sentence?.template === 'set') {
        fragments.push({ key: 'verb', node: renderSentenceVerb(sentence.verb) });
        fragments.push({ key: 'new', node: renderChipLinked(change?.newDisplay) });
    } else if (sentence?.template === 'clear') {
        fragments.push({ key: 'verb', node: renderSentenceVerb(sentence.verb) });
        if (change?.oldDisplay) {
            fragments.push({ key: 'old', node: renderChipLinked(change.oldDisplay) });
        }
    } else if (sentence?.template === 'append') {
        fragments.push({ key: 'verb', node: <span className={SYSTEM_EVENT_VERB_TEXT}><ActivityInlineMarkdownText text={sentence.verb} /></span> });
        if (newDisplays.length > 1) {
            fragments.push({
                key: 'new',
                node: (
                    <span className="inline-flex flex-wrap items-center gap-2">
                        {newDisplays.map((value, index) => (
                            <Fragment key={`${value?.display ?? 'user'}-${index}`}>
                                {renderChipLinked(value)}
                            </Fragment>
                        ))}
                    </span>
                ),
            });
        } else {
            fragments.push({ key: 'new', node: renderChipLinked(change?.newDisplay) });
        }
        if (sentence.connector) {
            fragments.push({ key: 'connector', node: <span className={SYSTEM_EVENT_VERB_TEXT}>{sentence.connector}</span> });
        }
    } else if (sentence?.template === 'from_to' || sentence?.template === 'range') {
        fragments.push({ key: 'verb', node: renderSentenceVerb(sentence.verb) });
        fragments.push({ key: 'old', node: renderChipLinked(oldDisplay) });
        if (sentence.connector) {
            fragments.push({ key: 'connector', node: <span className={SYSTEM_EVENT_VERB_TEXT}>{sentence.connector}</span> });
        }
        fragments.push({ key: 'new', node: renderChipLinked(newDisplay) });
        if (rootCauseChange?.newDisplay) {
            if (hasRootCauseOldValue(rootCauseChange)) {
                fragments.push({
                    key: 'root-cause-from-label',
                    node: <span className={SYSTEM_EVENT_VERB_TEXT}>，缺陷根因从</span>,
                });
                fragments.push({
                    key: 'root-cause-old',
                    node: <span className={SYSTEM_EVENT_CHIP_TEXT}><ActivityInlineMarkdownText text={rootCauseDisplayText(rootCauseChange.oldDisplay)} /></span>,
                });
                fragments.push({
                    key: 'root-cause-to-label',
                    node: <span className={SYSTEM_EVENT_VERB_TEXT}>调整为</span>,
                });
            } else {
                fragments.push({
                    key: 'root-cause-label',
                    node: <span className={SYSTEM_EVENT_VERB_TEXT}>，缺陷根因:</span>,
                });
            }
            fragments.push({ key: 'root-cause', node: <span className={SYSTEM_EVENT_CHIP_TEXT}><ActivityInlineMarkdownText text={rootCauseDisplayText(rootCauseChange.newDisplay)} /></span> });
        }
    } else {
        const summary = fallbackSystemEventSummary(item);
        if (summary) {
            fragments.push({ key: 'summary', node: <span className={SYSTEM_EVENT_VERB_TEXT}>{summary}</span> });
        }
    }

    if (item.reason) {
        const reasonNode = (
            <Tooltip label={item.reason} zIndex={1100} withinPortal>
                <span className="min-w-0 max-w-[207px] truncate text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-primary,#070808)]">{item.reason}</span>
            </Tooltip>
        );
        const isRequirementRollback = item.eventType === 'requirement_node_reopened';
        if (isRequirementRollback) {
            const newIndex = fragments.findIndex((fragment) => fragment.key === 'new');
            if (newIndex >= 0) {
                const newFragment = fragments[newIndex];
                fragments[newIndex] = {
                    key: 'new-with-reason',
                    node: (
                        <span className="inline-flex min-w-0 flex-wrap items-center">
                            {newFragment.node}
                            <span className={SYSTEM_EVENT_VERB_TEXT}>，回滚原因是</span>
                            {reasonNode}
                        </span>
                    ),
                };
            } else {
                fragments.push({
                    key: 'reason-prefix',
                    node: <span className={SYSTEM_EVENT_VERB_TEXT}>，回滚原因是</span>,
                });
                fragments.push({ key: 'reason', node: reasonNode });
            }
        } else if (schedulingCompleted) {
            fragments.push({
                key: 'reason',
                node: <span className="inline-flex min-w-0 items-center"><span>，原因是</span>{reasonNode}。</span>,
            });
        } else {
            fragments.push({ key: 'reason', node: reasonNode });
        }
    }

    const occurredAt = item.occurredAt || item.createdAt;

    return (
        <div className="activity-event__row" data-node-id={dataNodeId}>
            <div className={`activity-event__description${item.eventType?.startsWith('product_acceptance.') ? ' activity-event__description--acceptance' : ''}`}>
                <span className="activity-thread__actor">
                    <Avatar autoContrast name={actor?.name ?? '系统'} rounded size={16} src={actor?.type === 'system' && item.eventType?.startsWith('product_acceptance.') ? '/logo-favicon.png' : actor?.avatarUrl} />
                    <span className="activity-thread__actor-name" title={actor?.name}>{actor?.name ?? '系统'}</span>
                </span>
                {fragments.map((fragment) => (
                    <span key={fragment.key} className={`activity-event__fragment inline-flex min-w-0 items-center ${fragment.key === 'old' ? 'activity-event__fragment--old' : ''}`}>
                        {fragment.node}
                    </span>
                ))}
            </div>
            <Tooltip label={formatAbsoluteTime(occurredAt)} zIndex={1100} withinPortal>
                <time className="activity-event__time text-[12px]">
                    {formatSystemEventTime(occurredAt)}
                </time>
            </Tooltip>
        </div>
    );
}
