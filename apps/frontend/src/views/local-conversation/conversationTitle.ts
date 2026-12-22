import { request } from '@/utils/request';
import type { Conversation } from './api';

export async function suggestConversationTitle(row: Conversation, content: string): Promise<Conversation> {
    if (row.title !== '新会话' || row.state_version !== 1) return row;
    const firstLine = content.replace(/`/g, '').trim().split(/\r?\n/)[0];
    const characters = Array.from(firstLine);
    let title = characters.length > 24 ? characters.slice(0, 24).join('') + '…' : firstLine || '图片会话';
    if (title === '新会话') title = '开始新任务';
    if (content.trim()) {
        try {
            const response = await fetch('http://127.0.0.1:18082/api/execution/v1/conversation-title', {
                method: 'POST', credentials: 'omit', signal: AbortSignal.timeout(50000),
                headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ content: Array.from(content).slice(0, 6000).join('') }),
            });
            const result = await response.json();
            const generated = result?.data?.title;
            if (response.ok && typeof generated === 'string' && generated.trim() && generated.trim() !== '新会话' && Array.from(generated.trim()).length <= 32 && !/[\n\r`]/.test(generated)) title = generated.trim();
        } catch { /* Local model failure falls back without retrying the task message. */ }
    }
    const response = await request.post(`/api/execution/conversations/${row.id}/title`, { title, state_version: row.state_version }, { skipErrorToast: true });
    return response.data as Conversation;
}
