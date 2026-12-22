import { Button } from '@gate/gate-ui';
import { Copy } from 'lucide-react';
import { DrawerClose, RightDrawer, Tag } from '@/ui';
import type { UserWebhookEvent } from '@/api/userWebhookApi';
import { copyText } from '@/views/agent-mcp/copyText';
import {
    ENVELOPE_FIELDS,
    buildEventSample,
    eventCarriesChanges,
    fieldDocsForEvent,
} from './eventFieldDocs';
import { FieldTable } from './FieldTable';

export interface EventDetailDrawerProps {
    event: UserWebhookEvent | null;
    onClose: () => void;
}

const SECONDARY = 'text-[var(--color-text-text-secondary,var(--app-text-secondary))]';
const MUTED = 'text-[var(--color-text-text-tertiary,var(--app-text-muted))]';

function Section({ title, hint, children }: { title: string; hint?: string; children: React.ReactNode }) {
    return (
        <section className="flex flex-col gap-2">
            <h3 className="m-0 text-[13px] font-semibold text-[var(--color-text-text-primary,var(--app-text))]">{title}</h3>
            {hint ? <p className={`m-0 text-[12px] leading-5 ${SECONDARY}`}>{hint}</p> : null}
            {children}
        </section>
    );
}

/**
 * 事件详情抽屉。
 *
 * 2026-09-16 重写：原来只给一段"结构示意"，末尾写着「具体字段随对象而变」——
 * 那等于让接收方自己猜。现在按这条事件对应的**对象类型**逐字段说明：
 * 信封公共字段、object 块、归属范围、关联对象、变更明细、对象快照里的关键字段。
 * 内容来自 36 条事件的真实投递汇总（见 eventFieldDocs.ts 抬头），字段名不是编的。
 */
export function EventDetailDrawer({ event, onClose }: EventDetailDrawerProps) {
    const docs = event ? fieldDocsForEvent(event.type) : null;
    const sample = event ? buildEventSample(event.type) : '';
    const carriesChanges = event ? eventCarriesChanges(event.type) : false;

    return (
        <RightDrawer open={Boolean(event)} onOpenChange={(next) => { if (!next) onClose(); }} width="min(720px, calc(100vw - 24px))">
            <div className="flex h-full flex-col overflow-hidden bg-[var(--color-bg-primary,var(--app-surface))]">
                <header className="flex shrink-0 items-center gap-3 border-0 border-b border-solid border-[var(--color-line-divider-strong,var(--app-border))] px-5 py-4">
                    <h2 className="m-0 min-w-0 flex-1 truncate text-[16px] font-semibold text-[var(--color-text-text-primary,var(--app-text))]">
                        {event?.label ?? '事件详情'}
                    </h2>
                    <DrawerClose ariaLabel="关闭事件详情" onClick={onClose} />
                </header>

                {event ? (
                    <div className="flex min-h-0 flex-1 flex-col gap-5 overflow-y-auto p-5">
                        <div className="flex flex-col gap-3 rounded-[12px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] p-4">
                            <div className="flex flex-wrap items-center gap-2">
                                <Tag variant="category" tone="slate">{event.domain}</Tag>
                                <Tag variant="status" tone="muted">{event.action}</Tag>
                                {docs ? <Tag variant="category" tone="cyan">{`对象：${docs.objectLabel}`}</Tag> : null}
                            </div>
                            <div className="flex items-center gap-2">
                                <code className="min-w-0 flex-1 overflow-x-auto whitespace-nowrap font-mono text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                                    {event.type}
                                </code>
                                <Button
                                    type="tertiary"
                                    size="sm"
                                    leftSection={<Copy size={14} strokeWidth={1.8} />}
                                    onClick={() => void copyText(event.type, '已复制事件名')}
                                >
                                    复制
                                </Button>
                            </div>
                        </div>

                        {event.hint ? (
                            <Section title="触发时机">
                                <p className={`m-0 text-[13px] leading-6 ${SECONDARY}`}>{event.hint}</p>
                            </Section>
                        ) : null}

                        {docs ? (
                            <Section title="对象类型" hint={`object.type = ${docs.objectType}`}>
                                <p className={`m-0 text-[13px] leading-6 ${SECONDARY}`}>{docs.summary}</p>
                            </Section>
                        ) : null}

                        <Section
                            title="请求体示例"
                            hint="Codrive 向接收地址发送的 POST 请求体示例。字段名与真实推送一致，取值为脱敏示例。"
                        >
                            <pre className="m-0 overflow-x-auto rounded-[8px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] p-4 text-[12px] leading-5">
                                {sample}
                            </pre>
                        </Section>

                        <Section title="信封字段" hint="所有事件共有，与对象类型无关。">
                            <FieldTable rows={ENVELOPE_FIELDS} />
                        </Section>

                        {docs ? (
                            <>
                                <Section title="对象（object）" hint="规范化的对象标识，各对象类型结构统一，建议优先使用，无需按类型分支处理。">
                                    <FieldTable rows={docs.objectFields} />
                                    {docs.statuses ? (
                                        <div className="mt-1 flex flex-col gap-1">
                                            <span className={`text-[12px] ${MUTED}`}>object.status 取值：</span>
                                            <div className="flex flex-wrap gap-x-4 gap-y-1">
                                                {docs.statuses.map((item) => (
                                                    <span key={item.value} className={`text-[12px] leading-5 ${SECONDARY}`}>
                                                        <code className="font-mono text-[11px]">{item.value}</code>
                                                        <span className="ml-1">{item.label}</span>
                                                    </span>
                                                ))}
                                            </div>
                                        </div>
                                    ) : null}
                                </Section>

                                <Section title="归属范围（scope）" hint="对象所属的空间 / 项目 / 需求。">
                                    <FieldTable rows={docs.scopeFields} />
                                </Section>

                                <Section title="变更明细（changes）">
                                    <p className={`m-0 text-[12px] leading-5 ${SECONDARY}`}>{docs.changesNote}</p>
                                    {carriesChanges ? (
                                        <ul className={`m-0 flex list-disc flex-col gap-1 pl-5 text-[12px] leading-5 ${SECONDARY}`}>
                                            <li><code className="font-mono text-[11px]">kind: "value"</code>　短值：提供 from / to；枚举值另附 from_label / to_label 中文标签。</li>
                                            <li><code className="font-mono text-[11px]">kind: "text"</code>　长文本（描述、结果摘要）：仅提供 changed 与 delta（字数增减），<strong>不包含正文</strong>。</li>
                                            <li><code className="font-mono text-[11px]">kind: "person"</code>　单人（经办人、负责人）：from / to 均为 {'{ id, name }'}。</li>
                                            <li><code className="font-mono text-[11px]">kind: "people"</code>　人员集合（关注人、成员）：提供 added / removed 数组；项目成员按角色各一条，键形如 members.PMO。</li>
                                            <li><code className="font-mono text-[11px]">kind: "values"</code>　值集合（所属端）：提供 added_values / removed_values，元素附中文 label。</li>
                                            <li><code className="font-mono text-[11px]">kind: "touched"</code>　仅能判定已变更、无法给出前后值（如产物内容哈希）：仅提供 changed。</li>
                                        </ul>
                                    ) : null}
                                </Section>

                                <Section title="关联对象（links）">
                                    <FieldTable rows={docs.linkFields} />
                                </Section>

                                <Section
                                    title="对象快照（payload）关键字段"
                                    hint="payload 为对象快照的原样透传，字段会随平台演进增删。以下为稳定且常用的字段，取值请做缺失容错。"
                                >
                                    <FieldTable rows={docs.payloadFields} />
                                </Section>
                            </>
                        ) : null}

                        <p className={`m-0 text-[12px] leading-5 ${MUTED}`}>
                            请求头、签名校验、重试与幂等约定见「开发者说明」。
                        </p>
                    </div>
                ) : null}
            </div>
        </RightDrawer>
    );
}
