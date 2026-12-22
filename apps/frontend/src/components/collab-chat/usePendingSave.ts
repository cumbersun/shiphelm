import { useCallback, useMemo, useRef } from 'react';

/**
 * 记住侧栏里还没落库的那次成员保存，让协作群建群 / 绑定前先等它结束。
 *
 * 成员下拉在 mousedown 关闭时就开始异步保存，紧接着的 click 才触发建群；
 * 不等保存完成，后端建群读到的还是旧成员（WI-93585）。
 */
export function usePendingSave() {
    const pendingRef = useRef<Promise<boolean> | null>(null);

    const track = useCallback((saving: Promise<boolean>) => {
        pendingRef.current = saving;
        // 结束后清掉：之前失败过的保存不该一直挡住后面的建群
        const clear = () => {
            if (pendingRef.current === saving) pendingRef.current = null;
        };
        saving.then(clear, clear);
    }, []);

    const wait = useCallback(async () => {
        try {
            return await (pendingRef.current ?? true);
        } catch {
            return false;
        }
    }, []);

    return useMemo(() => ({ track, wait }), [track, wait]);
}
