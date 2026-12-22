import type { AgentUserMention } from '@/api/codriveAgentTypes';

/**
 * T9-A5 修复：@提及的结构化信息随消息携带。
 * 旧编排层有独立的 mentions 协议字段；limen 是纯消息协议，没有对应字段——
 * 与 T5 的 <page_context> 同构，把被@人员的准确 ID 作为定界文本块附在消息
 * 尾部，模型直接使用块内 id，不再靠 user.search 按名字猜（重名/模糊会错，
 * 还多一轮工具调用）。limen / 后端零改动。
 */

const MENTIONS_BLOCK_RE = /\n?<mentions>.*?<\/mentions>/gs;

/** 附加块只带模型需要的三个字段，避免把整个前端对象序列化进去。 */
export function formatMentionsBlock(mentions: AgentUserMention[]): string {
    if (mentions.length === 0) return '';
    const payload = mentions.map((m) => ({ id: m.id, user_key: m.user_key, label: m.label }));
    return `\n<mentions>${JSON.stringify(payload)}</mentions>`;
}

/** UI 回显（用户气泡/历史标题）时剥掉该块——模型要看，用户不用看。 */
export function stripMentionsBlock(text: string): string {
    return text.replace(MENTIONS_BLOCK_RE, '');
}
