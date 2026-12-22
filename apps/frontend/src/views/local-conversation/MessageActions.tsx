import { Tooltip, showNotification } from '@gate/gate-ui';
import { copyText } from '@/utils/clipboard';

export function MessageActions({ content, timestamp, assistant = false, alwaysVisible = false }: { alwaysVisible?: boolean; content: string; timestamp?: string; assistant?: boolean }) {
    const date = timestamp ? new Date(timestamp) : undefined;
    const validDate = date && Number.isFinite(date.getTime()) ? date : undefined;
    const label = assistant ? '复制回复' : '复制消息';
    return <div className="cli-message-actions" data-always-visible={alwaysVisible || undefined}>
        {validDate && <time dateTime={timestamp} title={validDate.toLocaleString()}>{validDate.toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit', hour12: false })}</time>}
        {content.trim() && <Tooltip label={label}><button type="button" className="cli-message-copy" aria-label={label} onClick={async () => {
            const success = await copyText(content);
            showNotification(success ? { type: 'success', message: '已复制' } : { type: 'error', message: '复制失败' });
        }}><svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><rect x="3" y="8" width="13" height="13" rx="3" /><path d="M8 8V6a3 3 0 0 1 3-3h7a3 3 0 0 1 3 3v7a3 3 0 0 1-3 3h-2" /></svg></button></Tooltip>}
    </div>;
}
