import { Avatar, HoverCard } from '@gate/gate-ui';
import { IconUser } from '@/ui/icons';
import type { NotificationGroup } from '@/api/notificationsApi';
import codriveLogoUrl from '@/assets/logo.png';
import { ABEE_AVATAR_URL } from '@/components/activity/abeeAvatar';

export function NotificationSenderAvatar({ group }: { group: NotificationGroup }) {
    const name = group.author?.trim() || '成员';
    const src = group.kind === 'announcement' ? codriveLogoUrl : group.category === 'abee' ? ABEE_AVATAR_URL : group.avatarUrl;
    const avatar = (size: number) => <Avatar className={`notification-avatar${group.kind === 'announcement' ? ' notification-avatar-announcement' : ''}`} customDefaultImage={<IconUser size={14} aria-hidden />} customBrokenImage={<IconUser size={14} aria-hidden />} objectFit={group.kind === 'announcement' ? 'contain' : 'cover'} size={size} src={src} rounded autoContrast name={name} alt={group.kind === 'announcement' ? 'Gate Codrive' : ''} />;
    return <HoverCard position="bottom-start" withinPortal zIndex={1700} enterDelay={250} leaveDelay={150} multiline
        styles={{ tooltip: { background: 'var(--color-bg-primary)', color: 'var(--color-text-text-primary)', border: '1px solid var(--color-line-border-subtle)', borderRadius: 8, boxShadow: '0 8px 24px rgb(0 0 0 / 12%)', padding: 10, maxWidth: 'min(280px, calc(100vw - 32px))' } }}
        label={<div className="notification-sender-identity" role="group" aria-label="消息发送人">{avatar(28)}<span>{name}</span></div>}>
        <span className="notification-sender-avatar" aria-label={`发送人：${name}`}>{avatar(24)}</span>
    </HoverCard>;
}
