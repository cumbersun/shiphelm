import { AuditActor, AuditTarget } from './AuditPerson';
import { OptionLabel } from '@/components/ui/option-label';
import { roleOptions, accessStatusOptions } from '@/pages/access/constant';
import { announcementTypes, announcementStatuses, audienceOptions } from '@/pages/announcements/api';
import { actionOptions, sourceOptions } from '../constant';
import { bannerEnabledOptions } from '@/pages/announcements/Presentation';
import { useState } from 'react';
import { api } from '@/lib/api';
import { useResource } from '@/lib/useResource';
import type { Snapshot, Audit } from '@/lib/types';
import { CONSOLE_TIME_ZONE_LABEL, formatDate } from '@/lib/utils';
import { Dialog } from '@/components/ui/dialog';
import { Disclosure } from '@/components/ui/disclosure';
import { ErrorState, PageSkeleton } from '@/components/states';
import { businessModules } from '@/modules/registry';
import { sourceLabels } from '../constant';

function ModuleValues({ value }: { value: Snapshot }) {
    return value.moduleKeys.length ? <span className="inline-flex flex-wrap gap-2">{[...value.moduleKeys].sort().map(key => <OptionLabel key={key} options={businessModules.map(module => ({value:module.key,label:module.title,icon:module.icon}))} value={key} />)}</span> : <>未分配</>;
}
function modules(value?: Snapshot) {
    if (!value) return '尚未创建';
    return [...value.moduleKeys].sort().map((key) => businessModules.find((module) => module.key === key)?.title ?? key).join('、') || '未分配';
}
export function AuditChanges({ before, after }: { before?: Snapshot; after: Snapshot }) {
    const rows = [
        { name: '后台身份', before: before ? (before.role === 'admin' ? '后台管理员' : '普通成员') : '尚未创建', after: after.role === 'admin' ? '后台管理员' : '普通成员' },
        { name: '访问状态', before: before ? (before.status === 'active' ? '已启用' : '已停用') : '尚未创建', after: after.status === 'active' ? '已启用' : '已停用' },
        { name: '普通成员模块', before: modules(before), after: modules(after) },
    ];
    return <section className="mt-5" aria-label="权限变更">
        <h3 className="mb-3 text-section font-semibold">权限变更</h3>
        <div className="space-y-2">
            {rows.map((row) => <div key={row.name} className={`rounded-md p-3 ${row.before !== row.after ? 'bg-muted/60' : ''}`}>
                <div className="mb-2 flex items-center gap-2"><h4 className="text-ui font-medium">{row.name}</h4>{row.before !== row.after && <span className="muted-text text-caption">已变更</span>}</div>
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                    <div><p className="muted-text mb-1 text-caption">变更前</p><p className="text-body">{before && row.name === '后台身份' ? <OptionLabel options={roleOptions} value={before.role} /> : before && row.name === '访问状态' ? <OptionLabel options={accessStatusOptions} value={before.status} /> : before && row.name === '普通成员模块' ? <ModuleValues value={before} /> : row.before}</p></div>
                    <div><p className="muted-text mb-1 text-caption">变更后</p><p className="text-body">{row.name === '后台身份' ? <OptionLabel options={roleOptions} value={after.role} /> : row.name === '访问状态' ? <OptionLabel options={accessStatusOptions} value={after.status} /> : row.name === '普通成员模块' ? <ModuleValues value={after} /> : row.after}</p></div>
                </div>
            </div>)}
        </div>
        {(before?.role === 'admin' || after.role === 'admin') && <p className="muted-text mt-2 text-caption">管理员拥有全部模块权限；普通成员模块为保留的降级后授权。</p>}
        <Disclosure className="mt-4" title="记录版本">
            <p className="muted-text mt-2 text-caption">变更前：{before?.version ?? '尚未创建'}；变更后：{after.version}</p>
        </Disclosure>
    </section>;
}
export function AuditDetail({ id, onClose, load = api.audit }: { id: string; onClose: () => void; load?: (id: string) => Promise<Audit> }) {
    const [open, setOpen] = useState(true);
    const { data, error, loading, refresh } = useResource(() => load(id), id);
    return <Dialog open={open} onOpenChange={setOpen} onAfterClose={onClose} title="操作记录详情" sheet>
        {loading ? <PageSkeleton variant="detail" /> : error ? <ErrorState message={error.message} onRetry={refresh} /> : data && <>
            <dl className="space-y-3 text-body">
                {[
                    ['操作类型', data.action], ['操作人', data.actorLabel], ['操作对象', data.targetLabel],
                    [`时间（${CONSOLE_TIME_ZONE_LABEL}）`, formatDate(data.createdAt)],
                    ['来源', sourceLabels[data.source] ?? data.source], ['摘要', data.summary],
                ].map(([name, value]) => <div key={name} className="grid grid-cols-[124px_minmax(0,1fr)] gap-3"><dt className="muted-text pt-0.5 text-caption">{name}</dt><dd>{name === '操作类型' ? <OptionLabel options={actionOptions} value={data.action} /> : name === '操作人' ? <AuditActor audit={data} /> : name === '操作对象' ? <AuditTarget audit={data} /> : name === '来源' ? <OptionLabel options={sourceOptions} value={data.source} /> : value}</dd></div>)}
            </dl>
            {data.resourceType === 'announcement' ? <AnnouncementAuditChanges before={data.beforeState} after={data.afterState} /> : <AuditChanges before={data.beforeState as Snapshot | undefined} after={data.afterState as Snapshot} />}
        </>}
    </Dialog>;
}

const announcementFields: Record<string, string> = { title: '标题', type: '类型', status: '状态', version: '记录版本', audienceMode: '接收范围', recipientCount: '接收人数', bannerEnabled: '顶部横幅', bannerExpiresAt: '横幅结束时间', bannerStoppedAt: '停止横幅时间', publishedAt: '发布时间', withdrawnAt: '撤回时间' };
export function AnnouncementAuditChanges({ before, after }: { before?: unknown; after: unknown }) {
    const b = (before ?? {}) as Record<string, unknown>; const a = (after ?? {}) as Record<string, unknown>;
    const display = (key: string, value: unknown) => {
        if (value == null) return '—';
        const options = key === 'type' ? announcementTypes : key === 'status' ? announcementStatuses : key === 'audienceMode' ? audienceOptions : key === 'bannerEnabled' ? bannerEnabledOptions : undefined;
        if (options) return <OptionLabel options={options} value={String(value)} />;
        return key.endsWith('At') ? formatDate(String(value)) : String(value);
    };
    return <section className="announcement-audit-changes mt-5 space-y-2" aria-label="公告变更">{Object.entries(announcementFields).map(([key, label]) => <div key={key} className="rounded-md bg-muted/40 p-3"><h3 className="mb-2 text-ui font-medium">{label}</h3><div className="grid gap-3 text-body sm:grid-cols-2"><p><span className="muted-text text-caption">变更前：</span>{display(key, b[key])}</p><p><span className="muted-text text-caption">变更后：</span>{display(key, a[key])}</p></div></div>)}</section>;
}
