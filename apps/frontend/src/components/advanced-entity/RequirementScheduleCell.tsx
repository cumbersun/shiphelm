import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { Tooltip } from '@gate/gate-ui';
import { IconCalendar } from '@/ui/icons';
import { formatRequirementListSchedule } from './requirementListPresentation';
import { AvatarStack } from '@/ui/AvatarStack';

import {
    formatRequirementScheduleRange,
    type QueryViewNodeSchedule,
} from './queryViewPageModel';

type RequirementScheduleCellProps = {
    schedules: QueryViewNodeSchedule[];
    onOpenNode?: (nodeId: string) => void;
};

type RequirementScheduleHeaderProps = {
    title?: string;
};

const SCHEDULE_CONTAINER_CLASS = '-mx-2 w-[calc(100%+16px)] max-w-[calc(100%+16px)] overflow-hidden';
const SCHEDULE_GRID_CLASS = 'grid-cols-[minmax(0,7fr)_minmax(0,8fr)_minmax(0,11fr)]';
const SCHEDULE_ROW_MIN_HEIGHT_CLASS = 'min-h-[40px]';

export function RequirementScheduleHeader({
    title = '需求排期',
}: RequirementScheduleHeaderProps) {
    return (
        <div
            className={`${SCHEDULE_CONTAINER_CLASS} grid h-7 items-center ${SCHEDULE_GRID_CLASS} bg-[var(--color-bg-secondary,var(--app-surface-alt))] text-left text-[12px] font-normal text-[var(--app-text-muted)]`}
            data-requirement-schedule-header
        >
            <span className="truncate px-3" title={`${title} / 节点`}>{title} / 节点</span>
            <span className="px-3">负责人</span>
            <span className="px-3">排期</span>
        </div>
    );
}

export function RequirementScheduleCell({
    schedules,
    onOpenNode,
}: RequirementScheduleCellProps) {
    if (schedules.length === 0) {
        return <span className="text-[var(--app-text-muted)]">待排期</span>;
    }

    return (
        <div data-requirement-schedule-content className={`${SCHEDULE_CONTAINER_CLASS}${onOpenNode ? ' text-[13px] font-normal text-left' : ''}`}>
            <div>
                {schedules.map((schedule, index) => (
                    <div
                        key={schedule.requirementNodeId || `${schedule.nodeTitle}-${index}`}
                        className={`grid ${SCHEDULE_ROW_MIN_HEIGHT_CLASS} ${SCHEDULE_GRID_CLASS} items-center ${
                            index === schedules.length - 1
                                ? 'border-b [border-bottom-style:solid] [border-bottom-color:var(--app-border)]'
                                : ''
                        }`}
                    >
                        {onOpenNode && schedule.requirementNodeId ? <ScheduleTextButton
                            label={schedule.nodeTitle}
                            ariaLabel={`查看${schedule.nodeTitle}排期`}
                            onOpen={() => onOpenNode(schedule.requirementNodeId)}
                        /> : <span
                            className="block min-w-0 truncate px-3 font-normal leading-5 text-[var(--app-text)]"
                            title={schedule.nodeTitle}
                        >
                            {schedule.nodeTitle}
                        </span>}
                        <div className="flex min-w-0 items-center overflow-hidden px-3">
                            {schedule.users.length > 0 ? (
                                renderScheduleUsers(schedule)
                            ) : (
                                <span className="text-[var(--app-text-muted)]">-</span>
                            )}
                        </div>
                        {onOpenNode && schedule.requirementNodeId ? <ScheduleTextButton
                            label={formatRequirementListSchedule(schedule)}
                            ariaLabel={`查看${schedule.nodeTitle}排期：${formatRequirementListSchedule(schedule)}`}
                            calendar
                            onOpen={() => onOpenNode(schedule.requirementNodeId)}
                        /> : <span className="flex min-w-0 items-center gap-2 whitespace-nowrap px-3 font-normal leading-5 tabular-nums text-[var(--app-text)]">
                            <IconCalendar size={16} stroke={1.5} className="shrink-0" aria-hidden="true" />
                            <span className="truncate">{onOpenNode ? formatRequirementListSchedule(schedule) : formatRequirementScheduleRange(schedule)}</span>
                        </span>}
                    </div>
                ))}
            </div>
        </div>
    );
}

/** Only truncated text gets a tooltip; Enter/Space still navigate to the node. */
function ScheduleTextButton({ label, ariaLabel, calendar = false, onOpen }: {
    label: string;
    ariaLabel: string;
    calendar?: boolean;
    onOpen: () => void;
}) {
    const textRef = useRef<HTMLSpanElement>(null);
    const triggerRef = useRef<HTMLButtonElement>(null);
    const [overflowing, setOverflowing] = useState(false);
    const [opened, setOpened] = useState(false);
    const closeTimer = useRef<ReturnType<typeof setTimeout>>();

    useLayoutEffect(() => {
        const text = textRef.current;
        if (!text) return;
        const measure = () => setOverflowing(text.scrollWidth > text.clientWidth + 1);
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(text);
        return () => observer.disconnect();
    }, [label]);
    useEffect(() => {
        setOpened(false);
        return () => clearTimeout(closeTimer.current);
    }, [label]);

    const show = () => { clearTimeout(closeTimer.current); setOpened(true); };
    const hide = () => {
        clearTimeout(closeTimer.current);
        closeTimer.current = setTimeout(() => {
            if (document.activeElement !== triggerRef.current) setOpened(false);
        }, 100);
    };
    return <Tooltip
        label={<span onMouseEnter={show} onMouseLeave={hide} onClick={(event) => event.stopPropagation()}>{label}</span>}
        disabled={!overflowing} opened={opened && overflowing}
        events={{ hover: false, focus: false }} position="bottom-start" multiline zIndex={1400}
        classNames={{ tooltip: 'requirement-toolbar-summary-tooltip' }}
    >
        <button ref={triggerRef} type="button" aria-label={ariaLabel}
            className={`flex min-w-0 cursor-pointer items-center gap-1 rounded border-0 bg-transparent px-3 py-0 text-left text-[13px] font-normal leading-5 text-[var(--color-text-text-primary)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--color-text-text-primary)]${calendar ? ' tabular-nums' : ''}`}
            onMouseEnter={show} onMouseLeave={hide} onFocus={show} onBlur={hide}
            onKeyDown={(event) => {
                if (event.key === 'Escape' && opened && overflowing) {
                    event.preventDefault(); event.stopPropagation(); setOpened(false);
                }
            }}
            onClick={(event) => {
                event.stopPropagation(); clearTimeout(closeTimer.current); setOpened(false); onOpen();
            }}
        >
            {calendar && <IconCalendar size={14} stroke={1.5} className="shrink-0 text-[var(--color-text-text-secondary)]" aria-hidden />}
            <span ref={textRef} className="min-w-0 truncate">{label}</span>
        </button>
    </Tooltip>;
}

function renderScheduleUsers(schedule: QueryViewNodeSchedule) {
    const items = schedule.users.map((user, userIndex) => ({
        id: user.id || `${schedule.requirementNodeId || schedule.nodeTitle}-${user.name}-${userIndex}`,
        name: user.name,
        avatarUrl: user.avatarUrl,
    }));

    if (items.length === 1) {
        return (
            <AvatarStack
                items={items}
                maxVisible={1}
                size={20}
                expandedSize={20}
                triggerNameMaxWidth={180}
                emptyText="-"
                ariaLabel={`查看${schedule.nodeTitle}负责人`}
            />
        );
    }

    return (
        <AvatarStack
            items={items}
            maxVisible={4}
            size={20}
            expandedSize={20}
            overlap
            expandOnMultiple
            triggerName={items[items.length - 1]?.name ?? ''}
            triggerNameMaxWidth={180}
            emptyText="-"
            ariaLabel={`查看${schedule.nodeTitle}负责人`}
            className="!gap-1"
        />
    );
}
