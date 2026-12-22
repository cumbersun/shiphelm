import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { MetricsOutlierFilter } from './MetricsOutlierFilter';
import { DEFAULT_DELIVERY_OUTLIER_CONFIG } from './metricsOutlierRules';

function Harness({ onApply = vi.fn() }: { onApply?: ReturnType<typeof vi.fn> }) {
    const [rules, setRules] = useState(DEFAULT_DELIVERY_OUTLIER_CONFIG);
    const [checked, setChecked] = useState(true);
    return <MetricsOutlierFilter checked={checked} rules={rules} onCheckedChange={setChecked}
        onRulesChange={value => { setRules(value); onApply(value); }} />;
}

describe('outlier configuration', () => {
    it('applies thresholds only after confirmation and retains them when toggled off', () => {
        const onApply = vi.fn();
        render(<Harness onApply={onApply} />);
        fireEvent.click(screen.getByRole('button', { name: '配置排除异常' }));
        expect(screen.getByLabelText('交付周期下限（天）')).toHaveProperty('value', '0.1');
        expect(screen.getByLabelText('交付周期上限（天）')).toHaveProperty('value', '31');
        fireEvent.change(screen.getByLabelText('交付周期上限（天）'), { target: { value: '40' } });
        expect(onApply).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '应用' }));
        expect(onApply).toHaveBeenLastCalledWith({ ...DEFAULT_DELIVERY_OUTLIER_CONFIG, deliveryCycleMaxDays: 40 });
        expect(screen.getByText('交付 0.1–40 天')).toBeTruthy();
        fireEvent.click(screen.getByRole('checkbox', { name: '排除异常' }));
        expect(screen.getByRole('checkbox')).toHaveProperty('checked', false);
        expect(screen.getByText('交付 0.1–40 天')).toBeTruthy();
    });

    it('rejects invalid ranges and empty input, cancels edits and restores defaults', () => {
        const onApply = vi.fn();
        render(<Harness onApply={onApply} />);
        fireEvent.click(screen.getByRole('button', { name: '配置排除异常' }));
        fireEvent.change(screen.getByLabelText('交付周期下限（天）'), { target: { value: '40' } });
        fireEvent.click(screen.getByRole('button', { name: '应用' }));
        expect(screen.getByRole('alert')).toBeTruthy();
        expect(onApply).not.toHaveBeenCalled();
        fireEvent.change(screen.getByLabelText('交付周期下限（天）'), { target: { value: '' } });
        fireEvent.click(screen.getByRole('button', { name: '应用' }));
        expect(onApply).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '取消' }));
        fireEvent.click(screen.getByRole('button', { name: '配置排除异常' }));
        expect(screen.getByLabelText('交付周期下限（天）')).toHaveProperty('value', '0.1');
        fireEvent.change(screen.getByLabelText('阶段等待上限（天）'), { target: { value: '12' } });
        fireEvent.click(screen.getByRole('button', { name: '恢复默认' }));
        fireEvent.click(screen.getByRole('button', { name: '应用' }));
        expect(onApply).toHaveBeenLastCalledWith(DEFAULT_DELIVERY_OUTLIER_CONFIG);
    });
});
