import { useState } from 'react';
import { Button, Checkbox, Input } from '@gate/gate-ui';
import { Dialog } from '@/ui/Dialog';
import { DEFAULT_DELIVERY_OUTLIER_CONFIG, DELIVERY_OUTLIER_KEYS, isValidDeliveryOutlierConfig, type DeliveryOutlierConfig } from './metricsOutlierRules';

const labels: Record<keyof DeliveryOutlierConfig, string> = {
    deliveryCycleMinDays: '交付周期下限（天）',
    deliveryCycleMaxDays: '交付周期上限（天）',
    deliveryStageWaitMaxDays: '阶段等待上限（天）',
};

function draftOf(rules: DeliveryOutlierConfig) {
    return {
        deliveryCycleMinDays: String(rules.deliveryCycleMinDays),
        deliveryCycleMaxDays: String(rules.deliveryCycleMaxDays),
        deliveryStageWaitMaxDays: String(rules.deliveryStageWaitMaxDays),
    };
}

export function MetricsOutlierFilter({ checked, rules, onCheckedChange, onRulesChange }: {
    checked: boolean;
    rules: DeliveryOutlierConfig;
    onCheckedChange: (checked: boolean) => void;
    onRulesChange: (rules: DeliveryOutlierConfig) => void;
}) {
    const [open, setOpen] = useState(false);
    const [draft, setDraft] = useState(() => draftOf(rules));
    const [error, setError] = useState('');
    return (
        <div className="flex flex-wrap items-center gap-2">
            <Checkbox label="排除异常" checked={checked} onChange={event => onCheckedChange(event.currentTarget.checked)} />
            <span className="text-xs text-[var(--app-text-muted)]">交付 {rules.deliveryCycleMinDays}–{rules.deliveryCycleMaxDays} 天</span>
            <Dialog open={open} onOpenChange={(next) => {
                if (next) { setDraft(draftOf(rules)); setError(''); }
                setOpen(next);
            }}>
                <Dialog.Trigger><Button type="secondary" size="sm" aria-label="配置排除异常">配置</Button></Dialog.Trigger>
                <Dialog.Content type="sm" title="排除异常配置">
                    <Dialog.Body className="flex flex-col gap-4">
                        <p className="m-0 text-sm text-[var(--app-text-muted)]">低于交付周期下限、高于上限，或任一核心阶段等待超过上限的需求会被排除，边界值保留。配置仅在勾选“排除异常”时生效。</p>
                        {DELIVERY_OUTLIER_KEYS.map(key => (
                            <div key={key} className="flex flex-col gap-2">
                                <label htmlFor={`metrics-${key}`} className="text-sm text-[var(--app-text)]">{labels[key]}</label>
                                <Input id={`metrics-${key}`} htmlType="number" min={0} step="any" value={draft[key]}
                                    onChange={event => { setDraft(current => ({ ...current, [key]: event.target.value })); setError(''); }} />
                            </div>
                        ))}
                        {error && <p role="alert" className="m-0 text-sm text-[var(--app-danger)]">{error}</p>}
                    </Dialog.Body>
                    <Dialog.Footer>
                        <Button type="secondary" onClick={() => { setDraft(draftOf(DEFAULT_DELIVERY_OUTLIER_CONFIG)); setError(''); }}>恢复默认</Button>
                        <Dialog.Close><Button type="secondary">取消</Button></Dialog.Close>
                        <Button type="primary" onClick={() => {
                            const next: DeliveryOutlierConfig = {
                                deliveryCycleMinDays: Number(draft.deliveryCycleMinDays),
                                deliveryCycleMaxDays: Number(draft.deliveryCycleMaxDays),
                                deliveryStageWaitMaxDays: Number(draft.deliveryStageWaitMaxDays),
                            };
                            if (DELIVERY_OUTLIER_KEYS.some(key => !draft[key].trim()) || !isValidDeliveryOutlierConfig(next)) {
                                setError('请输入有效天数：下限不能小于 0，上限须大于 0，且交付周期上限不能小于下限。');
                                return;
                            }
                            onRulesChange(next);
                            setOpen(false);
                        }}>应用</Button>
                    </Dialog.Footer>
                </Dialog.Content>
            </Dialog>
        </div>
    );
}
