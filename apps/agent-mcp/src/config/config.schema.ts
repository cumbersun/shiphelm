import { z } from 'zod';

const backendApiUrl = z.string().url().superRefine((value, context) => {
    const parsed = new URL(value);
    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
        context.addIssue({ code: z.ZodIssueCode.custom, message: 'must use http or https' });
    }
    if (parsed.username || parsed.password) {
        context.addIssue({ code: z.ZodIssueCode.custom, message: 'must not contain credentials' });
    }
    if (parsed.pathname !== '/' || parsed.search || parsed.hash) {
        context.addIssue({ code: z.ZodIssueCode.custom, message: 'must be an origin without path, query, or hash' });
    }
}).transform((value) => new URL(value).origin);

const commaSeparatedValues = z.string().transform((value) => (
    [...new Set(value.split(',').map((item) => item.trim()).filter(Boolean))]
));

/** 环境变量 Schema（启动时校验）。 */
export const configSchema = z.object({
    PORT: z.coerce.number().int().positive().default(3200),
    NODE_ENV: z.enum(['development', 'test', 'pre','production']).default('development'),

    BACKEND_API_URL: backendApiUrl.default('http://127.0.0.1:3460'),
    BACKEND_TIMEOUT_MS: z.coerce.number().int().positive().default(10_000),
    BACKEND_MAX_RESPONSE_BYTES: z.coerce.number().int().positive().max(100 * 1024 * 1024).default(10 * 1024 * 1024),
    BACKEND_MCP_SERVICE_TOKEN: z.string().default(''),

    MCP_SERVER_NAME: z.string().default('gateai-aicp-agent-mcp'),
    MCP_SERVER_VERSION: z.string().default('0.1.0'),
    MCP_ALLOWED_ORIGINS: commaSeparatedValues.default(''),
    MCP_MAX_RESPONSE_BYTES: z.coerce.number().int().min(1024).max(100 * 1024 * 1024).default(10 * 1024 * 1024),
    MCP_RATE_LIMIT_WINDOW_MS: z.coerce.number().int().positive().default(60_000),
    MCP_RATE_LIMIT_MAX_REQUESTS: z.coerce.number().int().positive().default(120),
    MCP_RATE_LIMIT_GLOBAL_MAX_REQUESTS: z.coerce.number().int().positive().default(2_000),
    MCP_RATE_LIMIT_MAX_KEYS: z.coerce.number().int().positive().max(1_000_000).default(20_000),
    MCP_MAX_BATCH_SIZE: z.coerce.number().int().positive().max(100).default(20),
    MCP_AUTH_CACHE_TTL_MS: z.coerce.number().int().min(0).max(60_000).default(5_000),
    MCP_MAX_IN_FLIGHT_REQUESTS: z.coerce.number().int().positive().max(10_000).default(64),
    // 关闭 transport/server 的兜底超时。它们当前实现是同步的、挂不住，这里是防未来
    // SDK 改成异步后又把 release 卡在 finally 里（2026-09-20 生产槽位泄漏的同类风险）。
    MCP_TRANSPORT_CLOSE_TIMEOUT_MS: z.coerce.number().int().min(0).max(60_000).default(5_000),
    /**
     * 是否提供 `GET /mcp` 这条**服务端主动推送**的常驻 SSE 通道；**默认关闭**。
     *
     * 关掉的理由不是省资源,是**我们根本没有东西要推**:transport 配的是
     * `sessionIdGenerator: undefined`(无状态) + `enableJsonResponse: true`,
     * 工具调用结果在 POST 响应体里就回完了;全仓搜过,没有任何
     * notification / elicitation / sampling / progress 的发送点。
     * 也就是说这条通道对我们**一个字节都不传**,客户端却会一直挂着它。
     *
     * 关闭后按 MCP 规范对 GET 回 `405 Method Not Allowed` + `Allow: POST`
     * ——这正是 SDK 自带的 JSON-response 模式示例的做法。客户端按规范不会重试,
     * 于是回到"要用就连、调完就断"的正常形态。
     *
     * 留这个开关是为了出问题能一秒回滚,不是为了让人随便开。
     */
    // 不用 z.coerce.boolean()：它把字符串 "false" 也变成 true，等于关不掉。照 MCP_LOG_START_EVENTS 的写法。
    MCP_SSE_STREAM_ENABLED: z.enum(['true', 'false'])
        .default('false')
        .transform((value) => value === 'true'),
    /**
     * 常驻 SSE 通道的**独立**上限,只在上面那个开关打开时才有意义。
     *
     * 独立的原因见 `McpConcurrencyService.acquire` 的注释:它和
     * `MCP_MAX_IN_FLIGHT_REQUESTS` 保护的**不是同一件事**,混用会把
     * "同时能处理多少请求"压成"最多几个人开着客户端"。
     */
    MCP_MAX_SSE_STREAMS: z.coerce.number().int().positive().max(100_000).default(512),
    /**
     * SSE 长连接的 TCP keepalive 空闲时长；**0 = 关闭**（回到系统默认的 2 小时）。
     *
     * 解决的是"半开连接永远不还槽位"：客户端进程被杀会发 FIN，响应的 'close' 立刻触发、
     * 槽位正常归还；但笔记本合盖、VPN 断、NAT 表项过期这些情况**不发 FIN**，socket 停在
     * 半开状态，'close' 永远不来，那一格就占到 pod 重启为止。开了 keepalive 之后由内核
     * 发探测包，对端没了就把 socket 判死并触发 'close'，回到已有的归还路径上。
     *
     * 刻意不走"往 SSE 流里写心跳帧"那条路：那会插进 SDK 正在写的事件中间，有劈开事件的
     * 风险；TCP 层探测对协议字节流零影响。
     */
    MCP_SSE_KEEPALIVE_MS: z.coerce.number().int().min(0).max(3_600_000).default(60_000),
    // 槽位占用超过这个时长就打 warn：正常请求远达不到，持续出现即说明又有泄漏。
    MCP_IN_FLIGHT_STALE_MS: z.coerce.number().int().min(0).max(3_600_000).default(600_000),
    // 指标快照打日志的间隔；0 = 关闭。一天 288 行，相对该服务的日志量可忽略。
    MCP_METRICS_SNAPSHOT_INTERVAL_MS: z.coerce.number().int().min(0).max(3_600_000).default(300_000),
    /**
     * 单个工具执行的超时；**默认 0 = 不中止,只观测**。
     *
     * 机制先落地、阈值后定：现在没有工具耗时的 p95/p99 数据，凭感觉拍一个数
     * 要么形同虚设、要么砍掉正常的慢工具。等 MCP_TOOL_SLOW_MS 的 warn 攒够一周，
     * 用实测分位数把这个值调上去即可生效，**不需要改代码、不需要再发一次版**。
     *
     * 注意超时只能让调用方拿到明确错误并让出槽位，**中止不了已经跑起来的工具体**
     * （工具不一定尊重 AbortSignal）——和 2026-09-20 槽位泄漏是同源限制。
     */
    MCP_TOOL_TIMEOUT_MS: z.coerce.number().int().min(0).max(600_000).default(0),
    // 工具执行超过这个时长就打一条 warn（不改变行为），用来攒定阈值要用的分位数。
    MCP_TOOL_SLOW_MS: z.coerce.number().int().min(0).max(600_000).default(30_000),
    MCP_LOG_START_EVENTS: z.enum(['true', 'false'])
        .default('false')
        .transform((value) => value === 'true'),

    /** T29 写前确认门禁的签名密钥。**留空则门禁不启用**（行为退回改动前：模型自觉确认）——
     * 与 T32 同一条口径，配置没下发时不该把所有写操作全挂掉。多副本部署时各副本必须配同一个值，
     * 否则 A 副本签发的确认票到 B 副本会验签失败。 */
    MCP_WRITE_CONFIRM_SECRET: z.string().default(''),
    /** 确认票有效期。过期后模型必须重新走一遍"出卡→用户确认"，不能拿旧票续行。 */
    MCP_WRITE_CONFIRM_TTL_MS: z.coerce.number().int().positive().max(24 * 60 * 60 * 1000).default(30 * 60 * 1000),
    /** 一条预授权可核销的写入次数上限（含首次确认执行的那一次）。有效期沿用 MCP_WRITE_CONFIRM_TTL_MS。 */
    MCP_PREAUTH_GRANT_MAX_USES: z.coerce.number().int().positive().max(1000).default(20),

    /** Bug 等富文本 description 里 <img src> 允许的可信域名，逗号分隔。
     *
     * 2026-09-24（REQ-5209）起这是白名单的**唯一**来源——代码内置默认值已清空
     * （见 sanitize-description-html.ts 的沿革注释）。每个环境填本环境图床域名，
     * 即 ImageBed.PublicURLTemplate 对应的 host。
     *
     * 留空 = 剥掉描述里的所有 <img>。agent-mcp 只读 env 不读 Nacos，这一项要配在
     * Nimbus 的分组配置里；配错地方等于没配，启动时会打一条 warn 提示。 */
    TRUSTED_MATERIAL_IMAGE_HOSTS: commaSeparatedValues.default(''),
}).superRefine((config, context) => {
    if (config.NODE_ENV === 'production' && config.BACKEND_MCP_SERVICE_TOKEN.trim() === '') {
        context.addIssue({
            code: z.ZodIssueCode.custom,
            path: ['BACKEND_MCP_SERVICE_TOKEN'],
            message: 'production 环境必须配置 BACKEND_MCP_SERVICE_TOKEN',
        });
    }
    if (config.MCP_RATE_LIMIT_GLOBAL_MAX_REQUESTS < config.MCP_RATE_LIMIT_MAX_REQUESTS) {
        context.addIssue({
            code: z.ZodIssueCode.custom,
            path: ['MCP_RATE_LIMIT_GLOBAL_MAX_REQUESTS'],
            message: 'global request limit must be greater than or equal to the per-credential limit',
        });
    }
    if (config.MCP_MAX_BATCH_SIZE > config.MCP_RATE_LIMIT_MAX_REQUESTS) {
        context.addIssue({
            code: z.ZodIssueCode.custom,
            path: ['MCP_MAX_BATCH_SIZE'],
            message: 'batch size must not exceed the per-credential request limit',
        });
    }
});

export type AppConfig = z.infer<typeof configSchema>;

export function validateConfig(raw: Record<string, unknown>): AppConfig {
  return configSchema.parse(raw);
}
