import scenarioListCloseIcon from '@/assets/hub/scenario-list-close.svg';
import scenarioListCheckIcon from '@/assets/hub/scenario-list-check.svg';
import type { ReactNode } from 'react';
import suitableScenarioIcon from '@/assets/hub/scenario-suitable.svg';
import unsuitableScenarioIcon from '@/assets/hub/scenario-unsuitable.svg';
import { Avatar, Button } from '@gate/gate-ui';
import { Tag } from '@/ui/Tag';
import { IconStarFilled, IconBookmark as Bookmark, IconClipboardCheck as ClipboardCheck, IconFlag as Flag, IconPencil as Pencil, IconRotate as RotateCcw, IconStar as Star, IconTarget as Target, IconUser as UserRound, IconSitemap as Workflow } from '@/ui/icons';
import { EmptyState } from '@/ui/EmptyState';
import { HubScopeTag } from '@/components/HubScopeTag';
import {
    HUB_DETAIL_TOOL_BUTTON_CLASS,
    HubDetailColumns,
    HubDetailFrame,
    HubDetailHeader,
    HubDetailPerson,
    HubDetailPropertyGroup,
    HubDetailPropertyRow,
    HubDetailSection,
    type HubDetailMenuItem,
} from '@/components/hub/HubDetailLayout';
import type { AgentChangeLogItem, AgentUsageRecordItem } from '@/api/agentApi';
import type { SkillOverview } from '@/api/spaceSkillApi';
import { formatSkillHubUpdatedAt } from '@/views/project-space/space-skill/skillHubListPresentation';
import { formatSkillHistoryTime, formatSkillUsageTime } from '@/views/project-space/space-skill/skillTime';
import { parseSkillOverviewPreparationItem } from '@/views/project-space/space-skill/skillOverviewPreparation';
import './agentHubDetail.css';

export type AgentHubDetailTab = 'overview' | 'instruction' | 'skill' | 'versions' | 'usage';
interface Props {
    agent: { id: string; name: string; description: string; owner: string; ownerAvatarUrl?: string; scopeType?: 'PRIVATE' | 'PUBLIC'; version?: string; callCount?: number; favoriteCount?: number; isFavorited?: boolean; createdAt?: string; updatedAt?: string; changeLogs?: AgentChangeLogItem[]; usageRecords?: AgentUsageRecordItem[]; overview?: SkillOverview };
    tab: AgentHubDetailTab;
    onTabChange: (tab: AgentHubDetailTab) => void;
    instructionPanel: ReactNode;
    skillPanel: ReactNode;
    onClose: () => void;
    onCopy: () => void;
    onExpand: () => void;
    onUseInTask: () => void;
    onFavorite: () => void;
    favoritePending?: boolean;
    expanded: boolean;
    onEdit?: () => void;
    onSave?: () => void;
    saving?: boolean;
    /** 「更多」菜单里的管理操作（升级、删除等），权限由调用方筛选。 */
    menuItems?: HubDetailMenuItem[];
    /** 收藏左侧的额外业务操作，如「添加到我的 Agent」。 */
    headerTools?: ReactNode;
}
const tabs: [AgentHubDetailTab, string][] = [['overview', '概览'], ['instruction', '指令'], ['skill', '能力配置'], ['versions', '版本说明'], ['usage', '使用记录']];
const capabilityIcons = [Target, ClipboardCheck, Workflow, Flag] as const;
const outcomeIcons = [RotateCcw, Bookmark, Workflow, UserRound] as const;
const outputLabels = ['工作结果', '依据说明', '风险提示', '待确认项'] as const;

function agentTimestamp(value?: string | number) {
    if (typeof value === 'number') return value > 9999999999 ? value : value * 1000;
    if (!value?.trim()) return 0;
    const timestamp = Date.parse(value.includes('T') ? value : value.replace(' ', 'T'));
    return Number.isFinite(timestamp) ? timestamp : 0;
}

function agentVersionLabel(value?: string) {
    const version = value?.trim();
    if (!version) return '';
    return version.toLowerCase().startsWith('v') ? version : `v${version}`;
}

function AgentVersionHistory({ agent }: { agent: Props['agent'] }) {
    const records: AgentChangeLogItem[] = agent.changeLogs?.length
        ? agent.changeLogs
        : agent.version
            ? [{ version: agent.version, note: '当前版本', createdAt: agent.updatedAt || agent.createdAt }]
            : [];

    if (!records.length) return <EmptyState className="py-20" label="暂无版本记录" />;

    return <div className="w-full min-w-0" data-testid="agent-version-history">
        <div className="flex flex-col gap-2">
            {records.map((record, index) => {
                const timestamp = agentTimestamp(record.createdAt);
                const note = record.note?.trim() || '未填写说明';
                return <article
                    key={`${record.version}-${record.createdAt}-${index}`}
                    className="flex h-[50px] w-full items-center gap-2 rounded-[8px] border border-solid border-[var(--color-line-border-subtle,#f2f3f4)] px-4 py-3"
                    title={`${agentVersionLabel(record.version)} · ${formatSkillHistoryTime(timestamp)} · ${note}`}
                >
                    <div className="flex min-w-0 flex-1 items-center gap-2">
                        <span className="shrink-0 text-[13px] font-medium leading-[17px] text-[var(--color-text-text-primary,#070808)]">{agentVersionLabel(record.version)}</span>
                        <span className="min-w-0 truncate text-[12px] font-normal leading-4 text-[var(--color-text-text-secondary,#84888c)]">
                            {formatSkillHubUpdatedAt(timestamp)}更新 · {note}
                        </span>
                    </div>
                    {index === 0 ? <span className="flex h-6 w-10 shrink-0 items-center justify-center rounded-full bg-[rgba(40,143,48,0.1)] px-2 text-[12px] font-medium leading-4 text-[#288f30]">当前</span> : null}
                </article>;
            })}
        </div>
    </div>;
}

function AgentUsageRecords({ records = [] }: { records?: AgentUsageRecordItem[] }) {
    if (!records.length) return <EmptyState className="py-24" label="暂无使用记录" />;

    return <div className="flex w-full min-w-0 flex-col items-start pb-8" data-testid="agent-usage-records">
        {records.map((record, index) => {
            const userName = record.userName?.trim() || '当前用户';
            const taskTitle = record.taskTitle?.trim() || record.taskId;
            const timestamp = agentTimestamp(record.createdAt);
            return <article key={`${record.taskId}-${record.createdAt}-${index}`} className="flex h-[34px] w-full items-start gap-2 rounded-[99px]">
                <div className="flex h-[34px] w-[6px] shrink-0 flex-col items-center">
                    <span className={`h-[14px] w-px shrink-0 bg-[var(--color-line-divider-short-divider,#c4c7ca)]${index === 0 ? ' opacity-0' : ''}`} />
                    <span className="size-[6px] shrink-0 rounded-full bg-[var(--color-line-divider-short-divider,#c4c7ca)]" />
                    <span className={`h-[14px] w-px shrink-0 bg-[var(--color-line-divider-short-divider,#c4c7ca)]${index === records.length - 1 ? ' opacity-0' : ''}`} />
                </div>
                <div className="flex h-[34px] min-w-0 flex-1 flex-col justify-center">
                    <div className="flex h-[18px] min-w-0 items-center gap-2">
                        <span className="flex min-w-0 max-w-[144px] shrink-0 items-center gap-1">
                            <Avatar size={16} src={record.userAvatarUrl} name={userName} className="shrink-0 !text-[8px]" />
                            <span className="min-w-0 truncate text-[14px] font-normal leading-[18px] text-[var(--color-text-text-secondary,var(--app-text-muted))]" title={userName}>{userName}</span>
                        </span>
                        <span className="min-w-0 truncate text-[14px] font-normal leading-[18px] text-[var(--color-text-text-primary,var(--app-text))]" title={taskTitle}>{taskTitle}</span>
                        <time className="shrink-0 text-[12px] font-normal leading-4 text-[var(--color-text-text-secondary,var(--app-text-muted))]" dateTime={timestamp ? new Date(timestamp).toISOString() : undefined}>
                            {formatSkillUsageTime(timestamp)}
                        </time>
                    </div>
                </div>
            </article>;
        })}
    </div>;
}

export function AgentHubDetail(props: Props) {
    const { agent, tab, onTabChange } = props;
    const overview = agent.overview;
    const hasOverview = Boolean(overview && (
        overview.oneLineOverview?.trim()
        || overview.capabilities?.length
        || overview.outcomes?.length
        || overview.suitableScenarios?.length
        || overview.unsuitableScenarios?.length
        || overview.requiredInputs?.length
        || overview.expectedOutputs?.length
    ));
    const menuItems: HubDetailMenuItem[] = [
        ...(props.onEdit ? [{ key: 'edit', label: '编辑 Agent 概览', icon: <Pencil size={16} stroke={1.5} aria-hidden />, onClick: props.onEdit }] : []),
        ...(props.menuItems ?? []),
    ];
    const versionLabel = agentVersionLabel(agent.version);
    return <HubDetailFrame nodeId="agent-hub-detail">
        <HubDetailHeader
            title={agent.name}
            meta={<>
                {versionLabel ? <Tag variant="status" tone="muted" className="hub-detail-meta-tag">{versionLabel}</Tag> : null}
                {agent.scopeType ? <HubScopeTag organization={agent.scopeType === 'PUBLIC'} /> : null}
                <time title={agent.updatedAt}>{agent.updatedAt ? `${agent.updatedAt.slice(0, 10)} 更新` : '更新时间未知'}</time>
            </>}
            tools={<>
                {props.headerTools}
                <Button type="secondary" size="xs" radius={99} className={HUB_DETAIL_TOOL_BUTTON_CLASS} loading={props.favoritePending} onClick={props.onFavorite}
                    leftSection={agent.isFavorited ? <IconStarFilled size={14} className="text-[var(--color-function-star)]" aria-hidden /> : <Star size={14} stroke={1.5} aria-hidden />}>
                    {agent.isFavorited ? '已收藏' : '收藏'}
                </Button>
                <Button type="primary" size="xs" radius={99} className={HUB_DETAIL_TOOL_BUTTON_CLASS} onClick={props.onUseInTask}>在任务中使用</Button>
            </>}
            actions={{
                copy: { onClick: props.onCopy },
                fullscreen: { expanded: props.expanded, onToggle: props.onExpand },
                more: menuItems.length ? { items: menuItems } : undefined,
                close: { label: '关闭详情', onClick: props.onClose },
            }}
        />
        <HubDetailColumns
            tabs={{ items: tabs.map(([value, label]) => ({ value, label })), value: tab, onChange: (value) => onTabChange(value as AgentHubDetailTab) }}
            propertiesLabel="Agent 属性"
            properties={<>
                <HubDetailPropertyGroup title="属性">
                    <HubDetailPropertyRow label="版本">{versionLabel || <span className="text-[var(--color-text-text-tertiary)]">未发布</span>}</HubDetailPropertyRow>
                    <HubDetailPropertyRow label="级别">{agent.scopeType === 'PUBLIC' ? '组织级' : agent.scopeType === 'PRIVATE' ? '个人级' : '-'}</HubDetailPropertyRow>
                    <HubDetailPropertyRow label="发布人"><HubDetailPerson name={agent.owner} avatarUrl={agent.ownerAvatarUrl} /></HubDetailPropertyRow>
                    <HubDetailPropertyRow label="更新时间">{agent.updatedAt?.slice(0, 16) || '-'}</HubDetailPropertyRow>
                    <HubDetailPropertyRow label="创建时间">{agent.createdAt?.slice(0, 16) || '-'}</HubDetailPropertyRow>
                </HubDetailPropertyGroup>
                <HubDetailPropertyGroup title="使用情况">
                    <HubDetailPropertyRow label="累计调用">{agent.callCount ?? 0}</HubDetailPropertyRow>
                    <HubDetailPropertyRow label="收藏人数">{agent.favoriteCount ?? 0}</HubDetailPropertyRow>
                </HubDetailPropertyGroup>
            </>}
        >
            <div className="agent-hub-detail">
                {tab === 'overview' ? <div className="agent-hub-detail-sections">
                    <HubDetailSection title="这个 Agent 是做什么的"><p className="agent-hub-detail-description">{overview?.oneLineOverview || agent.description || '暂无描述'}</p></HubDetailSection>
                    {hasOverview ? <>
                        {([[overview?.capabilities ?? [], '可以帮你完成', capabilityIcons], [overview?.outcomes ?? [], '预期效果', outcomeIcons]] as const).map(([items, title, icons]) => <HubDetailSection key={title} title={title}>
                            <div className="agent-hub-detail-card-grid">{items.map((item, index) => {
                                const Icon = icons[index % icons.length];
                                return <article className="agent-hub-detail-card" key={`${item.title}-${index}`}>
                                    <span className={`agent-hub-detail-icon tone-${index}`}><Icon size={16} /></span><h4>{item.title}</h4><p>{item.description}</p>
                                </article>;
                            })}</div>
                        </HubDetailSection>)}
                        <HubDetailSection title="适用场景"><div className="agent-hub-detail-pair">
                            {([['适合使用', overview?.suitableScenarios ?? []], ['不适合使用', overview?.unsuitableScenarios ?? []]] as const).map(([title, items], index) => <article className="agent-hub-detail-scenario" key={title}>
                                <img src={index ? unsuitableScenarioIcon : suitableScenarioIcon} alt="" width={32} height={32} className="block size-8 shrink-0" /><h4>{title}</h4>
                                <ul>{items.map(item => <li key={item}>{index ? <img src={scenarioListCloseIcon} alt="" width={13} height={13} className="block size-[13px] shrink-0" /> : <img src={scenarioListCheckIcon} alt="" width={13} height={13} className="block size-[13px] shrink-0" />}{item}</li>)}</ul>
                            </article>)}
                        </div></HubDetailSection>
                        <HubDetailSection title="使用前需要准备"><div className="agent-hub-detail-pair agent-hub-detail-preparation">
                            <article><h4>你需要提供</h4>{(overview?.requiredInputs ?? []).map((text, index) => {
                                const item = parseSkillOverviewPreparationItem(text, index < 2 ? '必需' : '建议');
                                return <div className="agent-hub-detail-preparation-item" key={text}><div><strong><img src={scenarioListCheckIcon} alt="" width={13} height={13} className="mr-[3px] inline-block size-[13px] align-middle" />{item.title}</strong>{item.description ? <p>{item.description}</p> : null}</div></div>;
                            })}</article>
                            <article><h4>你会得到</h4>{(overview?.expectedOutputs ?? []).map((text, index) => {
                                const item = parseSkillOverviewPreparationItem(text, outputLabels[index] ?? '工作结果');
                                return <div className="agent-hub-detail-preparation-item" key={text}><div><strong><img src={scenarioListCheckIcon} alt="" width={13} height={13} className="mr-[3px] inline-block size-[13px] align-middle" />{item.title}</strong>{item.description ? <p>{item.description}</p> : null}</div></div>;
                            })}</article>
                        </div></HubDetailSection>
                    </> : <EmptyState className="py-20" label="暂无 AI 概览" />}
                </div> : tab === 'instruction' ? props.instructionPanel : tab === 'skill' ? props.skillPanel : tab === 'versions' ? <AgentVersionHistory agent={agent} /> : <AgentUsageRecords records={agent.usageRecords} />}
                {(tab === 'instruction' || tab === 'skill') && props.onSave ? <div className="agent-hub-detail-save"><Button size="xs" loading={props.saving} onClick={props.onSave}>保存</Button></div> : null}
            </div>
        </HubDetailColumns>
    </HubDetailFrame>;
}
