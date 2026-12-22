/**
 * Webhook 页面的文案。
 *
 * 2026-09-15 产品收窄（D21）：**面向开发者**，对标 GitLab 的 webhook 设置页——
 * 平台只负责把事件推过去，要不要处理、怎么过滤由消费者用代码决定。
 * 所以这一版的文案不再有"零基础三分钟走通"的包袱，改成对写代码的人说话：
 * 精确、直接、该出现的术语就出现，但每个术语仍给一句话解释。
 */

export const WEBHOOK_PAGE_TITLE = 'Webhook';

/** 页面顶部灰底说明块。 */
export const WEBHOOK_PAGE_INTRO =
    '当订阅的事件发生时，Codrive 会通过 HTTP POST 将 JSON 数据发送至你配置的接收地址，由接收服务解析并按需过滤。';

/**
 * 限额与推送范围。排在介绍语下面**另起一行、左对齐**——原来靠右挂在角上，
 * 读的人第一眼看不到，而"只推送与你相关的对象"是决定要不要订阅的关键前提。
 * 「相关」的口径与后端 IsRequirementRelatedParty / IsBugRelatedParty 一致，
 * 这里只点到为止，完整口径在「开发者说明」。
 */
export const WEBHOOK_PAGE_INTRO_LIMIT_HINT =
    '每人最多可创建 3 个 Webhook。推送范围包括你创建、负责或参与的需求，你创建、负责或关注的 Bug，以及上述对象下的节点、工作项、任务与产物；仅具备查看权限的对象不在推送范围内。';

/** 空状态。 */
export const WEBHOOK_EMPTY_TITLE = '还没有 Webhook';
export const WEBHOOK_EMPTY_DESC =
    '填一个名字和接收地址就能建。建好之后再选要订阅哪些事件——新建时默认一个都不订阅，不会有任何推送。';

/** 新建对话框。 */
export const CREATE_DIALOG_TITLE = '新建 Webhook';
export const NAME_LABEL = '名称';
export const NAME_PLACEHOLDER = '例如：订单系统同步';
export const URL_LABEL = '接收地址（URL）';
export const URL_PLACEHOLDER = 'https://your-system.example.com/codrive-hook';
export const URL_HINT = '必须为完整的 http(s) 地址。Codrive 将向该地址发送 POST 请求，请求体为事件 JSON。';
export const CREATE_EVENTS_NOTE =
    '创建后默认不订阅任何事件，不会产生推送。创建完成后，在列表中打开该 Webhook 勾选需要订阅的事件。';
export const CREATE_SECRET_NOTE =
    '保存后将生成签名密钥并仅展示一次，用于校验请求确实来自 Codrive 且未被篡改。关闭后无法再次查看，请妥善保存。';

/** 编辑抽屉。 */
export const EDIT_DRAWER_TITLE = '编辑 Webhook';
export const EDIT_EVENTS_LABEL = '订阅的事件';
export const EDIT_EVENTS_HINT =
    '已勾选的事件发生时，Codrive 将向接收地址发送 POST 请求；未勾选任何事件时不会产生推送。';
export const EDIT_EVENTS_SEARCH_PLACEHOLDER = '搜索事件名称或说明';

/** 事件目录页签。 */
export const EVENT_CATALOG_INTRO =
    '以下为平台支持的全部事件。点击任意事件可查看触发时机与请求体结构。';
export const EVENT_CATALOG_SEARCH_PLACEHOLDER = '搜索事件名称或说明';

/** 列表行上的操作。 */
export const ACTION_TEST = '发送测试';
export const ACTION_EDIT = '编辑';
export const ACTION_PAUSE = '暂停';
export const ACTION_ENABLE = '启用';
export const ACTION_RESUME = '恢复';
export const ACTION_DELIVERIES = '投递记录';
export const ACTION_ROTATE = '重新生成密钥';
export const ACTION_DELETE = '删除';

export const DELETE_CONFIRM_TITLE = '删除该 Webhook？';
export const DELETE_CONFIRM_DESC = '删除后将停止推送，相关投递记录一并删除。此操作不可撤销。';

/** 满额时「新建」按钮的悬停说明。 */
export function limitReachedHint(limit: number) {
    return `已达上限（${limit} 个），请删除后再创建`;
}

/**
 * 事件订阅数的说法。
 *
 * 一定要带"事件"两个字：光一个 "0/36" 没人知道是什么的比例（Q6 明确要求
 * 让人一眼看懂）。0 的时候文案本身就说清楚后果——不推送。
 */
export function eventCountLabel(selected: number, total: number) {
    return selected === 0 ? `未订阅事件 0/${total}` : `已订阅 ${selected}/${total} 事件`;
}

export const DEVELOPER_TAB_LABEL = '开发者说明';
export const EVENT_CATALOG_TAB_LABEL = '事件';
export const MY_WEBHOOKS_TAB_LABEL = '我的';

/** 输出格式（C′）：平台只管推、不替你过滤，但"推给程序"和"推给人"需要不同的包装。 */
export const FORMAT_LABEL = '输出格式';

export const FORMAT_OPTIONS = {
    raw: {
        title: '原始 JSON',
        hint: '按事件原始结构以 JSON 发送至接收服务，不做任何转换。适用于自行编写消费代码的场景。',
    },
    lark: {
        title: 'Lark 群消息',
        // 2026-09-16 A10 验收结论：lark-bot 变换只发 {msg_type, content}，不带 Lark 自定义机器人
        // 「签名校验」要求的 timestamp / sign 字段。开了校验 Lark 会直接拒收，而且用户只会看到
        // 群里没消息——所以必须在选格式的当下就说清楚，不能只写在开发者说明里。
        hint: '转换为 Lark 群机器人消息格式后发送。填写 Lark 群机器人地址时自动选中。注意：请勿在群机器人安全设置中启用「签名校验」，否则推送将被 Lark 拒收；如需限制来源，请使用「自定义关键词」或「IP 白名单」。',
    },
} as const;

export const FORMAT_LARK_URL_MISMATCH =
    '当前地址不是 Lark 群机器人地址，按 Lark 消息格式发送可能被拒收。';

export const CREATE_LARK_DETECTED =
    '已识别为 Lark 群机器人地址，将按 Lark 群消息格式推送（创建后可在编辑中修改）。';

/** 列表行上的格式标签。只在非默认（Lark）时显示，避免每行都挂一个没信息量的「原始 JSON」。 */
export const FORMAT_BADGE_LARK = 'Lark 消息';
