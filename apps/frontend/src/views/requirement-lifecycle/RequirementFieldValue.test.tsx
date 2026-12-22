import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it, vi } from 'vitest';
import { RequirementPriorityValue, RequirementStatusValue } from './RequirementFieldValue';
import { createRequirementManagementConfig } from '@/views/project-space/requirementManagementConfig';
import type { RequirementManagementRow } from '@/views/project-space/requirementManagementTypes';
import { resolveRequirementStatusPresentation } from './RequirementStatusIcon';

it('keeps the detail priority icon semantics for all four levels', () => {
    const { container } = render(<>{(['P0', 'P1', 'P2', 'P3'] as const).map(priority => <RequirementPriorityValue key={priority} priority={priority} />)}</>);
    expect(screen.queryByRole('button')).toBeNull();
    const values = [...container.querySelectorAll('.requirement-field-value')];
    expect(values.map(value => value.textContent)).toEqual(['P0', 'P1', 'P2', 'P3']);
    expect(values.map(value => value.querySelector('svg [fill]')?.getAttribute('fill'))).toEqual([
        'var(--color-text-text-error,#F7594B)', 'var(--color-text-text-error,#F7594B)',
        'var(--color-text-text-warning,#FF9447)', 'var(--color-text-text-success,#2BC235)',
    ]);
});

it('uses distinct lifecycle icons without replacing the current stage label', () => {
    const { container } = render(<><RequirementStatusValue status="in_progress" label="需求质量审查中" /><RequirementStatusValue status="completed" label="已完成" /><RequirementStatusValue status="terminated" label="已终止" /></>);
    expect(screen.getByText('需求质量审查中')).toBeTruthy();
    expect(screen.getByText('已完成')).toBeTruthy();
    expect(screen.getByText('已终止')).toBeTruthy();
    const icons = [...container.querySelectorAll('.requirement-field-value svg')].map(icon => icon.getAttribute('class'));
    expect(new Set(icons).size).toBe(3);
});

it('list cells stay read-only and preserve the row detail action', async () => {
    const user = userEvent.setup();
    const openDetail = vi.fn();
    const config = createRequirementManagementConfig();
    const row = { status: 'in_progress', statusText: '设计中', priority: 'P2' } as RequirementManagementRow;
    render(<div onClick={openDetail}>{config.columns.find(column => column.key === 'statusText')?.render?.(row)}{config.columns.find(column => column.key === 'priority')?.render?.(row)}</div>);
    await user.click(screen.getByText('P2'));
    await user.click(screen.getByText('设计中'));
    expect(openDetail).toHaveBeenCalledTimes(2);
    expect(screen.queryByRole('button')).toBeNull();
    expect(screen.queryByRole('combobox')).toBeNull();
});

it('completed and terminated list rows retain lifecycle overrides', () => {
    const config = createRequirementManagementConfig();
    const renderStatus = config.columns.find(column => column.key === 'statusText')!.render!;
    render(<>{renderStatus({ status: 'completed', statusText: '开发中' } as RequirementManagementRow)}{renderStatus({ status: 'terminated', statusText: '测试中' } as RequirementManagementRow)}</>);
    expect(screen.getByText('已完成')).toBeTruthy();
    expect(screen.getByText('已终止')).toBeTruthy();
    expect(screen.queryByText('开发中')).toBeNull();
    expect(screen.queryByText('测试中')).toBeNull();
});

it.each([
    ['新建', 'circle'], ['待启动', 'circle'], ['设计中', 'pencil'], ['待评审', 'clock'],
    ['排期中', 'calendar'], ['开发中', 'code'], ['测试中', 'flask'],
    ['预发测试中', 'flask-2'], ['发布中', 'rocket'], ['自定义设计验收中', 'circle-dashed'],
])('renders the stage icon for %s without changing its label', (label, icon) => {
    const { container } = render(<RequirementStatusValue status="in_progress" label={label} />);
    expect(screen.getByText(label)).toBeTruthy();
    const svg = container.querySelector('svg')!;
    expect(svg.classList.contains(`tabler-icon-${icon}`)).toBe(true);
    expect(svg.getAttribute('stroke-width')).toBe('1.5');
    expect(svg.style.color).toBe(['待评审', '排期中'].includes(label) ? 'var(--requirement-status-waiting)'
        : ['新建', '待启动'].includes(label) ? 'var(--requirement-status-neutral)' : 'var(--requirement-status-active)');
});

it.each([
    ['completed', '设计中', '已完成', 'circle-check', 'var(--requirement-status-completed)'],
    ['terminated', '发布中', '已终止', 'circle-x', 'var(--requirement-status-neutral)'],
    ['已完成', '已完成', '已完成', 'circle-check', 'var(--requirement-status-completed)'],
])('terminal %s overrides stale stage %s in the shared display', (status, label, expected, icon, color) => {
    const { container } = render(<RequirementStatusValue status={status} label={label} />);
    expect(container.textContent).toBe(expected);
    expect(container.querySelector(`.tabler-icon-${icon}`)?.getAttribute('style')).toContain(color);
});

it('preserves custom stages and does not guess lifecycle from a stage label', () => {
    expect(resolveRequirementStatusPresentation('in_progress', '已完成')).toEqual({ kind: 'inProgress', label: '已完成' });
    expect(resolveRequirementStatusPresentation('in_progress', '预发测试中')).toEqual({ kind: 'preRelease', label: '预发测试中' });
    expect(resolveRequirementStatusPresentation('in_progress', 'constructor')).toEqual({ kind: 'inProgress', label: 'constructor' });
    expect(resolveRequirementStatusPresentation('in_progress', '')).toEqual({ kind: 'inProgress', label: '进行中' });
});

it('list and filter options share the same stage label, icon and color', () => {
    const config = createRequirementManagementConfig();
    const renderStatus = config.columns.find(column => column.key === 'statusText')!.render!;
    const field = config.fields.find(field => field.key === 'status')!;
    const { container } = render(<>{renderStatus({ status: 'in_progress', statusText: '待评审' } as RequirementManagementRow)}{field.renderFilterOption!({ value: '待评审', label: '待评审' })}<RequirementStatusValue status="in_progress" label="待评审" /></>);
    const values = [...container.querySelectorAll('.requirement-field-value')];
    expect(values).toHaveLength(3);
    expect(new Set(values.map(value => value.innerHTML)).size).toBe(1);
});

it.each(['', 'unknown', 'pending'])('uses neutral color for an unclassified custom stage with lifecycle %s', (status) => {
    const { container } = render(<RequirementStatusValue status={status} label="自定义验收" />);
    expect(container.textContent).toBe('自定义验收');
    expect(container.querySelector('svg')?.style.color).toBe('var(--requirement-status-neutral)');
});
