import type { MouseEvent } from 'react';
import { isPlainLeftClick } from '@/utils/linkClick';

/**
 * 侧栏菜单是真实链接：普通左键走站内跳转；⌘/Ctrl/Shift 点击、中键等交给浏览器原生处理（新标签页 / 新窗口）。
 */
export function handleSidebarLinkClick(event: MouseEvent<HTMLAnchorElement>, onNavigate: () => void) {
    if (!isPlainLeftClick(event)) return;
    event.preventDefault();
    onNavigate();
}
