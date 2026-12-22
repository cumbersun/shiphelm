import type { MouseEvent } from 'react';

/**
 * 无修饰键的左键单击：由站内逻辑接管（站内跳转 / 打开抽屉）；
 * ⌘/Ctrl/Shift/Alt 点击、中键等交给浏览器原生处理（新标签页 / 新窗口）。
 */
export function isPlainLeftClick(event: MouseEvent) {
    return event.button === 0 && !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey;
}
