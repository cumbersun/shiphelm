import type { CSSProperties } from 'react';
import { Popover } from 'antd';
import { Avatar } from '@gate/gate-ui';
import { CalendarDays, FileText } from 'lucide-react';
import type { ScheduleMission, SchedulePerson } from '@/api/scheduleCalendarApi';
import { ScheduleDemandStatusIcon } from './ScheduleDemandHover';
import { formatBoardDate, getAvatarText, getScheduleStatusTone, getTaskStatusText } from './utils';

export function ScheduleMissionBar({ mission, person, style, onOpen }: {
    mission: ScheduleMission;
    person: SchedulePerson;
    style: CSSProperties;
    onOpen: (id: string) => void;
}) {
    const status = mission.status === 'canceled' ? '已取消' : getTaskStatusText(mission.status);
    const content = <div className="resource-calendar-demand-hover-card">
        <span className="resource-calendar-demand-hover-status-pill resource-calendar-mission-status-pill">
            <ScheduleDemandStatusIcon statusTone={getScheduleStatusTone(mission.status)} />{status}
        </span>
        <div className="resource-calendar-demand-hover-title"><FileText size={16} className="shrink-0" /><span>{mission.title}</span></div>
        <div className="resource-calendar-demand-hover-meta">
            <span>执行人</span>
            <span className="resource-calendar-demand-hover-owner"><Avatar size={20} src={person.avatarUrl || null} rounded bg={person.avatarUrl ? undefined : 'var(--color-cmpt-button-soft, #f5f6f7)'} className="justify-center">{!person.avatarUrl && getAvatarText(person.username)}</Avatar><span>{person.username}</span></span>
        </div>
        <div className="resource-calendar-demand-hover-meta">
            <span>排期</span><span className="resource-calendar-demand-hover-time"><CalendarDays size={14} />{formatBoardDate(mission.plannedStart)} - {formatBoardDate(mission.plannedEnd)}</span>
        </div>
    </div>;
    return <Popover content={content} trigger={['hover', 'focus']} placement="bottomLeft" arrow={false} overlayClassName="resource-calendar-demand-hover-popover" mouseEnterDelay={0.15}>
        <button type="button" className="resource-calendar-demand-bar resource-calendar-mission-bar" aria-label={mission.title} onClick={() => onOpen(mission.missionId)} style={style}>
            <span className="resource-calendar-demand-status">{status}</span>
            <span className="resource-calendar-demand-title">{mission.title}</span>
        </button>
    </Popover>;
}
