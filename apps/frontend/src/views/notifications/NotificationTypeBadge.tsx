import { Tooltip } from '@gate/gate-ui';
import { Tag } from '@/ui/Tag';
import { IconAt, IconBellRinging, IconMessageReply, IconMessage, IconSparkles, IconSpeakerphone } from '@/ui/icons';
import type { NotificationGroup } from '@/api/notificationsApi';

const types = {
    mention: { label: '提及你', Icon: IconAt },
    reply: { label: '回复你', Icon: IconMessageReply },
    task_urge: { label: '催办', Icon: IconBellRinging },
    report: { label: 'AI', Icon: IconSparkles },
    announcement: { label: '公告', Icon: IconSpeakerphone },
    discussion: { label: '讨论', Icon: IconMessage },
};

export function NotificationTypeBadge({ group }: { group: NotificationGroup }) {
    // Older responses/snapshots may lack reason. Never infer a personal reply
    // from latestType or preview text; only explicit server metadata can do so.
    const reason = group.kind === 'task_urge' ? 'task_urge' : group.category === 'abee' ? 'report' : group.category === 'system' ? 'announcement' : group.reason === 'mention' || group.reason === 'reply' ? group.reason : 'discussion';
    const { label, Icon } = types[reason];
    const author = group.author || '成员';
    const descriptions = {
        mention: `${author}在消息中提及了你`,
        reply: `${author}回复了你的内容`,
        task_urge: `${author}提醒你处理任务`,
        report: 'Abee 自动生成的消息',
        announcement: '系统发布的公告',
        discussion: '相关讨论，暂无法确定提醒类型',
    };
    return <Tooltip label={descriptions[reason]} enterDelay={500} position="top">
        <span className="notification-type-badge" data-message-type={reason}>
            <Tag variant="statusIcon" tone="muted" className="notification-type-tag" leadingIcon={<Icon size={12} stroke={1.5} aria-hidden="true" />}>{label}</Tag>
        </span>
    </Tooltip>;
}
