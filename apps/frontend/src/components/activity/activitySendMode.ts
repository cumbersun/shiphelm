import { useSyncExternalStore } from 'react';

export type ActivitySendMode = 'enter' | 'mod-enter';
const STORAGE_KEY = 'activity-send-mode';
const CHANGE_EVENT = 'activity-send-mode-change';
let fallback: ActivitySendMode = 'mod-enter';

function readSendMode(): ActivitySendMode {
    try {
        return localStorage.getItem(STORAGE_KEY) === 'enter' ? 'enter' : 'mod-enter';
    } catch {
        return fallback;
    }
}

function subscribe(onChange: () => void) {
    const onStorage = (event: StorageEvent) => {
        if (event.key === STORAGE_KEY || event.key === null) onChange();
    };
    window.addEventListener(CHANGE_EVENT, onChange);
    window.addEventListener('storage', onStorage);
    return () => {
        window.removeEventListener(CHANGE_EVENT, onChange);
        window.removeEventListener('storage', onStorage);
    };
}

function setSendMode(mode: ActivitySendMode) {
    fallback = mode;
    try { localStorage.setItem(STORAGE_KEY, mode); } catch { /* 无存储权限时仍在本页同步。 */ }
    window.dispatchEvent(new Event(CHANGE_EVENT));
}

/** 主评论和所有回复共用发送偏好；不绑定草稿或对象。 */
export function useActivitySendMode() {
    return [useSyncExternalStore(subscribe, readSendMode, () => 'mod-enter' as const), setSendMode] as const;
}
