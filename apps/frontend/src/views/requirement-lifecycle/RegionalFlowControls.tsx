import { Radio } from '@gate/gate-ui';
import type { RegionalFlowControlKey, RegionalFlowState } from '@/types/requirementWorkflow';

const controls: Array<[RegionalFlowControlKey, string]> = [
    ['assessment', '是否需要需求评估'],
    ['localReview', '是否需要本地审核'],
    ['development', '是否开启研发流程'],
    ['preRelease', '是否需要预发验证'],
    ['localAcceptance', '是否需要本地验收'],
];

export function RegionalFlowControls({ state, saving, onToggle }: {
    state?: RegionalFlowState;
    saving?: boolean;
    onToggle: (control: RegionalFlowControlKey, enabled: boolean) => void;
}) {
    return <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-2">
        {controls.map(([key, label]) => {
            const control = state?.[key];
            if (!control) return null;
            const disabled = saving || Boolean(control.disabledReason);
            return <span key={key} title={control.disabledReason} tabIndex={control.disabledReason ? 0 : undefined}>
                <Radio
                    label={label}
                    checked={control.enabled}
                    disabled={disabled}
                    size={12}
                    textSize={12}
                    gap={6}
                    onClick={() => { if (!disabled) onToggle(key, !control.enabled); }}
                    onChange={() => {}}
                />
            </span>;
        })}
    </div>;
}
