import type { StepDetail } from './runtimeApi';

export function WorkflowProjectionNotice({ projection }: { projection?: StepDetail['aiProjection'] }) {
    if (!projection) return null;
    const issues = projection.issues || [];
    const repairing = projection.repairState === 'PENDING' || projection.repairState === 'QUEUED';
    if (!issues.length && !projection.error && !repairing && !projection.repairMessage) return null;
    return <div className="wf-projection-notice">
        {!!projection.savedOutputIds?.length && !!issues.length && <p role="status">已保存 {projection.savedOutputIds.length} 项产物，以下产物未保存。</p>}
        {issues.length ? <ul aria-label="产物登记错误">{issues.map((issue, index) => <li role="alert" key={`${issue.outputId || 'result'}-${index}`}>
            <strong>{issue.outputName || issue.outputId || '结果格式'}：</strong>{issue.message}
        </li>)}</ul> : projection.error && <p role="alert">{projection.error}</p>}
        {repairing ? <p role="status">正在自动修复产物格式（仅一次），已保存的产物会保留。</p> : projection.repairMessage && <p role="status">{projection.repairMessage}</p>}
    </div>;
}
