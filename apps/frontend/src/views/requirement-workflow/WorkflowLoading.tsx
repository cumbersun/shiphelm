import { Skeleton } from '@gate/gate-ui';
import { ConversationLoading } from '../local-conversation/ConversationLoading';
import { WorkflowLayout, WorkflowResultPanel, WorkflowSidebar } from './WorkflowLayout';
import type { RuntimeField } from './runtimeApi';
import './workflow.css';
import './manualWorkflow.css';
import './workflowLoading.css';
import '../local-conversation/execution.css';

export function WorkflowStepsLoading() {
    return <div role="status" aria-label="正在加载流程步骤" aria-busy="true" className="wf-skeleton wf-steps-skeleton"><div aria-hidden="true">
        <div className="wf-side-title"><Skeleton w="65%" h={14} /></div>{[0, 1, 2, 3, 4].map(row => <div className="wf-skeleton-row" key={row}><Skeleton w={14} h={14} radius={99} /><Skeleton w={`${60 + row % 3 * 10}%`} h={12} /></div>)}
    </div></div>;
}

export function WorkflowResultLoading({ kind = 'documents', fields = [] }: { kind?: 'form' | 'documents' | 'review' | 'preview'; fields?: RuntimeField[] | null }) {
    const label = { form: '正在准备表单', documents: '正在加载文档产物', review: '正在加载审核材料', preview: '正在读取文档' }[kind];
    return <div role="status" aria-label={label} aria-busy="true" className={`wf-skeleton wf-result-skeleton wf-skeleton-${kind}`}><div aria-hidden="true">
        {kind === 'preview' ? <><Skeleton w="46%" h={20} />{[88, 96, 74, 90, 68, 82].map((width, i) => <Skeleton key={i} w={`${width}%`} h={13} />)}</> : kind === 'form' ?
            (fields?.length ? fields : Array.from({ length: 5 }, (_, index) => ({ fieldKey: String(index), formType: 'TEXT' }))).map(field => <div className="wf-skeleton-field" key={field.fieldKey}><Skeleton w="60%" h={12} /><Skeleton w="100%" h={['RICH_TEXT', 'TEXTAREA'].includes(field.formType) ? 96 : 32} radius={6} /></div>) :
            [0, 1, 2].map(row => <div className="wf-skeleton-card" key={row}>
                {kind === 'review' && <Skeleton w={14} h={14} radius={3} />}<Skeleton w={18} h={18} radius={4} /><div><Skeleton w={`${78 - row * 10}%`} h={13} /><Skeleton w="45%" h={11} /></div>
            </div>)}
    </div></div>;
}

/** Keep the real panel wrappers mounted while only the selected node is loading. */
export function WorkflowStepLoading() {
    return <><main className="wf-manual-start wf-node-loading"><ConversationLoading /><div aria-hidden="true" className="wf-composer-skeleton"><Skeleton w="100%" h={94} radius={16} /></div></main>
        <WorkflowResultPanel label="Workflow 节点内容"><header className="wf-result-head" aria-hidden="true"><Skeleton w="45%" h={14} /></header><div className="wf-result-scroll"><WorkflowResultLoading /></div></WorkflowResultPanel></>;
}

export function WorkflowLoading({ controlsTarget }: { controlsTarget?: HTMLElement | null }) {
    return <WorkflowLayout controlsTarget={controlsTarget}><WorkflowSidebar><WorkflowStepsLoading /></WorkflowSidebar><WorkflowStepLoading /></WorkflowLayout>;
}

export function WorkflowRefreshNotice({ error, retry, busy }: { error?: string; retry: () => void; busy?: boolean }) {
    if (!error) return null;
    return <div className="wf-refresh-notice" role="alert"><span>刷新失败，已保留当前内容。{error}</span><button type="button" disabled={busy} onClick={retry}>{busy ? '重试中…' : '重试刷新'}</button></div>;
}
