import { IconPlus, IconPencil, IconTrash, IconSpeakerphone, IconCopy, IconArrowLeft, IconPlayerStop, IconUser, IconShieldCheck, IconCircleX, IconCircleCheck, IconRestore, IconDeviceDesktop } from '@/components/ui/icons';
export const actionLabels: Record<string, string> = {
    'announcement.create': '创建草稿', 'announcement.update': '保存草稿', 'announcement.delete': '删除草稿',
    'announcement.publish': '发布公告', 'announcement.copy': '复制公告', 'announcement.withdraw': '撤回公告', 'announcement.stop-banner': '停止横幅',
    'member.created': '添加成员',
    'member.updated': '调整权限',
    'member.disabled': '撤销访问',
    'member.enabled': '恢复访问',
    'console.bootstrap': '初始化管理员',
    'console.recovered': '恢复管理员',
};
export const sourceLabels: Record<string, string> = {
    web: '后台操作',
    bootstrap: '受控初始化',
    recovery: '受控恢复',
};

const actionIcons: Record<string, typeof IconPlus> = {
    'announcement.create':IconPlus, 'announcement.update':IconPencil, 'announcement.delete':IconTrash,
    'announcement.publish':IconSpeakerphone, 'announcement.copy':IconCopy, 'announcement.withdraw':IconArrowLeft, 'announcement.stop-banner':IconPlayerStop,
    'member.created':IconUser, 'member.updated':IconShieldCheck, 'member.disabled':IconCircleX, 'member.enabled':IconCircleCheck,
    'console.bootstrap':IconShieldCheck, 'console.recovered':IconRestore,
};
const actionTones: Record<string, string> = {
    'announcement.create': 'blue',
    'announcement.update': 'slate',
    'announcement.delete': 'red',
    'announcement.publish': 'green',
    'announcement.copy': 'violet',
    'announcement.withdraw': 'amber',
    'announcement.stop-banner': 'red',
    'member.created': 'blue',
    'member.updated': 'violet',
    'member.disabled': 'red',
    'member.enabled': 'green',
    'console.bootstrap': 'teal',
    'console.recovered': 'amber',
};
export const actionOptions = Object.entries(actionLabels).map(([value,label]) => ({value,label,icon:actionIcons[value],iconTone:actionTones[value]}));
export const sourceOptions = [{value:'web',label:sourceLabels.web,icon:IconDeviceDesktop},{value:'bootstrap',label:sourceLabels.bootstrap,icon:IconShieldCheck},{value:'recovery',label:sourceLabels.recovery,icon:IconRestore}];
