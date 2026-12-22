/** Research keeps stable output IDs while allowing names and required flags to change. @owner Codrive */
import { Input, Textarea } from '@gate/gate-ui';
import type { WorkflowNode } from './workflowTypes';
export function ResearchNodeConfig({ node, onChange }: { node: WorkflowNode; onChange: (patch: Partial<WorkflowNode>) => void }) {
    return <div className="workflow-inspector-form">
        <label className="workflow-field"><span>节点名称</span><Input value={node.name} onChange={event => onChange({ name: event.currentTarget.value })} /></label>
        <label className="workflow-field"><span>节点说明</span><Textarea value={node.description} onChange={event => onChange({ description: event.currentTarget.value })} /></label>
        {(node.outputs || []).map(output => <div className="workflow-field" key={output.id}>
            <span>{output.id === 'report' ? '竞品报告' : '证据图片'} · 文件</span>
            <Input aria-label={`${output.id}显示名称`} value={output.name} maxLength={80} onChange={event => onChange({ outputs: node.outputs?.map(item => item.id === output.id ? { ...item, name: event.currentTarget.value } : item) })} />
            <label><input type="checkbox" checked={output.required} onChange={event => onChange({ outputs: node.outputs?.map(item => item.id === output.id ? { ...item, required: event.currentTarget.checked } : item) })} /> 必交产物</label>
        </div>)}
        <p className="workflow-config-hint">通过 Cosignal 执行调研，登记报告和图片后人工确认。</p>
    </div>;
}
