import type { UserWebhookDelivery } from '@/api/userWebhookApi';

/**
 * 投递行的"主语"：推的是哪一条。
 *
 * 优先 `编号 标题`（BUG-1198 超长），没编号就只标题，什么都没有（测试件、老记录）
 * 退回事件的人话名——退回而不是留空，行上至少得有个能读的东西。
 */
export function deliverySubject(d: Pick<UserWebhookDelivery, 'objectNo' | 'objectTitle' | 'eventLabel'>): string {
    const no = (d.objectNo ?? '').trim();
    const title = (d.objectTitle ?? '').trim();
    if (no && title) return `${no} ${title}`;
    if (no || title) return no || title;
    return d.eventLabel;
}
