import { IconAlertTriangle } from '@/ui/icons';
import './workflowOutputError.css';

/** A step-wide projection failure applies across output tabs; keep existing outputs visible. */
export function WorkflowOutputError({ error }: { error?: string | null }) {
    if (!error) return null;
    return <div className="wf-output-error" role="alert">
        <IconAlertTriangle size={16} aria-hidden />
        <div>
            <strong>本次 AI 产物未通过校验</strong>
            <p>请在对话中要求 AI 按当前节点要求重新生成。</p>
            <details key={error}><summary>查看详情</summary><p>{error}</p></details>
        </div>
    </div>;
}
