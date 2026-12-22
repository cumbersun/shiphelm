/**
 * @file src/views/project-space/resource-calendar/ScheduleDemandHover.tsx
 * @module project-space/resource-calendar（资源日历）
 * @description 看板排期条悬停浮层：状态图标、悬停详情卡片与定位浮层，被 ResourceCalendarBoard.tsx 引用。
 * @owner miquel-fe
 */
import { Avatar } from '@gate/gate-ui';
import type { ScheduleDemand } from '@/api/scheduleCalendarApi';
import {
    formatBoardDate,
    formatScheduleEstimateDays,
    getAvatarText,
    getScheduleDemandHoverStyle,
    getScheduleStatusTone,
    getScheduleDemandStatusText,
} from './utils';
import type { ScheduleDemandHoverState } from './types';

export function ScheduleDemandStatusIcon({ statusTone }: { statusTone: ReturnType<typeof getScheduleStatusTone> }) {
    if (statusTone === 'pending') {
        return (
            <svg className="resource-calendar-demand-hover-status-icon" width="14" height="14" viewBox="0 0 14 14" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
                <path d="M9.62533 7.52519H4.37533V6.47473H9.62533V7.52519Z" fill="currentColor" />
                <path d="M7.00033 1.16663C10.2218 1.16674 12.8335 3.77847 12.8337 6.99996C12.8335 10.2215 10.2218 12.8332 7.00033 12.8333C3.77884 12.8332 1.16711 10.2214 1.16699 6.99996C1.16712 3.77848 3.77885 1.16675 7.00033 1.16663ZM7.00033 2.21708C4.35874 2.21721 2.21757 4.35838 2.21745 6.99996C2.21756 9.64155 4.35874 11.7833 7.00033 11.7834C9.64192 11.7833 11.7837 9.64155 11.7838 6.99996C11.7837 4.35837 9.64191 2.2172 7.00033 2.21708Z" fill="currentColor" />
            </svg>
        );
    }
    if (statusTone === 'completed') {
        return (
            <svg className="resource-calendar-demand-hover-status-icon" width="14" height="14" viewBox="0 0 14 14" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
                <path d="M10.3573 5.59574L6.85107 9.10144C6.64606 9.30645 6.31326 9.30643 6.10824 9.10144L3.96688 6.96008L4.70972 6.21724L6.47966 7.98718L9.6145 4.85291L10.3573 5.59574Z" fill="currentColor" />
                <path d="M7.00033 1.16663C10.222 1.16663 12.8337 3.7783 12.8337 6.99996C12.8337 10.2216 10.222 12.8333 7.00033 12.8333C3.77866 12.8333 1.16699 10.2216 1.16699 6.99996C1.16699 3.7783 3.77866 1.16663 7.00033 1.16663ZM7.00033 2.21651C4.35856 2.21651 2.21688 4.3582 2.21688 6.99996C2.21688 9.64172 4.35856 11.7834 7.00033 11.7834C9.64209 11.7834 11.7838 9.64172 11.7838 6.99996C11.7838 4.3582 9.64209 2.21651 7.00033 2.21651Z" fill="currentColor" />
            </svg>
        );
    }
    return (
        <svg className="resource-calendar-demand-hover-status-icon" width="14" height="14" viewBox="0 0 14 14" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
            <path d="M11.7838 6.99996C11.7837 4.3583 9.64201 2.21708 7.00033 2.21708C4.35874 2.21721 2.21757 4.35838 2.21745 6.99996C2.21745 9.64165 4.35867 11.7833 7.00033 11.7834C9.64209 11.7834 11.7838 9.64172 11.7838 6.99996ZM12.8337 6.99996C12.8337 10.2216 10.222 12.8333 7.00033 12.8333C3.77877 12.8332 1.16699 10.2215 1.16699 6.99996C1.16712 3.77848 3.77885 1.16675 7.00033 1.16663C10.2219 1.16663 12.8335 3.7784 12.8337 6.99996Z" fill="currentColor" />
            <path d="M7.52555 4.52079V7.25517L9.33822 8.16947L8.8654 9.10714L6.76392 8.04757C6.58694 7.95832 6.4751 7.77695 6.4751 7.57874V4.52079H7.52555Z" fill="currentColor" />
        </svg>
    );
}

export function ScheduleDemandHoverCard({
    demand,
    personName,
    personRole,
    avatarUrl,
    taskCount,
}: {
    demand: ScheduleDemand;
    personName: string;
    personRole: string;
    avatarUrl?: string;
    taskCount: number;
}) {
    const statusText = getScheduleDemandStatusText(demand);
    const statusTone = getScheduleStatusTone(demand.status);
    const estimateText = formatScheduleEstimateDays(demand.totalEstimateDays);
    return (
        <div className="resource-calendar-demand-hover-card">
            <span className={`resource-calendar-demand-hover-status-pill resource-calendar-demand-hover-status-pill-${statusTone}`}>
                <ScheduleDemandStatusIcon statusTone={statusTone} />
                {statusText}
            </span>
            <div className="resource-calendar-demand-hover-title">
                <svg className="resource-calendar-demand-hover-icon" width="16" height="16" viewBox="0 0 16 16" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
                    <path d="M9.61361 1.73629C9.74725 1.74921 9.8733 1.80666 9.97103 1.90035L11.5264 3.39124L13.0824 4.88277C13.2003 4.99591 13.2672 5.15227 13.2673 5.31571V13.6666C13.2673 13.998 12.9984 14.2669 12.667 14.2669H3.33366C3.00229 14.2669 2.7334 13.998 2.7334 13.6666V2.33329C2.7334 2.00192 3.00229 1.73303 3.33366 1.73303H9.55566L9.61361 1.73629ZM3.93392 13.0664H12.0667V5.57092L10.6963 4.25777L9.31543 2.93355H3.93392V13.0664ZM9.04395 9.66337H5.33366V8.46285H9.04395V9.66337ZM10.5277 7.05465H5.33366V5.85413H10.5277V7.05465Z" fill="currentColor" />
                </svg>
                <span>{demand.title}</span>
            </div>
            {estimateText ? (
                <div className="resource-calendar-demand-hover-meta">
                    <span>估点</span>
                    <span>{estimateText}</span>
                </div>
            ) : null}
            <div className="resource-calendar-demand-hover-meta">
                <span>负责人</span>
                <span className="resource-calendar-demand-hover-owner">
                    <Avatar size={14}
                        src={avatarUrl || null}
                        rounded
                        bg={avatarUrl ? undefined : 'var(--color-cmpt-button-soft, #f5f6f7)'}
                        className="resource-calendar-demand-hover-avatar justify-center"
                    >
                        {!avatarUrl && getAvatarText(personName)}
                    </Avatar>
                    <span>{personName}</span>
                </span>
            </div>
            <div className="resource-calendar-demand-hover-meta">
                <span>任务</span>
                <span className="resource-calendar-demand-hover-task-value">
                    <span className="resource-calendar-demand-hover-task-count">{taskCount}个</span>
                    <span className="resource-calendar-demand-hover-role">{personRole}</span>
                </span>
            </div>
            <div className="resource-calendar-demand-hover-meta">
                <span>时间</span>
                <span className="resource-calendar-demand-hover-time">
                    <svg className="resource-calendar-demand-hover-time-icon" width="12" height="12" viewBox="0 0 12 12" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
                        <path d="M4.4502 2.0498H7.5498V1.26074H8.4502V2.0498H10C10.2485 2.0498 10.4502 2.25147 10.4502 2.5V10C10.4502 10.2485 10.2485 10.4502 10 10.4502H2C1.75148 10.4502 1.54982 10.2485 1.5498 10V2.5C1.5498 2.25147 1.75147 2.0498 2 2.0498H3.5498V1.26074H4.4502V2.0498ZM2.4502 9.5498H9.5498V2.9502H8.4502V3.76074H7.5498V2.9502H4.4502V3.76074H3.5498V2.9502H2.4502V9.5498ZM8 8.4502H4V7.5498H8V8.4502Z" fill="currentColor" />
                    </svg>
                    {formatBoardDate(demand.plannedStart)} - {formatBoardDate(demand.plannedEnd)}
                </span>
            </div>
        </div>
    );
}

export function ScheduleDemandHoverFloating({ hoverState }: { hoverState: ScheduleDemandHoverState }) {
    return (
        <div
            className="resource-calendar-demand-hover-floating"
            style={getScheduleDemandHoverStyle(hoverState)}
        >
            <ScheduleDemandHoverCard {...hoverState} />
        </div>
    );
}
