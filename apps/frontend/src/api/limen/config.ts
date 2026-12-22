import { request } from '@/utils/request';

/**
 * Abee 前端运行时配置（GET /api/abee/config，backend 从 Nacos 读，登录即可访问）。
 *
 * hotfix/20260904-abee-assistant-isolation：limen 助手 id 原先是 Vite 构建参数
 * `VITE_CODRIVE_AGENT_LIMEN_ASSISTANT_ID` 烤进 JS 包——改一次要重新构建前端镜像，
 * 三个环境实测从未正确配置过。改为运行时从 Nacos 的 `Limen.AssistantID` 下发，
 * 与后端其它 limen 配置同源；构建参数已彻底移除，不再兜底。
 */
export interface AbeeConfig {
    limen: {
        /** Codrive 自己的 limen 助手 id；未配置时为空串（前端会打 error 并退回无助手过滤）。 */
        assistant_id: string;
        /**
         * 迁移期兼容用的旧助手 id 列表（后端按 Nacos `Limen.LegacyAssistantIDs` 下发，
         * 恒为数组）。切到 Codrive 专用助手之前的老会话，metadata.assistant_id 还停在
         * 这些旧 id 上，只按新 id 过滤会让用户"历史全没了"。为空表示迁移期结束。
         */
        legacy_assistant_ids?: string[];
    };
}

export const ABEE_CONFIG_QUERY_KEY = ['abee-config'] as const;

export async function fetchAbeeConfig(): Promise<AbeeConfig> {
    const { data } = await request.get<AbeeConfig>('/api/abee/config');
    return data;
}

/** 响应容错：缺字段/非字符串一律归一化成空串，不让上游 `.trim()` 之类炸掉。 */
export function normalizeAbeeAssistantId(config: AbeeConfig | null | undefined): string {
    const raw = config?.limen?.assistant_id;
    return typeof raw === 'string' ? raw.trim() : '';
}

/**
 * 旧助手 id 列表的响应容错：非数组、非字符串项、空白项一律丢掉，并去重、剔除与当前
 * 助手 id 相同的项。后端已经清洗过一遍，这里再兜一次——这个值会直接决定要不要多发
 * 一路网络请求，宁可少发也不能因为脏数据发出一堆无意义查询。
 */
export function normalizeAbeeLegacyAssistantIds(
    config: AbeeConfig | null | undefined,
    currentAssistantId = '',
): string[] {
    const raw = config?.limen?.legacy_assistant_ids;
    if (!Array.isArray(raw)) return [];
    const seen = new Set<string>();
    const current = currentAssistantId.trim();
    if (current) seen.add(current);
    const result: string[] = [];
    for (const item of raw) {
        if (typeof item !== 'string') continue;
        const id = item.trim();
        if (!id || seen.has(id)) continue;
        seen.add(id);
        result.push(id);
    }
    return result;
}
