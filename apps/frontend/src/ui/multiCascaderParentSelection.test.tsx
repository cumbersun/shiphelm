import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { useState } from 'react';
import { BusinessLineMultiCascader } from '../components/BusinessLineMultiCascader';
import { MultiCascaderSelect } from './MultiCascaderSelect';

vi.mock('@/ui', async () => {
    const module = await import('./MultiCascaderSelect');
    return { MultiCascaderSelect: module.MultiCascaderSelect };
});

describe('MultiCascaderSelect parent values', () => {
    it('removes an individual selected business line from the trigger', () => {
        const onChange = vi.fn();
        render(
            <MultiCascaderSelect
                options={[
                    { value: 'business-a', label: '业务线 A' },
                    { value: 'business-b', label: '业务线 B' },
                ]}
                defaultValue={['business-a', 'business-b']}
                onChange={onChange}
            />,
        );

        fireEvent.click(screen.getByRole('button', { name: '清除业务线 A' }));

        expect(onChange).toHaveBeenLastCalledWith(
            ['business-b'],
            [expect.objectContaining({ value: 'business-b', label: '业务线 B' })],
        );
        expect(screen.queryByRole('button', { name: '清除业务线 A' })).toBeNull();
    });

    it('clears every selected business line from the trigger', () => {
        const onChange = vi.fn();
        render(
            <MultiCascaderSelect
                options={[
                    { value: 'business-a', label: '业务线 A' },
                    { value: 'business-b', label: '业务线 B' },
                ]}
                defaultValue={['business-a', 'business-b']}
                onChange={onChange}
            />,
        );

        fireEvent.click(screen.getByRole('button', { name: '清除选择' }));

        expect(onChange).toHaveBeenLastCalledWith([], []);
        expect(screen.queryByRole('button', { name: '清除业务线 A' })).toBeNull();
        expect(screen.queryByRole('button', { name: '清除业务线 B' })).toBeNull();
    });

    it('selects a parent value without cascading into its active children when requested', () => {
        const onChange = vi.fn();

        render(
            <MultiCascaderSelect
                options={[{
                    value: 'business-a',
                    label: 'A',
                    children: [
                        { value: 'child-a', label: '子业务线 A' },
                        { value: 'child-b', label: '子业务线 B' },
                    ],
                }]}
                defaultValue={[]}
                defaultOpened
                data-testid="business-line-select"
                selectParentAsValue
                onChange={onChange}
            />,
        );

        fireEvent.click(screen.getByTestId('business-line-select-option-business-a'));

        expect(onChange).toHaveBeenLastCalledWith(['business-a'], [expect.objectContaining({ value: 'business-a' })]);
        expect(screen.getByTestId('business-line-select-option-business-a').getAttribute('data-selected')).toBe('true');
    });

    it('continues cascading to descendants when parent-child selection is requested', () => {
        const onChange = vi.fn();

        render(
            <MultiCascaderSelect
                options={[{
                    value: 'business-a',
                    label: 'A',
                    children: [
                        { value: 'child-a', label: '子业务线 A' },
                        { value: 'child-b', label: '子业务线 B' },
                    ],
                }]}
                selectParentChildren
                defaultOpened
                data-testid="business-line-select"
                onChange={onChange}
            />,
        );

        fireEvent.click(screen.getByTestId('business-line-select-option-business-a'));

        expect(onChange).toHaveBeenLastCalledWith(
            ['child-a', 'child-b'],
            [
                expect.objectContaining({ value: 'child-a' }),
                expect.objectContaining({ value: 'child-b' }),
            ],
        );
    });

    it('toggles a parent value without changing child selection and opens its child column', () => {
        const onChange = vi.fn();
        const options = [{
            value: 'business-a',
            label: 'A',
            children: [
                { value: 'child-a', label: '子业务线 A' },
                { value: 'child-b', label: '子业务线 B' },
            ],
        }];
        function ControlledBusinessLinePicker() {
            const [value, setValue] = useState<string[]>(['child-a']);
            return (
                <MultiCascaderSelect
                    options={options}
                    value={value}
                    defaultOpened
                    data-testid="business-line-select"
                    selectParentAsValue
                    onChange={(nextValue) => {
                        onChange(nextValue);
                        setValue(nextValue);
                    }}
                />
            );
        }

        render(<ControlledBusinessLinePicker />);
        const parentOption = screen.getByTestId('business-line-select-option-business-a');

        fireEvent.click(parentOption);
        expect(onChange).toHaveBeenLastCalledWith(['child-a', 'business-a']);
        expect(parentOption.getAttribute('data-selected')).toBe('true');
        expect(screen.getByTestId('business-line-select-option-business-a-child-a').getAttribute('data-selected')).toBe('true');
        expect(screen.getByTestId('business-line-select-option-business-a-child-b').getAttribute('data-selected')).not.toBe('true');

        fireEvent.click(parentOption);
        expect(onChange).toHaveBeenLastCalledWith(['child-a']);
        expect(parentOption.getAttribute('data-selected')).not.toBe('true');
        expect(screen.getByTestId('business-line-select-option-business-a-child-a').getAttribute('data-selected')).toBe('true');
        expect(screen.getByTestId('business-line-select-option-business-a-child-b').getAttribute('data-selected')).not.toBe('true');
    });

    it.each([false, true])('toggles a business parent without changing its children when disabled=%s', (childrenDisabled) => {
        const onChange = vi.fn();
        const options = [{
            value: 'business-a',
            label: 'A',
            children: [
                { value: 'child-a', label: '子业务线 A', disabled: childrenDisabled },
                { value: 'child-b', label: '子业务线 B', disabled: childrenDisabled },
            ],
        }];
        function ControlledBusinessLinePicker() {
            const [value, setValue] = useState(['child-a', 'child-b']);
            return (
                <BusinessLineMultiCascader
                    options={options}
                    value={value}
                    defaultDropdownOpened
                    onChange={(nextValue) => {
                        onChange(nextValue);
                        setValue(nextValue ?? []);
                    }}
                />
            );
        }

        render(<ControlledBusinessLinePicker />);

        const parentOption = screen.getByRole('button', { name: 'A' });
        fireEvent.click(parentOption);
        expect(onChange).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('checkbox', { name: '选择A' }));

        expect(onChange).toHaveBeenLastCalledWith(['child-a', 'child-b', 'business-a']);
        expect(parentOption.getAttribute('data-selected')).toBe('true');
        expect(screen.getByRole('button', { name: '子业务线 A' }).getAttribute('data-selected')).toBe('true');
        expect(screen.getByRole('button', { name: '子业务线 B' }).getAttribute('data-selected')).toBe('true');

        fireEvent.click(screen.getByRole('checkbox', { name: '选择A' }));

        expect(onChange).toHaveBeenLastCalledWith(['child-a', 'child-b']);
        expect(parentOption.getAttribute('data-selected')).not.toBe('true');
        expect(screen.getByRole('button', { name: '子业务线 A' }).getAttribute('data-selected')).toBe('true');
        expect(screen.getByRole('button', { name: '子业务线 B' }).getAttribute('data-selected')).toBe('true');
    });
});
