import { useEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Button, Tooltip } from '@gate/gate-ui';
import { Info } from 'lucide-react';
import { request } from '@/utils/request';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import type { WorkflowDraft } from '../workflow/workflowTypes';
import type { TaskWorkflow } from './runtimeApi';

export function WorkflowPublicationInfo({ publication, onOpenHistory }: { publication: NonNullable<TaskWorkflow['publication']>; onOpenHistory?: () => void }) {
    const [opened, setOpened] = useState(false);
    const closeTimer = useRef<ReturnType<typeof setTimeout>>();
    const show = () => { clearTimeout(closeTimer.current); setOpened(true); setRequested(true); };
    const hide = () => { clearTimeout(closeTimer.current); closeTimer.current = setTimeout(() => setOpened(false), 200); };
    useEffect(() => () => clearTimeout(closeTimer.current), []);
    const [requested, setRequested] = useState(false);
    const workflow = useQuery({
        queryKey: ['workflows', publication.workflowId],
        enabled: requested && !!publication.workflowId,
        queryFn: async () => (await request.get<WorkflowDraft>(`/api/workflows/${publication.workflowId}`, { skipErrorToast: true })).data,
        staleTime: 60_000,
        retry: false,
    });
    const detail = workflow.data;
    return <Tooltip opened={opened} onMouseEnter={show} onMouseLeave={hide}
        onMouseEnterTooltip={show} onMouseLeaveTooltip={hide} position="right-start" offset={8} withinPortal withArrow={false} withClose={false}
        zIndex={APP_OVERLAY_Z_INDEX.globalNavigation} events={{ hover: true, focus: true }}
        classNames={{ tooltip: 'cli-conversation-preview wf-publication-preview' }}
        label={<div onFocus={show} onBlur={hide} onKeyDown={event => { if (event.key === 'Escape') setOpened(false); }}>
            <div className="flex items-start justify-between gap-3">
                <strong className="cli-conversation-preview-title">{detail?.name || 'Workflow 信息'}</strong>
                {onOpenHistory && <Button type="secondary" size="xs" className="shrink-0" onClick={() => { clearTimeout(closeTimer.current); setOpened(false); onOpenHistory(); }}>历史</Button>}
            </div>
            <dl className="wf-publication-properties">
                <dt>使用版本</dt><dd>v{publication.version}</dd>
                {detail && <>
                    <dt>使用场景</dt><dd>{detail.scene || '未设置'}</dd>
                    <dt>所有者</dt><dd>{detail.owner || '未提供'}</dd>
                    <dt>可见范围</dt><dd>{detail.scopeType === 'ORGANIZATION' ? '组织' : '个人'}</dd>
                </>}
            </dl>
            {detail && <p className="wf-publication-description">{detail.description?.trim() || '暂无描述'}</p>}
            {!detail && <p className="wf-publication-description">{publication.workflowId && !workflow.isError ? '正在读取 Workflow 信息…' : 'Workflow 详情暂不可用'}</p>}
        </div>}>
        <button type="button" className="wf-version-info" aria-label={`发布版本：v${publication.version}`} onFocus={show} onBlur={hide} onClick={show} onKeyDown={event => { if (event.key === 'Escape') setOpened(false); }}><Info size={14} aria-hidden /></button>
    </Tooltip>;
}
