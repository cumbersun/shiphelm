import { Avatar, Button } from '@gate/gate-ui';

import { useAgentDetailQuery, type AgentUsageRecordItem } from '@/api/agentApi';
import { EmptyState } from '@/ui/EmptyState';
import { SectionLoading } from '@/ui/SectionLoading';

export interface WorkflowAgentUsageSource {
    id: string;
    name: string;
    usageRecords?: AgentUsageRecordItem[];
}

function usageTimeLabel(value: string | number) {
    if (value === '') return '时间未知';
    const timestamp = typeof value === 'number' ? (value > 9_999_999_999 ? value : value * 1000) : Date.parse(value);
    if (!Number.isFinite(timestamp)) return '时间未知';
    return new Intl.DateTimeFormat('zh-CN', { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false }).format(timestamp);
}

function SourceUsageRecords({ source, active }: { source: WorkflowAgentUsageSource; active: boolean }) {
    const detail = useAgentDetailQuery(active ? source.id : undefined);
    if (!active) return null;
    const records = detail.data?.usageRecords?.length ? detail.data.usageRecords : source.usageRecords ?? [];
    return <section className="workflow-inspector-form" aria-label={`${source.name} 使用记录`}>
        <p className="workflow-agent-source">来源 Agent：{detail.data?.name || source.name}</p>
        {detail.isPending && !records.length ? <SectionLoading /> : <>
            {detail.isError ? <div role="alert" className="workflow-publish-error">使用记录加载失败<Button type="text" size="xs" onClick={() => { void detail.refetch(); }}>重试</Button></div> : null}
            {records.length ? records.map((record) => <article className="workflow-agent-usage-item" key={`${record.taskId}-${record.createdAt}`}>
                <Avatar size={24} src={record.userAvatarUrl} name={record.userName || '未知用户'} />
                <div className="workflow-agent-usage-copy"><strong>{record.taskTitle || record.taskId}</strong><span>{record.userName || '未知用户'} · {usageTimeLabel(record.createdAt)}</span></div>
            </article>) : !detail.isError ? <EmptyState label="暂无使用记录" /> : null}
        </>}
    </section>;
}

export function WorkflowAgentUsageRecords({ sources, active }: { sources: WorkflowAgentUsageSource[]; active: boolean }) {
    if (!active) return null;
    if (!sources.length) return <EmptyState label="暂无使用记录" />;
    return <div className="workflow-inspector-form">
        <p className="workflow-config-hint">来源 Agent 的使用记录</p>
        {sources.map((source) => <SourceUsageRecords key={source.id} source={source} active={active} />)}
    </div>;
}
