import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import type { ReactElement } from 'react';
import { ResourcePoolModuleBusinessPrerequisite, ResourcePoolModulePicker } from './ResourcePoolModulePicker';
import type { ResourcePoolTagOption } from './ResourcePoolTagPicker';

vi.mock('@gate/gate-ui', async () => {
    const React = await import('react');

    return {
        Tooltip: ({ label, children }: { label?: React.ReactNode; children: React.ReactNode }) => (
            <>
                {label === '暂无可选模块' ? (
                    <span data-testid="module-picker-tooltip" data-tooltip-title={String(label)}>
                        {children}
                    </span>
                ) : children}
                <span data-testid="tooltip-content" hidden>{label}</span>
            </>
        ),
        MultiSelect: ({ data, value, onChange, onDropdownOpen, onDropdownClose, targetComponent: Target, dropdownStyle, nothingFound, disabled }: {
            data: ResourcePoolTagOption[];
            value: string[];
            onChange: (value: string[]) => void;
            onDropdownOpen: () => void;
            onDropdownClose: () => void;
            targetComponent: (props: { onClick: () => void; dropdownOpened?: boolean; value?: string[]; disabled?: boolean }) => ReactElement;
            dropdownStyle?: React.CSSProperties;
            nothingFound?: React.ReactNode;
            disabled?: boolean;
        }) => {
            const [opened, setOpened] = React.useState(false);
            const toggle = () => {
                if (opened) {
                    onDropdownClose();
                    setOpened(false);
                } else {
                    onDropdownOpen();
                    setOpened(true);
                }
            };

            return (
                <>
                    <Target onClick={toggle} dropdownOpened={opened} value={value} disabled={disabled} />
                    {opened ? (
                        <div role="listbox" style={dropdownStyle}>
                            {data.length > 0 ? data.map((option) => {
                                const selected = value.includes(option.value);
                                return (
                                    <button
                                        key={option.value}
                                        type="button"
                                        aria-label={option.group ? `${option.group} ${option.label}` : option.label}
                                        aria-pressed={selected}
                                        onClick={() => onChange(selected ? value.filter((item) => item !== option.value) : [...value, option.value])}
                                    >
                                        {option.label}
                                    </button>
                                );
                            }) : nothingFound}
                        </div>
                    ) : null}
                </>
            );
        },
    };
});

it('selects multiple grouped modules and keeps the dropdown at least 200px wide', async () => {
    const onChange = vi.fn().mockResolvedValue(true);
    const options: ResourcePoolTagOption[] = [
        { value: 'module-a', label: '通用模块', group: '业务线 A' },
        { value: 'module-b', label: '通用模块', group: '业务线 B' },
    ];

    render(
        <ResourcePoolModulePicker ariaLabel="Ada模块" value={[]} options={options} emptyLabel="无" onChange={onChange} />,
    );

    fireEvent.click(screen.getByRole('button', { name: 'Ada模块' }));
    const listbox = screen.getByRole('listbox');
    expect((listbox as HTMLElement).style.minWidth).toBe('200px');
    const choices = within(listbox);
    fireEvent.click(choices.getByRole('button', { name: '业务线 A 通用模块' }));
    expect(onChange).not.toHaveBeenCalled();
    fireEvent.click(within(screen.getByRole('listbox')).getByRole('button', { name: '业务线 B 通用模块' }));
    expect(onChange).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Ada模块' }));
    await waitFor(() => {
        expect(onChange).toHaveBeenCalledTimes(1);
        expect(onChange).toHaveBeenLastCalledWith(['module-a', 'module-b']);
    });
});

it('disables the trigger and shows a tooltip when no modules are available', () => {
    render(
        <ResourcePoolModulePicker ariaLabel="Ada模块" value={[]} options={[]} emptyLabel="无" onChange={vi.fn()} />,
    );

    const trigger = screen.getByRole('button', { name: 'Ada模块' });
    expect((trigger as HTMLButtonElement).disabled).toBe(true);
    expect(trigger.getAttribute('aria-expanded')).toBe('false');
    expect(trigger.querySelector('svg')).toBeNull();
    expect(screen.getByTestId('module-picker-tooltip').getAttribute('data-tooltip-title')).toBe('暂无可选模块');
    expect(screen.getByTestId('module-picker-tooltip').contains(trigger)).toBe(true);

    fireEvent.click(trigger);
    expect(screen.queryByRole('listbox')).toBeNull();
});

it('opens business-line selection from the module prerequisite prompt', () => {
    const onSelectBusinessLine = vi.fn();
    render(
        <ResourcePoolModuleBusinessPrerequisite ariaLabel="Ada模块，选择业务线" onSelectBusinessLine={onSelectBusinessLine} />,
    );

    fireEvent.click(screen.getByRole('button', { name: 'Ada模块，选择业务线' }));

    expect(onSelectBusinessLine).toHaveBeenCalledTimes(1);
});

it('shows the first selected module with a count and full-path tooltip for all selected modules', () => {
    const options: ResourcePoolTagOption[] = [
        { value: 'module-a', label: '通用模块', group: '业务线 A', description: '空间 / 一级业务线 / 业务线 A / 通用模块' },
        { value: 'module-b', label: '通用模块', group: '业务线 B', description: '空间 / 一级业务线 / 业务线 B / 通用模块' },
    ];

    render(
        <ResourcePoolModulePicker ariaLabel="Ada模块" value={['module-a', 'module-b']} options={options} emptyLabel="无" onChange={vi.fn()} />,
    );

    const moduleList = screen.getByRole('list', { name: '已选模块' });
    const summaryRows = within(moduleList).getAllByRole('listitem');
    expect(summaryRows.map((row) => row.textContent)).toEqual(['通用模块', '+1']);
    expect(moduleList.classList.contains('flex-col')).toBe(false);
    const tooltipRows = screen.getByTestId('tooltip-content').firstElementChild as HTMLElement;
    expect(Array.from(tooltipRows.children).map((row) => row.textContent)).toEqual([
        '空间 / 一级业务线 / 业务线 A / 通用模块',
        '空间 / 一级业务线 / 业务线 B / 通用模块',
    ]);
});
