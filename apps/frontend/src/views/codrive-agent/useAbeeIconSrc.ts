import { useEffect, useState } from 'react';
import abeeAgentLogoUrl from '@/assets/abee-agent-logo.png';
import abeeAgentMonLightUrl from '@/assets/abee-agent-mon-light.webp';
import abeeAgentMonDarkUrl from '@/assets/abee-agent-mon-dark.webp';
import abeeAgentTueLightUrl from '@/assets/abee-agent-tue-light.webp';
import abeeAgentTueDarkUrl from '@/assets/abee-agent-tue-dark.webp';
import abeeAgentWedLightUrl from '@/assets/abee-agent-wed-light.webp';
import abeeAgentWedDarkUrl from '@/assets/abee-agent-wed-dark.webp';
import abeeAgentThuLightUrl from '@/assets/abee-agent-thu-light.webp';
import abeeAgentThuDarkUrl from '@/assets/abee-agent-thu-dark.webp';
import abeeAgentFriLightUrl from '@/assets/abee-agent-fri-light.webp';
import abeeAgentFriDarkUrl from '@/assets/abee-agent-fri-dark.webp';
import { resolveAbeeIconAssetKey, type AbeeIconAssetKey, type AbeeIconThemeMode } from './abeeIconSrc';
import type { AbeeIconWeekday } from './abeeIconWeekday';

const ASSET_URL_BY_KEY: Record<AbeeIconAssetKey, string> = {
    'mon-light': abeeAgentMonLightUrl,
    'mon-dark': abeeAgentMonDarkUrl,
    'tue-light': abeeAgentTueLightUrl,
    'tue-dark': abeeAgentTueDarkUrl,
    'wed-light': abeeAgentWedLightUrl,
    'wed-dark': abeeAgentWedDarkUrl,
    'thu-light': abeeAgentThuLightUrl,
    'thu-dark': abeeAgentThuDarkUrl,
    'fri-light': abeeAgentFriLightUrl,
    'fri-dark': abeeAgentFriDarkUrl,
};

function resolveAbeeIconSrc(weekday: AbeeIconWeekday, theme: AbeeIconThemeMode): string {
    const key = resolveAbeeIconAssetKey(weekday, theme);
    return key ? ASSET_URL_BY_KEY[key] : abeeAgentLogoUrl;
}

const WEEKDAYS: readonly AbeeIconWeekday[] = ['mon', 'tue', 'wed', 'thu', 'fri', 'weekend'];

function readWeekday(): AbeeIconWeekday {
    const value = document.documentElement.dataset.weekday;
    return (WEEKDAYS as readonly string[]).includes(value ?? '') ? (value as AbeeIconWeekday) : 'weekend';
}

function readTheme(): AbeeIconThemeMode {
    return document.documentElement.dataset.theme === 'light' ? 'light' : 'dark';
}

/**
 * 算出当前应该显示的 Abee 图标地址。
 *
 * 不用纯 CSS background-image 选择器驱动：真实 test 环境实测确认（2026-08-24，
 * Jory 现场验证）Chromium 对这批 animated WebP 作为 background-image 使用时
 * 不会播放，图标停在静止的第一帧——不是自动化测试工具后台 tab 节流的假象，是
 * 真实存在的浏览器行为限制。只有 <img src> 能正常循环播放。这里用
 * MutationObserver 订阅 data-weekday / data-theme 两个 DOM 属性的变化，代替
 * CSS 选择器计算出 src；属性本身仍然是唯一真相源（分别由
 * useAbeeIconWeekdayAttribute 和 App.tsx 的主题 effect 挂载），跨窗口同步机制
 * 不变——悬浮球等独立 BrowserWindow 各自监听自己那份 document 即可。
 */
export function useAbeeIconSrc(): string {
    const [weekday, setWeekday] = useState<AbeeIconWeekday>(() => readWeekday());
    const [theme, setTheme] = useState<AbeeIconThemeMode>(() => readTheme());

    useEffect(() => {
        const target = document.documentElement;

        const sync = () => {
            setWeekday(readWeekday());
            setTheme(readTheme());
        };
        sync();

        const observer = new MutationObserver((mutations) => {
            const relevant = mutations.some(
                (mutation) =>
                    mutation.attributeName === 'data-weekday' || mutation.attributeName === 'data-theme',
            );
            if (relevant) sync();
        });
        observer.observe(target, { attributes: true, attributeFilter: ['data-weekday', 'data-theme'] });

        return () => observer.disconnect();
    }, []);

    return resolveAbeeIconSrc(weekday, theme);
}
