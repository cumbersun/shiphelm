import { IconShieldCheck, IconUser, IconUserCheck, IconUserOff, IconCircleCheck, IconCircleX } from '@/components/ui/icons';
export const roleLabels = { admin: '后台管理员', member: '普通成员' };
export const statusLabels = { active: '已启用', disabled: '已停用' };

export const roleOptions = [{value:'admin',iconTone:'violet',label:roleLabels.admin,icon:IconShieldCheck},{value:'member',iconTone:'blue',label:roleLabels.member,icon:IconUser}];
export const accessStatusOptions = [{value:'active',iconTone:'green',label:statusLabels.active,icon:IconCircleCheck},{value:'disabled',iconTone:'slate',label:statusLabels.disabled,icon:IconCircleX}];

export const accountStatusOptions = [
    { value: 'available', label: '可用', icon: IconUserCheck, iconTone: 'green' },
    { value: 'unavailable', label: '不可用', icon: IconUserOff, iconTone: 'red' },
];
