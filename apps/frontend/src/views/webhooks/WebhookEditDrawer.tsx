import { EmptyState } from '@/ui/EmptyState';
import { useEffect, useMemo, useState } from 'react';
import { Alert, Button, Checkbox, Input } from '@gate/gate-ui';
import { DrawerClose, RightDrawer, SearchInput, Tag } from '@/ui';
import {
    usePatchUserWebhookMutation,
    type UserWebhookEvent,
    type UserWebhookItem,
} from '@/api/userWebhookApi';
import { filterEvents, groupEventsByDomain } from './eventCatalogFilter';
import { isLarkBotUrl } from './larkUrl';
import * as copy from './webhookCopy';

export interface WebhookEditDrawerProps {
    item: UserWebhookItem | null;
    events: UserWebhookEvent[];
    onClose: () => void;
}

/**
 * 编辑抽屉（D25）：改名字、改地址、勾事件。
 *
 * **必须回填原有内容**——这是这次要修的 bug：旧的编辑弹窗里写的是 setUrl('')，
 * 一点编辑地址就空了，看上去跟新建一样。根因不在前端笔误，而在后端 DTO 当时
 * 只返回脱敏地址、前端**拿不到**原值。现在后端返回明文 url，这里直接回填。
 *
 * 事件默认全不勾（Q6）：这是"新建时不订阅任何事件"的延续，不是这里的默认值——
 * 打开抽屉时回填的是这条 Webhook **当前实际订阅的**事件。
 */
export function WebhookEditDrawer({ item, events, onClose }: WebhookEditDrawerProps) {
    const patchMutation = usePatchUserWebhookMutation();
    const [name, setName] = useState('');
    const [url, setUrl] = useState('');
    const [selected, setSelected] = useState<Set<string>>(new Set());
    const [keyword, setKeyword] = useState('');
    const [format, setFormat] = useState<'raw' | 'lark'>('raw');
    const [error, setError] = useState('');

    // 打开时回填当前值。依赖只放 item.id：把 item 整个放进依赖，
    // 列表每次轮询刷新都会重建对象，用户改到一半的输入会被悄悄冲掉。
    useEffect(() => {
        if (!item) return;
        setName(item.name);
        setUrl(item.url);
        setSelected(new Set(item.events));
        setFormat(item.format);
        setKeyword('');
        setError('');
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [item?.id]);

    const visible = useMemo(() => filterEvents(events, keyword), [events, keyword]);
    const groups = useMemo(() => groupEventsByDomain(visible), [visible]);

    const toggle = (type: string, checked: boolean) => {
        setSelected((prev) => {
            const next = new Set(prev);
            if (checked) next.add(type);
            else next.delete(type);
            return next;
        });
    };

    const toggleDomain = (domainEvents: UserWebhookEvent[], checked: boolean) => {
        setSelected((prev) => {
            const next = new Set(prev);
            domainEvents.forEach((event) => { if (checked) next.add(event.type); else next.delete(event.type); });
            return next;
        });
    };

    const submit = async () => {
        if (!item) return;
        const trimmedName = name.trim();
        const trimmedUrl = url.trim();
        setError('');
        if (!trimmedName) { setError('名称不能为空'); return; }
        if (!/^https?:\/\/.+/i.test(trimmedUrl)) { setError('请填写完整的 http(s) 地址'); return; }
        try {
            await patchMutation.mutateAsync({
                id: item.id,
                // events 整体替换；全不勾时传空数组是合法的，后端据此清空订阅。
                input: { name: trimmedName, url: trimmedUrl, events: Array.from(selected), format },
            });
            onClose();
        } catch (err) {
            setError(err instanceof Error ? err.message : '保存失败，请稍后重试');
        }
    };

    return (
        <RightDrawer open={Boolean(item)} onOpenChange={(next) => { if (!next && !patchMutation.isPending) onClose(); }} width="min(680px, calc(100vw - 24px))">
            <div className="flex h-full flex-col overflow-hidden bg-[var(--color-bg-primary,var(--app-surface))]">
                <header className="flex shrink-0 items-center gap-3 border-0 border-b border-solid border-[var(--color-line-divider-strong,var(--app-border))] px-5 py-4">
                    <h2 className="m-0 min-w-0 flex-1 truncate text-[16px] font-semibold text-[var(--color-text-text-primary,var(--app-text))]">
                        {copy.EDIT_DRAWER_TITLE}
                    </h2>
                    <DrawerClose ariaLabel="关闭编辑" disabled={patchMutation.isPending} onClick={onClose} />
                </header>

                <div className="flex min-h-0 flex-1 flex-col gap-5 overflow-y-auto p-5">
                    {error ? <Alert type="error" title="保存失败">{error}</Alert> : null}

                    <label className="flex flex-col gap-1.5 text-[13px]">
                        {copy.NAME_LABEL}
                        <Input value={name} onChange={(e) => setName(e.target.value)} />
                    </label>

                    <label className="flex flex-col gap-1.5 text-[13px]">
                        {copy.URL_LABEL}
                        <Input
                            value={url}
                            onChange={(e) => {
                                const next = e.target.value;
                                setUrl(next);
                                // 地址换了就跟着重认一次格式，和后端同一条规则。
                                // 从自己的服务换成 Lark 群机器人却还发原始 JSON，
                                // Lark 会直接拒收，而用户完全不知道为什么。
                                setFormat(isLarkBotUrl(next) ? 'lark' : 'raw');
                            }}
                        />
                        <span className="text-[12px] leading-5 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{copy.URL_HINT}</span>
                    </label>

                    <fieldset className="m-0 flex flex-col gap-2 border-0 p-0 text-[13px]">
                        <legend className="mb-1 p-0 text-[13px]">{copy.FORMAT_LABEL}</legend>
                        {(['raw', 'lark'] as const).map((value) => (
                            <label key={value} className="flex cursor-pointer items-start gap-2">
                                <input
                                    type="radio"
                                    name="webhook-format"
                                    className="mt-1"
                                    checked={format === value}
                                    onChange={() => setFormat(value)}
                                />
                                <span className="flex flex-col">
                                    <span>{copy.FORMAT_OPTIONS[value].title}</span>
                                    <span className="text-[12px] leading-5 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                                        {copy.FORMAT_OPTIONS[value].hint}
                                    </span>
                                </span>
                            </label>
                        ))}
                        {format === 'lark' && !isLarkBotUrl(url) ? (
                            <span className="text-[12px] leading-5 text-[var(--color-text-text-error,var(--app-danger))]">
                                {copy.FORMAT_LARK_URL_MISMATCH}
                            </span>
                        ) : null}
                    </fieldset>

                    {item?.secretTail ? (
                        <div className="flex items-center gap-2 rounded-[8px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] px-4 py-3 text-[12px] leading-5 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                            签名密钥 ****{item.secretTail}
                            <span className="text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                （完整密钥仅在创建时展示一次；如需更换，请使用菜单中的「{copy.ACTION_ROTATE}」）
                            </span>
                        </div>
                    ) : null}

                    <section className="flex min-h-0 flex-col gap-3">
                        <div className="flex flex-wrap items-center justify-between gap-3">
                            <div className="flex flex-col gap-1">
                                <span className="text-[13px] font-semibold text-[var(--color-text-text-primary,var(--app-text))]">{copy.EDIT_EVENTS_LABEL}</span>
                                <span className="text-[12px] leading-5 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{copy.EDIT_EVENTS_HINT}</span>
                            </div>
                            <Tag variant="status" tone={selected.size === 0 ? 'warning' : 'muted'}>
                                {copy.eventCountLabel(selected.size, events.length)}
                            </Tag>
                        </div>

                        <SearchInput
                            iconVariant="management-list"
                            size="xs"
                            h={32}
                            styles={{ container: { borderRadius: 99 }, input: { borderRadius: 99 } }}
                            value={keyword}
                            onChange={(event) => setKeyword(event.target.value)}
                            placeholder={copy.EDIT_EVENTS_SEARCH_PLACEHOLDER}
                            className="w-full"
                        />

                        {groups.length === 0 ? (
                            <EmptyState variant="compact" label="没有匹配的事件" />
                        ) : (
                            <div className="flex flex-col gap-4">
                                {groups.map((group) => {
                                    const allChecked = group.events.every((event) => selected.has(event.type));
                                    return (
                                        <div key={group.domain} className="flex flex-col gap-1">
                                            <label className="flex cursor-pointer items-center gap-2 border-0 border-b border-solid border-[var(--color-line-divider-strong,var(--app-border))] pb-1.5 text-[12px] font-medium text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                                                <Checkbox checked={allChecked} onChange={(e) => toggleDomain(group.events, e.target.checked)} />
                                                {group.domain}
                                                <span className="text-[var(--color-text-text-tertiary,var(--app-text-muted))]">（{group.events.length} 项）</span>
                                            </label>
                                            {group.events.map((event) => (
                                                <label key={event.type} className="flex cursor-pointer items-start gap-2 rounded-[6px] px-1 py-1.5 hover:bg-[var(--color-cmpt-component-hover,var(--app-surface-alt))]">
                                                    <Checkbox checked={selected.has(event.type)} onChange={(e) => toggle(event.type, e.target.checked)} />
                                                    <span className="flex min-w-0 flex-col gap-0.5">
                                                        <span className="text-[13px] leading-[1.3]">{event.label}</span>
                                                        <code className="font-mono text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{event.type}</code>
                                                    </span>
                                                </label>
                                            ))}
                                        </div>
                                    );
                                })}
                            </div>
                        )}
                    </section>
                </div>

                <footer className="flex shrink-0 items-center justify-end gap-3 border-0 border-t border-solid border-[var(--color-line-divider-strong,var(--app-border))] px-5 py-4">
                    <Button type="secondary" size="sm" disabled={patchMutation.isPending} onClick={onClose}>取消</Button>
                    <Button type="primary" size="sm" loading={patchMutation.isPending} onClick={() => void submit()}>保存</Button>
                </footer>
            </div>
        </RightDrawer>
    );
}
