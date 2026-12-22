import { type RecordMetadata } from '@/components/ui/record-columns';
import { IconPencil, IconCircleCheck, IconArrowLeft, IconUsers, IconUserCheck } from '@/components/ui/icons';
/** @description Console-owned announcement contract and replay-safe mutation client. @owner Codrive */
import { IconTool, IconAlertTriangle, IconSpeakerphone, IconRocket, IconBell } from '@/components/ui/icons';
import { useRef, useState } from 'react';
import { request, ApiError } from '@/lib/api';
import type { Page, User, Audit } from '@/lib/types';
export const announcementTypes = [
    { value: 'maintenance', iconTone: 'amber', icon: IconTool, label: '维护通知' }, { value: 'incident', iconTone: 'red', icon: IconAlertTriangle, label: '故障说明' },
    { value: 'product', iconTone: 'blue', icon: IconSpeakerphone, label: '产品通知' }, { value: 'release', iconTone: 'violet', icon: IconRocket, label: '版本更新' }, { value: 'other', iconTone: 'slate', icon: IconBell, label: '其他公告' },
];
export const typeLabel = (type: string) => announcementTypes.find((t) => t.value === type)?.label ?? (type || '公告');
export const typeOption = (type: string) => announcementTypes.find(t => t.value === type);
export const statusLabels: Record<string, string> = { draft: '草稿', published: '已发布', withdrawn: '已撤回' };
export interface Content {
    title: string; type: string; summary: string; body: string; audienceMode: 'all' | 'selected'; recipientIds: string[];
    bannerEnabled: boolean; bannerText: string; bannerExpiresAt: string | null;
}
export interface Announcement extends Content, RecordMetadata {
    id: string; status: 'draft' | 'published' | 'withdrawn'; version: number; sourceVersion: number; contentRevision: number;
    recipientCount: number; createdBy: string; updatedBy: string; createdAt: string; updatedAt: string;
    publishedAt: string | null; bannerStoppedAt: string | null; withdrawnAt: string | null;
}
export interface PublishPreview { token: string; announcementId: string; version: number; content: Content; recipientCount: number; expiresAt: string }
export const emptyContent = (): Content => ({ title: '', type: 'product', summary: '', body: '', audienceMode: 'all', recipientIds: [], bannerEnabled: false, bannerText: '', bannerExpiresAt: null });
export function contentOf(a: Content): Content {
    return { title: a.title, type: a.type, summary: a.summary, body: a.body, audienceMode: a.audienceMode, recipientIds: a.recipientIds ?? [], bannerEnabled: a.bannerEnabled, bannerText: a.bannerText, bannerExpiresAt: a.bannerExpiresAt };
}
const base = '/announcements';
export const announcementsApi = {
    list: (query: string) => request<Page<Announcement>>(`${base}?${query}`),
    get: (id: string) => request<Announcement>(`${base}/${id}`),
    users: (q: string, page: number, signal?: AbortSignal) => request<Page<User>>(`${base}/recipients/search?q=${encodeURIComponent(q)}&page=${page}`, { signal }),
    recipients: (id: string, page: number, token?: string) => request<Page<User>>(`${base}/${id}/${token ? `publish-preview/${token}/` : ''}recipients?page=${page}`),
    preview: (a: Announcement) => request<PublishPreview>(`${base}/${a.id}/publish-preview`, { method: 'POST', body: JSON.stringify({ expectedVersion: a.version }) }),
    audits: (id = '', page = 1, query = '') => request<Page<Audit>>(`${base}/audit-logs?resourceId=${encodeURIComponent(id)}&page=${page}&${query}`),
    audit: (id: string) => request<Audit>(`${base}/audit-logs/${id}`),
};
export function useAnnouncementMutation() {
    const [busy, setBusy] = useState(false);
    const pending = useRef<{ key: string; operationId: string }>();
    const running = useRef(false);
    const run = async (action: string, id: string, input: object = {}) => {
        if (running.current) throw new Error('操作正在进行');
        const key = JSON.stringify([action, id, input]);
        if (pending.current?.key !== key) pending.current = { key, operationId: crypto.randomUUID() };
        running.current = true; setBusy(true);
        try {
            const path = action === 'create' ? base : `${base}/${id}${['update', 'delete'].includes(action) ? '' : `/${action}`}`;
            const data = await request<Announcement>(path, { method: action === 'update' ? 'PUT' : action === 'delete' ? 'DELETE' : 'POST', body: JSON.stringify({ ...input, operationId: pending.current.operationId }) });
            pending.current = undefined; return data;
        } catch (e) {
            if (e instanceof ApiError && e.status >= 400 && e.status < 500) pending.current = undefined;
            throw e;
        } finally { running.current = false; setBusy(false); }
    };
    return { run, busy };
}

export const announcementStatuses = [
    { value: 'draft', iconTone: 'slate', label: '草稿', icon: IconPencil },
    { value: 'published', iconTone: 'green', label: '已发布', icon: IconCircleCheck },
    { value: 'withdrawn', iconTone: 'amber', label: '已撤回', icon: IconArrowLeft },
];
export const audienceOptions = [
    { value: 'all', iconTone: 'blue', label: '全体用户', icon: IconUsers, description: '发布时所有有效用户' },
    { value: 'selected', iconTone: 'teal', label: '指定用户', icon: IconUserCheck, description: '选择需要收到公告的成员' },
];
