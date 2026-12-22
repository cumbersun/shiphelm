import type { UserWebhookEvent } from '@/api/userWebhookApi';

/**
 * 事件目录的搜索过滤。
 *
 * 抽成纯函数是为了能单独测：搜索是这一页最高频的操作，
 * 而"搜了没结果"和"搜错字段"在界面上长得一模一样。
 *
 * 匹配范围：机器名、人话说法、说明、领域、动作。
 * 顺序沿用服务端给的（按事件名排序），不按相关度重排——
 * 重排会让同一个关键词每次搜出来的顺序不一样，反而难找。
 */
export function filterEvents(events: UserWebhookEvent[], keyword: string): UserWebhookEvent[] {
    const normalized = keyword.trim().toLowerCase();
    if (!normalized) return events;
    return events.filter((event) =>
        [event.type, event.label, event.hint ?? '', event.domain, event.action]
            .some((field) => field.toLowerCase().includes(normalized)),
    );
}

/** 按领域分组，组内保持原顺序。用于编辑抽屉里"按对象整组勾选"。 */
export function groupEventsByDomain(events: UserWebhookEvent[]): Array<{ domain: string; events: UserWebhookEvent[] }> {
    const order: string[] = [];
    const buckets = new Map<string, UserWebhookEvent[]>();
    events.forEach((event) => {
        const key = event.domain || '其他';
        if (!buckets.has(key)) {
            buckets.set(key, []);
            order.push(key);
        }
        buckets.get(key)!.push(event);
    });
    return order.map((domain) => ({ domain, events: buckets.get(domain)! }));
}
