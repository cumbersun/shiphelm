import type { ReactNode } from 'react';
import { Disclosure } from '@/components/ui/disclosure';
import { ScrollArea } from '@/components/ui/scroll-area';
import type { Expert } from './types';

/** Read-only integration guide; every credential stays a placeholder resolved from Nacos. */
export function ExpertUsage({expert, current}: {expert: string; current?: Expert}) {
    const state = current?.lifecycle?.state === 'archived' ? '已归档，调用返回 409 EXPERT_ARCHIVED'
        : current?.lifecycle?.state === 'disabled' ? '已停用，调用返回 409 EXPERT_DISABLED'
            : current?.active ? '已启用，持有服务令牌的后端调用方可直接调用'
                : '尚未在当前环境生效，调用返回 422 EXPERT_RELEASE_UNAVAILABLE';
    const key = JSON.stringify(expert);
    const goExample = `client, err := larkabee.NewServerClient(larkabee.ServerClientConfig{
\tBaseURL:     conf.Limen.BaseURL,
\tAssistantID: conf.Limen.AssistantID,
\tLimenToken:  conf.Limen.Token,
\tModelName:   conf.Limen.ModelName,
\tExpertKey:   conf.Limen.<专家配置项>, // Nacos 中填写 ${key}
\tSpaceID:     spaceID,                  // 可选，空间 UUID
}, nil)
if err != nil {
\treturn err
}
userID, err := logic.GetUserIDFromCtx(ctx)
if err != nil {
\treturn err
}
reply, _, err := client.AskWithSnapshot(ctx, larkabee.AskInput{
\tPrompt:       "<本轮问题>",
\tUserID:       userID,
\tSessionToken: limenproxy.ResolveCodriveToken(r, <debugToken>, <cookieName>),
})
var limenErr *larkabee.LimenHTTPError
if errors.As(err, &limenErr) {
\t// limenErr.Status、limenErr.Code，例如 403 ACTOR_OR_SPACE_DENIED
}`;
    const threadExample = `POST {BaseURL}/limen/api/v1/threads
Content-Type: application/json
X-Limen-Token: <Limen.Token>
X-Gate-User-Id: <用户 UUID>

{"metadata":{"source":"abee","entry":"lark","create_source":"codrive-abee-lark"}}

→ 200 {"thread_id":"<thread_id>", ...}`;
    const runExample = `POST {BaseURL}/limen/api/v1/threads/{thread_id}/runs/stream
Content-Type: application/json
Accept: text/event-stream
X-Limen-Token: <Limen.Token>
X-Gate-User-Id: <用户 UUID>
X-Limen-Codrive-Token: <用户 Codrive 令牌>
X-Limen-Codrive-Space-Id: <空间 UUID>

${JSON.stringify({
        assistant_id: '<AssistantID>',
        input: {messages: [{type: 'human', content: '<本轮问题>'}]},
        config: {configurable: {expert_mode: [expert], model_name: '<可选，Limen.ModelName>', title_enabled: false, suggestions_enabled: false}},
        stream_mode: ['values'],
        on_disconnect: 'cancel',
    }, null, 2)}`;
    const streamExample = `event: values
data: {"messages":[{"type":"human","content":"<本轮问题>"},{"type":"ai","content":"<答案>"}]}

event: end
data: null`;
    return <div className="max-w-3xl space-y-8">
        <p className="muted-text text-body">后端服务通过 Limen 接口调用此专家。示例已填入当前专家标识 <code>{expert}</code>；地址、令牌等均为占位符，取值以 Nacos 配置为准，不在代码中写死。</p>

        <Section title="何时可调用">
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-2 text-body">
                <dt className="muted-text">专家标识</dt><dd className="break-all"><code>{expert}</code></dd>
                <dt className="muted-text">当前状态</dt><dd>{state}</dd>
            </dl>
            <p className="muted-text text-caption">专家在控制台发布并启用后即可调用，无需修改 Nacos 专家名单，也无需重启服务。状态按控制台当前目录显示。</p>
        </Section>

        <Section title="推荐方式：Codrive 后端 ServerClient">
            <p className="text-body">使用 <code>larkabee.NewServerClient</code> 创建客户端：<code>AskWithSnapshot</code> 一次性运行并返回最终快照；<code>Ask</code> 返回最终答案；<code>AskStream</code> 逐段回调答案。</p>
            <Fields rows={[
                ['BaseURL', '必填', 'Limen 网关地址，取 Nacos Limen.BaseURL。'],
                ['AssistantID', '必填', 'Codrive 的 Limen 助手 ID，取 Nacos Limen.AssistantID。'],
                ['LimenToken', '必填', '服务令牌，取 Nacos Limen.Token，随请求以 X-Limen-Token 发送。'],
                ['ExpertKey', '必填', <>当前专家填 <code>{expert}</code>；建议为该专家单独设置 Nacos 配置项。</>],
                ['ModelName', '可选', '取 Nacos Limen.ModelName；留空时使用客户端内置默认模型名，须与部署可用模型一致，否则返回 422 MODEL_NOT_MAPPED。'],
                ['SpaceID', '可选', '空间 UUID，格式不合法时创建客户端失败；在客户端级别生效，不同空间需分别创建客户端。'],
                ['CancelOnDisconnect / RunBudget', '可选', '调用方断开时取消运行；设置 RunBudget 时 CancelOnDisconnect 必须为 true。'],
                ['TextExpertKey', '可选', '本轮没有附件时改用的专家。'],
            ]}/>
            <p className="muted-text text-caption">AskInput：Prompt 必填，作为唯一一条 human 消息发送；UserID、SessionToken 见下方身份说明；需要 JSON 输出时设置 StructuredOutput，可配合 OutputExample 给出结构示例；带附件时把 /uploads 返回的对象放入 Files。AskWithSnapshot 不能携带 ConversationID 或 Reset。</p>
            <Disclosure title="Go 调用示例"><pre className="harness-code my-3">{goExample}</pre></Disclosure>
        </Section>

        <Section title="身份与空间">
            <p className="text-body">ISH 依次校验三项：服务令牌、发起用户、空间。</p>
            <Fields rows={[
                ['服务令牌', '全部请求', 'X-Limen-Token 不匹配时返回 401 UNAUTHORIZED。'],
                ['登录用户发起', '推荐', 'UserID 为 Codrive 用户 UUID（logic.GetUserIDFromCtx），SessionToken 为该用户的 Codrive 令牌（limenproxy.ResolveCodriveToken），SpaceID 为空间 UUID。服务身份需开启 trustLegacyCodriveScope；任意 Codrive 空间均可放行，审计记录真实发起人。'],
                ['固定服务账号', '后台 / 系统调用', '没有登录用户时，需在 ISH 服务身份的 Nacos 配置中把该账号登记到 users，并逐个登记允许的空间到 spaces；每新增一个空间都要修改 Nacos。'],
            ]}/>
            <p className="muted-text text-caption">用户或空间不满足上述条件时返回 403 ACTOR_OR_SPACE_DENIED。专家绑定了需要用户上下文的 MCP 工具而请求未带用户令牌时返回 422 MCP_USER_CONTEXT_REQUIRED，因此固定服务账号只能调用未绑定此类工具的专家。</p>
        </Section>

        <Section title="原始 HTTP 调用">
            <p className="text-body">非 Go 调用方可直接请求接口：先创建线程取得 thread_id，再在该线程上发起流式运行。</p>
            <Disclosure title="1. 创建线程"><pre className="harness-code my-3">{threadExample}</pre></Disclosure>
            <Disclosure title="2. 发起运行"><pre className="harness-code my-3">{runExample}</pre>
                <p className="muted-text mb-3 text-caption">X-Limen-Codrive-Token 仅在有登录用户时发送，X-Limen-Codrive-Space-Id 仅在指定空间时发送。</p></Disclosure>
            <ul className="list-disc space-y-1 pl-5 text-body">
                <li><code>expert_mode</code> 必须是只含 1 个专家标识的数组，否则返回 422 EXPERT_NOT_MIGRATED。</li>
                <li><code>configurable</code> 只接受 model_name、expert_mode、title_enabled、suggestions_enabled、thinking_enabled 等已支持的键，未知键返回 422 UNSUPPORTED_FIELDS；开关类字段只能为 false。</li>
                <li><code>thinking_enabled</code> 只能传 false（关闭思考），且仅在部署支持关闭思考时可用，否则返回 422 THINKING_OPTION_NOT_MAPPED；不需要时省略。</li>
                <li><code>input.messages</code> 只能包含 1 条 human 消息，否则返回 422 ONE_HUMAN_MESSAGE_REQUIRED。</li>
            </ul>
        </Section>

        <Section title="响应">
            <p className="text-body">响应为 SSE。<code>event: values</code> 的 data 为 <code>{'{"messages":[...]}'}</code>，以最后一条不含工具调用的 ai 消息作为答案；<code>event: end</code> 表示结束。请求被拒绝时返回 JSON <code>{'{"error":"CODE"}'}</code>。</p>
            <Disclosure title="SSE 示例"><pre className="harness-code my-3">{streamExample}</pre></Disclosure>
        </Section>

        <Section title="常见错误码">
            <ScrollArea horizontal label="常见错误码" className="table-wrap"><table className="data-table min-w-[560px]"><thead><tr><th className="w-20">HTTP</th><th className="w-72">错误码</th><th>原因与处理</th></tr></thead><tbody>
                {errorCodes.map(([status, code, reason]) => <tr key={code}><td>{status}</td><td><code>{code}</code></td><td>{reason}</td></tr>)}
            </tbody></table></ScrollArea>
        </Section>
    </div>;
}

const errorCodes: [string, string, string][] = [
    ['401', 'UNAUTHORIZED', '服务令牌缺失或不匹配，核对 Nacos Limen.Token。'],
    ['403', 'ACTOR_OR_SPACE_DENIED', '用户或空间未放行，按「身份与空间」核对。'],
    ['422', 'EXPERT_RELEASE_UNAVAILABLE', '专家不存在或尚未在当前环境发布。'],
    ['409', 'EXPERT_DISABLED', '专家已停用，需所有者启用。'],
    ['409', 'EXPERT_ARCHIVED', '专家已归档，需所有者恢复。'],
    ['422', 'MCP_USER_CONTEXT_REQUIRED', '专家绑定的 MCP 工具需要用户上下文，请携带用户令牌。'],
    ['422', 'MODEL_NOT_MAPPED', '模型名未在当前部署配置运行通道。'],
    ['422', 'UNSUPPORTED_FIELDS', '请求体或 configurable 含未支持的字段。'],
];

function Section({title, children}: {title: string; children: ReactNode}) {
    return <section className="space-y-3"><h2 className="text-section font-semibold">{title}</h2>{children}</section>;
}

function Fields({rows}: {rows: [string, string, ReactNode][]}) {
    return <dl className="grid gap-x-6 gap-y-1 text-body sm:grid-cols-[auto_minmax(0,1fr)] sm:gap-y-3">
        {rows.map(([name, scope, text]) => <div key={name} className="contents">
            <dt className="break-all font-medium">{name}<span className="muted-text block text-caption font-normal">{scope}</span></dt>
            <dd className="mb-2 min-w-0 sm:mb-0">{text}</dd>
        </div>)}
    </dl>;
}
