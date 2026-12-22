/** @description Notification-only announcement labels and safe Markdown URL policy. @owner Codrive */
import { IconTool, IconAlertTriangle, IconSpeakerphone, IconRocket, IconBell } from '@/ui/icons';
import type { AnnouncementType } from '@/api/notificationsApi';
export const announcementTypeOptions: { value: AnnouncementType; label: string; icon: typeof IconBell }[] = [
    { value: 'maintenance', icon: IconTool, label: '维护通知' }, { value: 'incident', icon: IconAlertTriangle, label: '故障说明' },
    { value: 'product', icon: IconSpeakerphone, label: '产品通知' }, { value: 'release', icon: IconRocket, label: '版本更新' }, { value: 'other', icon: IconBell, label: '其他公告' },
];
export const announcementTypeLabel = (type?: AnnouncementType) => announcementTypeOptions.find((item) => item.value === type)?.label ?? '公告';
export function safeAnnouncementURL(value: string) { return /^https?:\/\//i.test(value) ? value : ''; }

export const announcementTypeIcon = (type?: AnnouncementType) => announcementTypeOptions.find(item => item.value === type)?.icon ?? IconBell;
