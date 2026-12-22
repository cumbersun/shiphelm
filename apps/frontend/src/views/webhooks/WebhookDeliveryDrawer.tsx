import { EmptyState } from '@/ui/EmptyState';
import { useState } from 'react';
import { Alert, Button, Skeleton, showNotification } from '@gate/gate-ui';
import { DrawerClose, RightDrawer, SectionLoading } from '@/ui';
import {
    useReplayUserWebhookDeliveryMutation,
    useUserWebhookDeliveriesQuery,
    useUserWebhookDeliveryDetailQuery,
    type UserWebhookDelivery,
    type UserWebhookItem,
} from '@/api/userWebhookApi';
import { deliverySubject } from './deliverySubject';
import { deliveryChangeSummary, formatDeliveryTime } from './deliveryDisplay';

/** 「重发」为什么点不了——鼠标停上去要说得明白，不能只是灰着。 */
function replayHint(delivery: UserWebhookDelivery) {
    if (delivery.replayable) return '重新发送该事件';
    if (delivery.isTest) return '测试投递不对应真实事件，无法重发；如需再次测试，请使用「发送测试」';
    return '平台将自动重试该投递，无需手动重发';
}

const SECONDARY = 'text-[12px] leading-5 text-[var(--color-text-text-secondary,var(--app-text-secondary))]';
const PRE = 'm-0 mt-1 max-h-56 overflow-auto whitespace-pre-wrap break-all rounded-[6px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] p-2 font-mono text-[11px] leading-4';

function prettyJSON(raw: string) {
    try {
        return JSON.stringify(JSON.parse(raw), null, 2);
    } catch {
        return raw;
    }
}

/**
 * 单条投递的完整证据，点开才取（列表不带大 payload）。
 *
 * 对标 GitLab 的 Recent events 详情：**我们发了什么 / 对方回了什么 / 每次尝试**。
 * 排查时要的证据全在这一块，用户不用再来问我们"你们当时发的是什么"。
 */
function DeliveryDetail({ webhookId, delivery }: { webhookId: string; delivery: UserWebhookDelivery }) {
    const detailQuery = useUserWebhookDeliveryDetailQuery(webhookId, delivery.id);
    const detail = detailQuery.data;
    if (detailQuery.isPaused || detailQuery.isError) return (
        <Alert type="error" title="详情加载失败" rightSection={<Button type="secondary" size="xs" onClick={() => void detailQuery.refetch()}>重新加载</Button>}>
            暂时无法获取请求与响应内容，请稍后重试。
        </Alert>
    );
    if (detailQuery.isPending) return <SectionLoading />;
    if (!detail) return <EmptyState variant="compact" label="暂无投递详情" />;

    return (
        <div className="mt-2 flex flex-col gap-3 border-0 border-t border-solid border-[var(--color-line-divider-strong,var(--app-border))] pt-3">
            {(detail.objectNo || detail.objectTitle) && (
                <section className="flex flex-col gap-1">
                    <h4 className="m-0 text-[12px] font-medium leading-5">推送对象</h4>
                    <p className={`m-0 ${SECONDARY}`}>
                        {deliverySubject(detail)}
                        {!(detail.changeLines?.length) && deliveryChangeSummary(detail) ? ` · ${deliveryChangeSummary(detail)}` : ''}
                        {detail.objectUrl ? (
                            <>
                                {' · '}
                                <a href={detail.objectUrl} target="_blank" rel="noreferrer">打开详情页</a>
                            </>
                        ) : null}
                    </p>
                </section>
            )}

            {detail.changeLines?.length ? (
                <section className="flex flex-col gap-1">
                    <h4 className="m-0 text-[12px] font-medium leading-5">变更内容</h4>
                    {/* 与 Lark 群里那条消息是同一份措辞：状态从→到、长文只说有修改、人员写增删。 */}
                    <ul className={`m-0 list-none p-0 ${SECONDARY}`}>
                        {detail.changeLines.map((line) => <li key={line}>{line}</li>)}
                    </ul>
                </section>
            ) : null}

            <section className="flex flex-col gap-1">
                <h4 className="m-0 text-[12px] font-medium leading-5">请求内容</h4>
                <pre className={PRE}>
                    {Object.entries(detail.requestHeaders ?? {}).map(([k, v]) => `${k}: ${v}`).join('\n')}
                </pre>
                {detail.requestBody ? (
                    <pre className={PRE}>{prettyJSON(detail.requestBody)}</pre>
                ) : (
                    <p className={`m-0 ${SECONDARY}`}>该投递发生在启用请求原文留存之前，未保存当时的请求体。</p>
                )}
            </section>

            <section className="flex flex-col gap-1">
                <h4 className="m-0 text-[12px] font-medium leading-5">响应内容</h4>
                <p className={`m-0 ${SECONDARY}`}>
                    {detail.responseStatus ? `HTTP ${detail.responseStatus}` : '未收到 HTTP 响应（连接阶段失败）'}
                </p>
                {detail.responseBody ? <pre className={PRE}>{prettyJSON(detail.responseBody)}</pre> : null}
            </section>

            {detail.attempts?.length ? (
                <section className="flex flex-col gap-1">
                    <h4 className="m-0 text-[12px] font-medium leading-5">投递尝试</h4>
                    <ul className={`m-0 list-none p-0 ${SECONDARY}`}>
                        {detail.attempts.map((a) => (
                            <li key={a.attemptNo}>
                                第 {a.attemptNo} 次 · {formatDeliveryTime(a.startedAt)}
                                {a.responseStatus ? ` · HTTP ${a.responseStatus}` : ''}
                                {a.reasonText ? ` · ${a.reasonText}` : ' · 成功'}
                            </li>
                        ))}
                    </ul>
                </section>
            ) : null}
        </div>
    );
}

/**
 * 投递记录抽屉：最近 N 条（服务端按配置截断，默认 50 条 / 7 天）。
 *
 * 这一屏存在的唯一理由是**出问题时能自己查**（FR-08）。所以每一行必须回答四件事：
 * 什么时候、什么事、**推的是哪一条**、成没成；失败时还要给出人话原因。
 * 两条「Bug 状态变了」相隔十秒却分不出是哪个 Bug，这页就没法用来排查——所以行上带编号和标题。
 * 状态码、请求体这些证据放在点开的详情里，列表不铺。
 */
export function WebhookDeliveryDrawer({ item, onClose }: { item: UserWebhookItem | null; onClose: () => void }) {
    const deliveriesQuery = useUserWebhookDeliveriesQuery(item?.id ?? null);
    const replayMutation = useReplayUserWebhookDeliveryMutation();
    const deliveries = deliveriesQuery.data ?? [];
    const [openId, setOpenId] = useState<string | null>(null);

    const replay = async (deliveryId: string) => {
        if (!item) return;
        try {
            await replayMutation.mutateAsync({ id: item.id, deliveryId });
            showNotification({ type: 'success', message: '已重新发送' });
        } catch (error) {
            showNotification({ type: 'error', message: error instanceof Error ? error.message : '重发失败' });
        }
    };

    return (
        <RightDrawer open={Boolean(item)} onOpenChange={(open) => { if (!open) onClose(); }} width="min(640px, calc(100vw - 24px))">
            <div className="flex h-full min-h-0 flex-col overflow-hidden bg-[var(--color-bg-primary,var(--app-surface))]">
                <header className="flex shrink-0 items-center gap-3 border-0 border-b border-solid border-[var(--color-line-divider-strong,var(--app-border))] px-5 py-4">
                    <h2 className="m-0 min-w-0 flex-1 truncate text-[16px] font-semibold text-[var(--color-text-text-primary,var(--app-text))]">投递记录</h2>
                    <DrawerClose ariaLabel="关闭投递记录" onClick={onClose} />
                </header>
                <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto p-5">
                    <p className={`m-0 ${SECONDARY}`}><span className="break-words">{item?.name}</span> · 仅保留近期记录；点击记录可查看请求与响应内容</p>

                    {deliveriesQuery.isError || deliveriesQuery.isPaused ? (
                        <Alert type="error" title="投递记录加载失败" rightSection={<Button type="secondary" size="sm" onClick={() => void deliveriesQuery.refetch()}>重新加载</Button>}>
                            暂时无法获取投递记录，请检查网络后重试。
                        </Alert>
                    ) : deliveriesQuery.isPending ? (
                        <div role="status" aria-label="正在加载投递记录" className="flex flex-col gap-4">
                            {[0, 1, 2].map((row) => (
                                <div key={row} className="flex flex-col gap-3 py-3">
                                    <div className="flex items-center justify-between gap-4"><Skeleton h={16} w="45%" /><Skeleton h={12} w={96} /></div>
                                    <Skeleton h={12} w="70%" />
                                    <Skeleton h={12} w="30%" />
                                </div>
                            ))}
                        </div>
                    ) : deliveries.length === 0 ? (
                        <div className="flex flex-col gap-2">
                            <EmptyState variant="compact" label="暂无投递记录" />
                            <p className={`m-0 ${SECONDARY}`}>订阅的事件发生后，投递记录将显示在此处；如需立即验证，可使用「发送测试」。</p>
                        </div>
                    ) : null}

                    <div className="flex flex-col gap-2">
                    {deliveries.map((delivery) => {
                        const opened = openId === delivery.id;
                        return (
                            <div
                                key={delivery.id}
                                className="flex flex-col gap-1 rounded-[8px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] p-3"
                            >
                                <div className="flex items-center justify-between gap-3">
                                    <span className="flex min-w-0 items-center gap-2">
                                        <span className="truncate text-[13px] font-medium leading-[1.3]">{delivery.eventLabel}</span>
                                        {delivery.isTest && (
                                            <span className="shrink-0 rounded-[4px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] px-1.5 py-0.5 text-[11px] leading-4 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                                                测试
                                            </span>
                                        )}
                                    </span>
                                    <span className={`shrink-0 ${SECONDARY}`} title={delivery.createdAt}>{formatDeliveryTime(delivery.createdAt)}</span>
                                </div>

                                {/*
                                  推的是哪一条：编号 + 标题，后面跟状态。
                                  标题可以很长，但状态不能被挤掉——标题 truncate，状态 shrink-0。
                                  状态变更事件写成"从 → 到"，只写一个"到"等于没说从哪变来。
                                */}
                                {(delivery.objectNo || delivery.objectTitle) && (
                                    <p className="m-0 flex min-w-0 items-center gap-2 text-[12px] leading-5">
                                        <span className="min-w-0 truncate" title={deliverySubject(delivery)}>
                                            {delivery.objectUrl ? (
                                                <a href={delivery.objectUrl} target="_blank" rel="noreferrer">{deliverySubject(delivery)}</a>
                                            ) : (
                                                deliverySubject(delivery)
                                            )}
                                        </span>
                                        {deliveryChangeSummary(delivery) ? (
                                            <span className={`shrink-0 ${SECONDARY}`} title={(delivery.changeLines ?? []).join('\n')}>
                                                {deliveryChangeSummary(delivery)}
                                            </span>
                                        ) : null}
                                    </p>
                                )}

                                <div className="flex items-center justify-between gap-3">
                                    <span className={SECONDARY}>
                                        {delivery.statusText}
                                        {delivery.attemptCount > 1 ? ` · 已尝试 ${delivery.attemptCount} 次` : ''}
                                    </span>
                                    <span className="flex items-center gap-1">
                                        <Button type="text" size="xs" onClick={() => setOpenId(opened ? null : delivery.id)}>
                                            {opened ? '收起' : '详情'}
                                        </Button>
                                        {/*
                                          能不能重发由服务端算好（delivery.replayable）。
                                          一律显示一个可点的「重发」，点了才吃 400，等于把按钮变成陷阱。
                                        */}
                                        <Button
                                            type="text"
                                            size="xs"
                                            disabled={!delivery.replayable}
                                            title={replayHint(delivery)}
                                            loading={replayMutation.isPending}
                                            onClick={() => void replay(delivery.id)}
                                        >
                                            重发
                                        </Button>
                                    </span>
                                </div>

                                {delivery.reasonText ? (
                                    <p className="m-0 text-[12px] leading-5 text-[var(--color-text-text-error,var(--app-danger))]">{delivery.reasonText}</p>
                                ) : null}

                                {opened && item ? <DeliveryDetail webhookId={item.id} delivery={delivery} /> : null}
                            </div>
                        );
                    })}
                    </div>
                </div>
            </div>
        </RightDrawer>
    );
}
