import { useEffect } from 'react';
import { getAbeeIconWeekday, msUntilNextShanghaiMidnight } from './abeeIconWeekday';

/**
 * 把"今天周几"（东八区）写到 document.documentElement 的 data-weekday 属性上，
 * 驱动 index.css 里 [data-weekday='mon'] 之类的选择器切换 Abee 图标——跟现有
 * data-theme 走同一套模式：纯 DOM 属性驱动，组件自己不用订阅任何状态。
 *
 * 悬浮球是独立 BrowserWindow，每个窗口各自挂载一次 App、各自调用一次本 hook 即可：
 * 这是纯时间计算（不依赖用户可改的偏好），不需要像主题那样通过 localStorage
 * storage 事件跨窗口同步。
 *
 * 应用可能整天开着不刷新，只挂载时算一次不够——安排一个定时器在下一次东八区
 * 零点重新计算，跨天后图标自动切换，不需要用户手动刷新页面。
 *
 * T88：只靠这个定时器不够——窗口最小化/切到后台时 setTimeout 会被节流，系统休眠
 * 跨天后唤醒也可能导致这次触发被跳过或延迟，实测出现过图标停在几天前的星期没有
 * 自动切换。页面重新可见 / 窗口重新获得焦点时立即补算一次，不等定时器：这两个
 * 事件在恢复可见时几乎总会触发，比长延迟定时器可靠。
 */
export function useAbeeIconWeekdayAttribute(): void {
    useEffect(() => {
        let timeoutId: ReturnType<typeof setTimeout> | undefined;

        const applyAndScheduleNext = () => {
            if (timeoutId !== undefined) clearTimeout(timeoutId);
            document.documentElement.dataset.weekday = getAbeeIconWeekday();
            timeoutId = setTimeout(applyAndScheduleNext, msUntilNextShanghaiMidnight());
        };
        applyAndScheduleNext();

        const recomputeIfVisible = () => {
            if (document.visibilityState === 'visible') applyAndScheduleNext();
        };
        document.addEventListener('visibilitychange', recomputeIfVisible);
        window.addEventListener('focus', recomputeIfVisible);

        return () => {
            if (timeoutId !== undefined) clearTimeout(timeoutId);
            document.removeEventListener('visibilitychange', recomputeIfVisible);
            window.removeEventListener('focus', recomputeIfVisible);
        };
    }, []);
}
