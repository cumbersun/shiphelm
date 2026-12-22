/**
 * Codrive Agent 开关与联调运行时配置
 *
 * | 变量 | 作用 |
 * |------|------|
 * | VITE_CODRIVE_AGENT_ENABLED | false/0 关闭入口；默认开 |
 * | （已移除）VITE_CODRIVE_AGENT_LIMEN_ASSISTANT_ID | limen 助手 id 改由后端 GET /api/abee/config 从 Nacos `Limen.AssistantID` 下发（见 api/limen/config.ts），不再是构建参数 |
 * | VITE_CODRIVE_AGENT_LIMEN_MODEL_NAME | limen 每次请求需显式传 configurable.model_name，不传会退到不稳定的 auto 别名 |
 * | VITE_CODRIVE_AGENT_LIMEN_EXPERT_KEY | T7：limen 专家 key（如 codrive_abee）；非空时每轮携带 configurable.expert_mode，未配置时维持现状走助手 |
 */

import type { LimenEntry } from './LimenThreadStreamContext';

export function isCodriveAgentEnabled(): boolean {
    const v = import.meta.env.VITE_CODRIVE_AGENT_ENABLED;
    if (v === 'false' || v === '0') return false;
    return true;
}

/** 旧 UI 仍在历史源码中，但其入口已经移除。 */
export function isCodriveAgentMockEnabled(): boolean {
    return false;
}

/** 旧引导气泡随旧 UI 下线。 */
export function isAgentOnboardFeatureEnabled(): boolean {
    return false;
}

/** 当前入口仅有全局开关和 Limen 对话链路。 */
export function getCodriveAgentRuntimeConfig(): { enabled: boolean; mode: 'live' | 'disabled' } {
    const enabled = isCodriveAgentEnabled();
    return { enabled, mode: enabled ? 'live' : 'disabled' };
}

/**
 * Abee 会话的两层隔离（hotfix/20260904-abee-assistant-isolation）：
 * - `assistant_id` 隔离**业务**：Abee ↔ 需求分析等别的业务。由 run 提交时服务端盖章，
 *   前端用的 id 来自后端 GET /api/abee/config（Nacos `Limen.AssistantID`，见
 *   api/limen/config.ts），由 LimenThreadStreamProvider 统一拉取后下发给各处；
 *   构建参数 VITE_CODRIVE_AGENT_LIMEN_ASSISTANT_ID 已移除，不再兜底。
 * - `create_source` 隔离同一业务下的**入口**：悬浮窗 ↔ 评论区。建 thread 后 PATCH 写入。
 *
 * limen 服务端 `threads.search` 的 metadata 过滤白名单只有 `create_source` 与
 * `assistant_id` 两个字段（thread_service.py 的 _append_create_source_filter），其余字段
 * 传了会被静默忽略、照样返回全量——所以入口标必须落在 `create_source` 上，不能另造字段
 * （F26b 的 `entry` 就不在白名单，只能前端筛，这才是当时"服务端过滤不生效"的真实边界）。
 */
export const LIMEN_CREATE_SOURCE_PREFIX = 'codrive-abee-';

/** 入口 → `metadata.create_source` 取值。集中一处，各调用方不各拼各的字符串。 */
export function getLimenCreateSource(entry: LimenEntry): string {
    return `${LIMEN_CREATE_SOURCE_PREFIX}${entry.trim()}`;
}

/**
 * 每轮必须显式下发的模型名——不传会退到 auto 别名（不稳定，方案里明确规避），
 * 而且 `Limen.Token` 绑定了允许的模型名单（`gateway-codriveAbee-*`），带错会 403。
 *
 * 2026-09-20 改 pro → flash：**limen 不看这个值**，实际用哪个模型由 limen 侧
 * `codrive_abee` 专家的配置决定（实测 metadata 写 -pro，而每轮
 * `response_metadata.model_name` 是 `deepseek-v4-flash-202605`）。这里写 -pro 只会让
 * 线程 metadata 与实际跑的模型对不上，排查时误导人；两个名字都在 Abee 白名单里，
 * 改成 flash 与专家配置口径一致。
 */
export function getLimenModelName(): string {
    const v = (import.meta.env.VITE_CODRIVE_AGENT_LIMEN_MODEL_NAME as string | undefined)?.trim();
    return v || 'gateway-codriveAbee-deepseek-v4-flash';
}

/**
 * T7：limen 专家 key（实测参数名见 configurable.expert_mode，取数组首元素）。
 * 留为配置项，不硬编码；为空时不下发该字段，维持切换前的助手调用行为。
 */
export function getLimenExpertKey(): string {
    return (
        (import.meta.env.VITE_CODRIVE_AGENT_LIMEN_EXPERT_KEY as string | undefined)?.trim() ?? ''
    );
}
