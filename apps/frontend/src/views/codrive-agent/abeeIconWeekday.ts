export type AbeeIconWeekday = 'mon' | 'tue' | 'wed' | 'thu' | 'fri' | 'weekend';

const SHANGHAI_OFFSET_MS = 8 * 60 * 60 * 1000;
const DAY_MS = 24 * 60 * 60 * 1000;

const WEEKDAY_BY_SHANGHAI_UTC_DAY: Record<number, AbeeIconWeekday> = {
    0: 'weekend',
    1: 'mon',
    2: 'tue',
    3: 'wed',
    4: 'thu',
    5: 'fri',
    6: 'weekend',
};

/**
 * 统一按东八区（部署所在时区）判断"今天周几"，不读浏览器本地时区/系统时钟设置——
 * Date.getTime() 本身是与时区无关的 UTC 毫秒数，这里手动加 8 小时再取 UTC 星期，
 * 等价于"东八区的今天"，不会受用户所在时区影响（T61 拍板：时间基准统一）。
 */
export function getAbeeIconWeekday(now: Date = new Date()): AbeeIconWeekday {
    const shanghaiTime = new Date(now.getTime() + SHANGHAI_OFFSET_MS);
    return WEEKDAY_BY_SHANGHAI_UTC_DAY[shanghaiTime.getUTCDay()];
}

/** 距离下一次东八区本地零点还有多少毫秒，用于安排跨天自动刷新（不用整分钟轮询）。 */
export function msUntilNextShanghaiMidnight(now: Date = new Date()): number {
    const shanghaiNowMs = now.getTime() + SHANGHAI_OFFSET_MS;
    const msSinceShanghaiMidnight = shanghaiNowMs % DAY_MS;
    return DAY_MS - msSinceShanghaiMidnight;
}
