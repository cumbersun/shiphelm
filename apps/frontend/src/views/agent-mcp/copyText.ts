import { showNotification } from '@gate/gate-ui';

/**
 * 复制反馈统一走 Message（DESIGN.md §6）：成功和失败同一个出口，
 * 不做「图标变对勾 + 2 秒复原」那套额外状态。
 */
export async function copyText(content: string, successMessage = '已复制'): Promise<boolean> {
    if (!content) {
        showNotification({ type: 'error', message: '没有可复制的内容' });
        return false;
    }
    try {
        if (navigator.clipboard?.writeText) {
            await navigator.clipboard.writeText(content);
            showNotification({ type: 'success', message: successMessage });
            return true;
        }
        const textArea = document.createElement('textarea');
        textArea.value = content;
        textArea.setAttribute('readonly', 'true');
        textArea.style.position = 'fixed';
        textArea.style.opacity = '0';
        document.body.appendChild(textArea);
        textArea.select();
        const copied = document.execCommand('copy');
        document.body.removeChild(textArea);
        if (!copied) throw new Error('execCommand copy failed');
        showNotification({ type: 'success', message: successMessage });
        return true;
    } catch {
        // 复制失败必须说清楚，让用户可以手动选中文本，而不是以为已经复制成功。
        showNotification({ type: 'error', message: '复制失败，请手动选择内容复制' });
        return false;
    }
}
