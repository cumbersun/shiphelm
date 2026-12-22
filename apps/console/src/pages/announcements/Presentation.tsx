import { OptionLabel } from '@/components/ui/option-label';
import { IconEye, IconEyeOff, IconClock, IconPlayerStop, IconArrowLeft, IconCircleCheck } from '@/components/ui/icons';
import type { Announcement } from './api';
export const bannerEnabledOptions = [{value:'true', iconTone:'green',label:'启用',icon:IconEye},{value:'false', iconTone:'slate',label:'未启用',icon:IconEyeOff}];
const bannerOptions = [
    {value:'未启用', iconTone:'slate', label:'未启用', icon:IconEyeOff}, {value:'已撤回', iconTone:'amber', label:'已撤回', icon:IconArrowLeft},
    {value:'已停止', iconTone:'red', label:'已停止', icon:IconPlayerStop}, {value:'发布后展示', iconTone:'amber', label:'发布后展示', icon:IconClock},
    {value:'已结束', iconTone:'slate', label:'已结束', icon:IconCircleCheck}, {value:'展示中', iconTone:'green', label:'展示中', icon:IconEye},
];
export function bannerLabel(a: Announcement) { return !a.bannerEnabled ? '未启用' : a.status === 'withdrawn' ? '已撤回' : a.bannerStoppedAt ? '已停止' : a.status === 'draft' ? '发布后展示' : new Date(a.bannerExpiresAt ?? 0).getTime() <= Date.now() ? '已结束' : '展示中'; }
export function BannerStatus({ announcement }: {announcement: Announcement}) { return <OptionLabel options={bannerOptions} value={bannerLabel(announcement)} />; }
