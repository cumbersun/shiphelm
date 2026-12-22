import type { AbeeIconWeekday } from './abeeIconWeekday';

export type AbeeIconThemeMode = 'light' | 'dark';
export type AbeeIconAnimatedWeekday = 'mon' | 'tue' | 'wed' | 'thu' | 'fri';
export type AbeeIconAssetKey = `${AbeeIconAnimatedWeekday}-${AbeeIconThemeMode}`;

const ANIMATED_WEEKDAYS: ReadonlySet<AbeeIconWeekday> = new Set<AbeeIconWeekday>([
    'mon',
    'tue',
    'wed',
    'thu',
    'fri',
]);

/**
 * 周一到周五返回一个可用于查表的资源 key（如 'mon-light'）；周末（以及任何未
 * 识别的取值）返回 null，调用方据此回退到静态默认图。
 *
 * 故意不在这里直接 import 图片资源——真实的 webp/png 文件由 useAbeeIconSrc.ts
 * 里的映射表持有，这个文件只负责纯逻辑判断，好处是能在 node:test 下直接单测，
 * 不需要 vite 才能解析的 `@/assets/*.webp` / 路径别名。
 */
export function resolveAbeeIconAssetKey(
    weekday: AbeeIconWeekday,
    theme: AbeeIconThemeMode,
): AbeeIconAssetKey | null {
    if (!ANIMATED_WEEKDAYS.has(weekday)) return null;
    return `${weekday}-${theme}` as AbeeIconAssetKey;
}
