/**
 * Codrive Agent 文案常量（产品定稿）
 * 来源：docs/agent/产品/一期/新增Codrive Agent/新增Codrive Agent.md
 */

/** 上新活动版本；换文案/二次上新时递增 */
export const AGENT_ONBOARD_CAMPAIGN_ID = '2026-07-agent-v1';

/** L1 上新引导气泡 */
export const AGENT_ONBOARD_TEXT =
    'Abee功能上新，快点击右下角悬浮球进行互动吧';

/** L2 欢迎语模板；displayName 为空时去掉中间空位 */
export function buildWelcomeText(displayName?: string | null): string {
    const name = displayName?.trim();
    return name
        ? `你好${name}，可以让我进行创建需求、查询进展、更新状态、催办等工作`
        : '你好，可以让我进行创建需求、查询进展、更新状态、催办等工作';
}

/** L3 Composer placeholder */
export const AGENT_COMPOSER_PLACEHOLDER = '输入消息… Enter 发送 · Shift+Enter 换行';

/** L3 发送按钮 tip */
export const AGENT_ENTER_SEND_TIP = 'Enter 发送';

/** Overlay 标题 */
export const AGENT_BRAND_TITLE = 'Abee';

/** 本地欢迎块 id 前缀（不进服务端历史） */
export const LOCAL_WELCOME_ID_PREFIX = 'local_welcome_';

/** 消息展示侧长文折叠阈值（字） */
export const AGENT_LONG_TEXT_COLLAPSE_CHARS = 300;

/** waiting_user 时 Composer 提示 */
export const AGENT_COMPOSER_WAITING_HINT =
    '当前回复将用于确认、取消、修改或补充';

/** 本地推荐 Chips（D3 静态；后续合并服务端 chips 事件） */
export type LocalAgentChip = {
    key: string;
    label: string;
    /** 点击后作为发送文本 */
    text: string;
    /** 视觉强调 */
    kind?: 'primary' | 'secondary' | 'danger' | 'question';
    /** 服务端配置的目标 Skill；存在时点击应携带 chip trigger。 */
    skill?: string;
    actionType?: string;
    payload?: Record<string, unknown>;
};

export const LOCAL_AGENT_CHIPS: LocalAgentChip[] = [
    { key: 'query_progress', label: '查询进展', text: '查询进展' },
    { key: 'create_requirement', label: '创建需求', text: '创建一条需求' },
    { key: 'urge', label: '催办', text: '催办一下' },
];

/** 确认语义文本（走 messages:stream，非独立 API） */
export const AGENT_CONFIRM_SEND_TEXT = '确认';
export const AGENT_CANCEL_SEND_TEXT = '取消';

export const AGENT_CONFIRM_CHIP_LABEL = '确认执行';
export const AGENT_CANCEL_CHIP_LABEL = '取消';

/** 确认块过期提示 */
export const AGENT_CONFIRM_EXPIRED_HINT =
    '确认已过期，请重新描述操作后再确认';

/** 队列相关文案 */
export const AGENT_QUEUE_HINT =
    '回复生成中：发送将加入队列，结束后自动发出';
