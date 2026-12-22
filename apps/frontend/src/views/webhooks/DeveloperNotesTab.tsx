import type { ReactNode } from 'react';
import { ENVELOPE_FIELDS, FIELD_DOCS } from './eventFieldDocs';
import { FieldTable } from './FieldTable';

/**
 * 开发者说明。
 *
 * 这一页是**唯一**允许出现协议细节的地方（PRD §4.5 / A7）：
 * 信封字段、签名头、验签示例、重试节奏。
 * 列表页和向导里一个字都不许出现这些——那是给"没听过 webhook 的人"看的。
 */
const ENVELOPE_SAMPLE = `{
  "eventId": "8b375385-7d29-4511-a33d-b93f854ac3ad",
  "eventType": "bug.status_changed",
  "occurredAt": "2026-09-15T02:03:04Z",
  "source":  { "provider": "codrive", "environment": "prod", "version": "1" },
  "actor":   { "type": "user", "id": "…", "name": "张三" },
  "scope":   { "spaceId": "…", "projectId": "…", "requirementId": "…" },
  "object":  {
    "type": "bug", "id": "…",
    "no": "BUG-1198", "title": "登录页偶发白屏",
    "status": "suspended", "status_label": "已挂起",
    "url": "https://…/project-space/bugs/…?spaceId=…"
  },
  "changes": {
    "status":   { "kind": "value",  "label": "状态", "from": "reopened", "to": "suspended", "from_label": "重新打开", "to_label": "已挂起" },
    "description": { "kind": "text", "label": "描述", "changed": true, "delta": 120 },
    "assignee": { "kind": "person", "label": "经办人", "from": { "id": "…", "name": "张三" }, "to": { "id": "…", "name": "李四" } },
    "watchers": { "kind": "people", "label": "关注人", "added": [{ "id": "…", "name": "钱七" }], "removed": [] },
    "clientType": { "kind": "values", "label": "所属端", "added_values": [{ "value": "android", "label": "Android" }] }
  },
  "change_lines": ["状态：重新打开 → 已挂起", "描述：有修改（+120 字）", "经办人：张三 → 李四", "关注人：+钱七", "所属端：+Android"],
  "links":   { "requirement": { "id": "…", "type": "ticket", "url": "https://…" } },
  "payload": { "…": "对象当时的完整快照，字段随对象类型而不同" }
}`;

/**
 * payload 是对象快照的**原样透传**，不同事件类型字段差别很大，
 * 而且会随平台演进增删。所以：
 *   - 需求用 name、工作项/任务用 title、评论用 content；
 *   - 没有 requirementNo / workItemNo 这类编号字段；
 *   - 不要假设某个字段一定存在，取不到给默认值。
 * 稳定可依赖的是信封本身：eventId / eventType / occurredAt / scope / object。
 */
/**
 * 对标 GitLab 的 object_attributes / changes 之后补的两块：
 *   object  —— 规范化，不用按对象类型特判（bugNo 还是 requirementNo、title 还是 name）；
 *   changes —— 状态变更事件带 from/to，不用自己存上一次的状态去比。
 * 只在 *.status_changed 且平台能查到上一条状态时出现；对象的第一条事件没有 changes，不编。
 */
/**
 * changes 按字段性质分四类，不一刀切：value 短值从→到（枚举带中文）；text 长文只说有修改和字数增减，
 * **不带内容**（描述改一个字不会把几千字贴两遍）；person 单人 from/to；people 人员集合 added/removed
 * （需求/项目成员按角色各一条，键形如 members.PD）；values 值集合 added_values/removed_values。
 * change_lines 是同一份信息渲染成的人话，一行一条，状态永远第一行——群消息和投递记录用的就是它。
 * 有 changes 的事件：*.updated / *.status_changed / *.members_changed / task.completed，且要能查到该对象上一条快照
 * （对象的第一条事件没有 changes）。created / deleted / comment_changed / relation_changed 没有"前后"可比，不带。
 */
const CHANGES_HINT = 'changes 按字段性质分类：短值提供 from / to（枚举附中文标签）；长文本仅标记已修改及字数增减，不包含正文；人员集合提供 added / removed，成员按角色各一条。change_lines 为同一信息渲染后的可读文本，状态固定为第一行。仅 updated / status_changed / members_changed / task.completed 且能查到该对象上一条快照时才会携带；created / deleted / comment 类事件不携带。';

const NORMALIZED_HINT = '建议优先依赖 object 块（编号、标题、状态、中文标签、详情页链接，各对象类型结构统一）；状态变更事件另附 changes.status 的 from / to。这两部分字段稳定，可直接解析。';

const PAYLOAD_CAVEAT = 'payload 为对象快照的原样透传：字段随对象类型而异，也会随平台演进增删。请仅依赖信封字段（eventId / eventType / scope / object），并对 payload 中的字段做缺失容错。';

const NODE_SAMPLE = `const crypto = require('crypto');

// 请求头：
//   X-Codrive-Event        事件类型        X-Codrive-Event-Id    事件 ID（用于幂等）
//   X-Codrive-Delivery-Id  投递 ID（排查问题时请提供该值）
//   X-Codrive-Timestamp    秒级时间戳      X-Codrive-Signature   sha256=<hex>
//   User-Agent: Codrive-Webhook/1
const timestamp = req.headers['x-codrive-timestamp'];
const expected = 'sha256=' + crypto
  .createHmac('sha256', process.env.CODRIVE_WEBHOOK_SECRET)
  .update(timestamp + '.' + rawBody)     // 必须使用原始请求体字节，不能使用解析后再序列化的 JSON
  .digest('hex');

const ok = crypto.timingSafeEqual(
  Buffer.from(expected),
  Buffer.from(req.headers['x-codrive-signature']),
);
// 建议同时校验 timestamp 与当前时间之差不超过 5 分钟，以防重放。`;

const PYTHON_SAMPLE = `import hmac, hashlib

timestamp = request.headers["X-Codrive-Timestamp"]
expected = "sha256=" + hmac.new(
    SECRET.encode(),
    (timestamp + "." + raw_body).encode(),   # raw_body 为原始请求体字节解码后的字符串
    hashlib.sha256,
).hexdigest()

ok = hmac.compare_digest(expected, request.headers["X-Codrive-Signature"])`;


/**
 * scope 可能出现的全部键：从各对象类型的字典里汇总去重，而不是另抄一份——
 * 抄一份就会和事件详情页漂。
 */
const SCOPE_KEYS = (() => {
    const seen = new Map<string, (typeof ENVELOPE_FIELDS)[number]>();
    Object.values(FIELD_DOCS).forEach((doc) => {
        doc.scopeFields.forEach((field) => {
            if (!seen.has(field.name)) seen.set(field.name, field);
        });
    });
    return [...seen.values()];
})();

/** 有中文标签的对象类型的状态取值。 */
const STATUS_GROUPS = Object.values(FIELD_DOCS)
    .filter((doc) => Boolean(doc.statuses?.length))
    .map((doc) => ({ objectType: doc.objectType, objectLabel: doc.objectLabel, statuses: doc.statuses ?? [] }));

const HEADER_FIELDS = [
    { name: 'X-Codrive-Event', label: '事件类型', desc: '与请求体中的 eventType 相同，形如 bug.status_changed，可在不解析请求体的情况下先行分流。' },
    { name: 'X-Codrive-Event-Id', label: '事件 ID', desc: '与 eventId 相同，用于幂等去重。' },
    { name: 'X-Codrive-Delivery-Id', label: '投递 ID', desc: '本次投递的 ID（同一事件的重试沿用同一 ID）。排查投递问题时请提供该值。' },
    { name: 'X-Codrive-Timestamp', label: '时间戳', desc: '秒级 Unix 时间戳，参与签名计算。建议校验其与当前时间之差不超过 5 分钟，以防重放。' },
    { name: 'X-Codrive-Signature', label: '签名', desc: 'sha256=<hex>，对「时间戳 + "." + 原始请求体」计算 HMAC-SHA256。必须使用原始字节，不能使用解析后再序列化的 JSON。' },
    { name: 'X-Codrive-Trace-Id', label: '链路 ID', desc: '平台内部链路追踪 ID，排查问题时可一并提供。' },
    { name: 'Idempotency-Key', label: '幂等键', desc: 'codrive:<eventId>，与事件 ID 同源，供支持该头的网关直接去重。' },
    { name: 'User-Agent', label: 'UA', desc: '固定为 Codrive-Webhook/1，便于在访问日志中识别来源。' },
];

const PARA = 'm-0 text-[13px] leading-6 text-[var(--color-text-text-secondary,var(--app-text-secondary))]';
const LIST = 'm-0 flex list-disc flex-col gap-1 pl-5 text-[13px] leading-6 text-[var(--color-text-text-secondary,var(--app-text-secondary))]';
const PRE = 'm-0 overflow-auto rounded-[8px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] p-4 text-[12px] leading-5';

function Block({ title, children }: { title: string; children: ReactNode }) {
    return (
        <section className="flex flex-col gap-2">
            <h3 className="m-0 text-[13px] font-semibold leading-5 text-[var(--color-text-text-primary,var(--app-text))]">{title}</h3>
            {children}
        </section>
    );
}

export function DeveloperNotesTab() {
    return (
        <div className="flex flex-col gap-6">
            <Block title="请求体结构">
                <p className={PARA}>
                    事件发生时，Codrive 向接收地址发送一条 HTTP POST 请求，请求体为如下结构的 JSON。选择「原始 JSON」格式时平台不做任何转换。
                </p>
                <pre className={PRE}>{ENVELOPE_SAMPLE}</pre>
                <ul className={LIST}>
                    <li>{NORMALIZED_HINT}</li>
                    <li>{CHANGES_HINT}</li>
                    <li>{PAYLOAD_CAVEAT}</li>
                </ul>
            </Block>

            <Block title="信封字段">
                <p className={PARA}>
                    以下 11 个顶层字段为所有事件共有，与对象类型无关。
                    各对象类型专有的 object / scope / payload 字段，请在「事件」页签中打开对应事件查看。
                </p>
                <FieldTable rows={ENVELOPE_FIELDS} />
            </Block>

            <Block title="scope 字段">
                <p className={PARA}>
                    scope 描述对象的归属位置，键随对象类型而异：
                    Bug 事件包含 bugId，任务事件包含 taskId / workItemId，空间事件仅包含 spaceId。
                    以下为全部可能出现的键；某条事件实际包含哪些键，请查看该事件详情。
                </p>
                <FieldTable rows={SCOPE_KEYS} />
            </Block>

            <Block title="object.status 取值">
                <p className={PARA}>
                    status 为机器值，status_label 为平台枚举对应的中文标签。
                    平台无法识别该值时不提供 status_label，status 原样保留。
                    空间、业务线、产物使用 ACTIVE / INACTIVE；项目状态存在多种历史写法、尚未统一。以上三类均不提供中文标签。
                </p>
                <div className="flex flex-col gap-3">
                    {STATUS_GROUPS.map((group) => (
                        <div key={group.objectType} className="flex flex-col gap-1">
                            <span className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                {group.objectLabel}（object.type = <code className="font-mono text-[11px]">{group.objectType}</code>）
                            </span>
                            <div className="flex flex-wrap gap-x-4 gap-y-1">
                                {group.statuses.map((item) => (
                                    <span key={item.value} className="text-[12px] leading-5 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                                        <code className="font-mono text-[11px]">{item.value}</code>
                                        <span className="ml-1">{item.label}</span>
                                    </span>
                                ))}
                            </div>
                        </div>
                    ))}
                    <span className="text-[12px] leading-5 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                        所有对象类型的删除事件中 status 均为 <code className="font-mono text-[11px]">deleted</code>，status_label 为「已删除」。
                    </span>
                </div>
            </Block>

            <Block title="请求头">
                <FieldTable rows={HEADER_FIELDS} />
            </Block>

            <Block title="签名校验">
                <p className={PARA}>
                    每条请求均附带签名。使用创建时展示的签名密钥按以下方式计算，并与请求头中的签名比对一致即可。
                </p>
                <pre className={PRE}>{NODE_SAMPLE}</pre>
                <pre className={PRE}>{PYTHON_SAMPLE}</pre>
            </Block>

            <Block title="投递约定">
                <ul className={LIST}>
                    <li>接收端须在 <strong>10 秒</strong>内返回 2xx，超时按失败处理；耗时逻辑请先响应再异步处理。</li>
                    <li>失败后按 1 分钟 / 5 分钟 / 15 分钟 / 1 小时 的间隔重试，最多 5 次。</li>
                    <li>连续失败达到阈值时自动暂停，可在页面上恢复。</li>
                    <li>同一事件可能因网络重试被重复投递，请以 <code>eventId</code> 做幂等处理。</li>
                    <li>
                        平台以 <strong>HTTP 状态码</strong>判定成败，<strong>不解析响应体</strong>；
                        投递记录中会原样保留一段响应内容供核对。
                    </li>
                    <li>
                        接收地址为 Lark 群机器人时，平台自动转换为群消息格式推送，并依据 Lark 返回码判定是否送达；可在编辑中改回原始 JSON。
                    </li>
                    <li>
                        <strong>请勿在 Lark 群机器人上启用「签名校验」。</strong>平台推送标准的
                        <code>{'{ msg_type, content }'}</code> 消息体，不附带 Lark 签名校验所要求的{' '}
                        <code>timestamp</code> 与 <code>sign</code> 字段；启用后 Lark 将拒收，群内不会有任何提示。如需限制来源，请使用「自定义关键词」或「IP 白名单」。
                    </li>
                    <li>仅推送<strong>你为相关人员</strong>的对象（需求 / Bug 的创建人、负责人、参与人、关注人；项目的成员），而非所有可见对象。</li>
                </ul>
            </Block>
        </div>
    );
}
