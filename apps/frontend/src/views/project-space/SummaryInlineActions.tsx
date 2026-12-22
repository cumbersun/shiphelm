import { Button as GateButton } from '@gate/gate-ui';

export interface SummaryInlineActionsProps {
    saving: boolean;
    onConfirm: () => void;
    onCancel: () => void;
    className?: string;
}

/**
 * 摘要内联编辑的取消 / 确认按钮，浮在编辑框右下角。
 *
 * 两个按钮都在 mousedown 阶段 preventDefault：编辑框仍然保留「失焦即保存」，
 * 不阻止焦点转移的话，点「取消」会先被 blur 保存一遍，取消就形同虚设；
 * 「确认」若不拦，blur 和点击会各发一次保存请求。
 */
export function SummaryInlineActions({ saving, onConfirm, onCancel, className }: SummaryInlineActionsProps) {
    return (
        <div
            className={`flex items-center gap-1${className ? ` ${className}` : ''}`}
            onMouseDown={(event) => event.preventDefault()}
            onClick={(event) => event.stopPropagation()}
        >
            <GateButton
                type="secondary"
                size="xxs"
                disabled={saving}
                aria-label="取消编辑摘要"
                onClick={onCancel}
            >
                取消
            </GateButton>
            <GateButton
                type="primary"
                size="xxs"
                loading={saving}
                aria-label="保存摘要"
                onClick={onConfirm}
            >
                确认
            </GateButton>
        </div>
    );
}
