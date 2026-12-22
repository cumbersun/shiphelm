import { Switch } from '@gate/gate-ui';

export function WorkflowConversationPolicy({ value, onChange }: { value: boolean; onChange: (value: boolean) => void }) {
    return <label className="workflow-output-switch-field"><span>允许多会话</span><Switch aria-label="允许多会话" checked={value} onChange={event => onChange(event.currentTarget.checked)} /></label>;
}
