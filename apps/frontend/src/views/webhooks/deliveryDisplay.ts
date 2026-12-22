import dayjs from 'dayjs';
import type { UserWebhookDelivery } from '@/api/userWebhookApi';

type DeliveryChangeInput = Pick<UserWebhookDelivery, 'objectStatus' | 'objectStatusText' | 'objectStatusFrom' | 'objectStatusFromText' | 'changeLines'>;

/**
 * 状态那一段的文案。
 *
 * 有变更前状态就写"从 → 到"；没有就只写当前。中文优先（平台枚举翻的），
 * 翻不出来的原值照抄——显示一个英文状态，好过编一个中文的骗人。
 */
export function deliveryStatusLine(
    d: Pick<UserWebhookDelivery, 'objectStatus' | 'objectStatusText' | 'objectStatusFrom' | 'objectStatusFromText'>,
): string {
    const to = (d.objectStatusText || d.objectStatus || '').trim();
    if (!to) return '';
    const from = (d.objectStatusFromText || d.objectStatusFrom || '').trim();
    return from ? `${from} → ${to}` : to;
}

/**
 * 时间用本地时区、人看得懂的格式。
 * 后端给的是 UTC 的 ISO 串（2026-09-15T13:26:44Z），直接铺出来和用户手表上的时间差 8 小时，
 * 排查时对不上号。解析失败原样返回，不留空。
 */
export function formatDeliveryTime(iso: string | undefined): string {
    if (!iso) return '';
    const t = dayjs(iso);
    return t.isValid() ? t.format('YYYY-MM-DD HH:mm:ss') : iso;
}

/**
 * 行上那一小段"改了什么"：有 change_lines 就取第一条（状态永远排第一），
 * 多于一条时提示还有几项；老信封没有 change_lines 就退回状态行。
 */
export function deliveryChangeSummary(d: DeliveryChangeInput): string {
    const lines = (d.changeLines ?? []).filter(Boolean);
    if (lines.length === 0) return deliveryStatusLine(d);
    return lines.length > 1 ? `${lines[0]} · 还有 ${lines.length - 1} 项` : lines[0];
}
