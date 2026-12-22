import { afterEach, expect, test, vi } from 'vitest';
import { suggestConversationTitle } from './conversationTitle';
import type { Conversation } from './api';

const api = vi.hoisted(() => ({ post: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: api }));
afterEach(() => { vi.resetAllMocks(); vi.unstubAllGlobals(); });
const row = { id: 'c', title: '新会话', state_version: 1 } as Conversation;

test('unavailable Codex falls back to a bounded title without retrying task creation', async () => {
    const fetchLocal = vi.fn().mockRejectedValue(new Error('offline'));
    vi.stubGlobal('fetch', fetchLocal);
    api.post.mockResolvedValue({ data: { ...row, title: 'fallback', state_version: 2 } });
    await suggestConversationTitle(row, '`' + '优化输入框和会话记录布局'.repeat(8) + '`\n补充说明');
    const [url, payload] = api.post.mock.calls[0];
    expect(url).toBe('/api/execution/conversations/c/title');
    expect(Array.from(payload.title)).toHaveLength(25);
    expect(payload.title).not.toMatch(/[\n`]/);
    expect(payload.state_version).toBe(1);
    expect(fetchLocal).toHaveBeenCalledTimes(1);
    expect(api.post).toHaveBeenCalledTimes(1);
});

test('manually named or changed conversations never request automatic naming', async () => {
    const fetchLocal = vi.fn();
    vi.stubGlobal('fetch', fetchLocal);
    await suggestConversationTitle({ ...row, title: '手动标题' }, '内容');
    await suggestConversationTitle({ ...row, state_version: 2 }, '内容');
    expect(fetchLocal).not.toHaveBeenCalled();
    expect(api.post).not.toHaveBeenCalled();
});

test('image-only first input uses a local fallback without invoking Codex', async () => {
    const fetchLocal = vi.fn();
    vi.stubGlobal('fetch', fetchLocal);
    api.post.mockResolvedValue({ data: row });
    await suggestConversationTitle(row, '');
    expect(fetchLocal).not.toHaveBeenCalled();
    expect(api.post.mock.calls[0][1].title).toBe('图片会话');
});
