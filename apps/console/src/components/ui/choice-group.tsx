/** Console-owned selection cards, with Radix radio keyboard and focus semantics. */
import type { Option } from './option-label';
import { OptionLabel } from './option-label';
import * as Radio from '@radix-ui/react-radio-group';
export function ChoiceGroup({ value, onValueChange, label, disabled, options, required, invalid, describedBy }: {
    value: string; onValueChange: (value: string) => void; label: string; disabled?: boolean; required?: boolean; invalid?: boolean; describedBy?: string;
    options: Option[];
}) {
    return <Radio.Root value={value} onValueChange={onValueChange} disabled={disabled} aria-label={label} aria-required={required} aria-invalid={invalid} aria-describedby={describedBy} className="choice-group">
        {options.map((option) => <Radio.Item key={option.value} value={option.value} className="choice-option">
            <span className="choice-indicator"><Radio.Indicator className="choice-dot" /></span>
            <span><span className="block font-medium"><OptionLabel options={options} value={option.value} /></span>{option.description && <span className="muted-text mt-1 block text-caption">{option.description}</span>}</span>
        </Radio.Item>)}
    </Radio.Root>;
}
