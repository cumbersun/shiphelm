import { useState } from 'react';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { ThemeProvider } from '@gate/gate-ui';
import { AdvancedFilterBuilder } from '@/components/advanced-entity/AdvancedFilterBuilder';
import type { EntityFieldDef, FilterGroup } from '@/components/advanced-entity/advancedEntityTypes';
import type { QueryEntityMetadata } from '../requirementManagementQueryAdapter';
import { withProjectFilterPresentation } from './projectFilterPresentation';
import { QueryViewTypeTag } from '@/components/QueryViewTypeTag';

vi.unmock('@gate/gate-ui');
beforeEach(() => vi.stubGlobal('matchMedia', vi.fn((media: string) => ({ matches: false, media,
    addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn() }))));
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });
const makeMetadata = (fields: EntityFieldDef[]) => ({ fields, schema: {}, collaboratorOptions: [], loadFieldOptions: vi.fn() }) as unknown as QueryEntityMetadata;

it.each([
    ['health_status', '健康度', 'normal', '进展正常'],
    ['status', '项目状态', 'APPROVED', '已立项'],
])('shows the detail icon in %s options and retains its raw value after selection', async (key, label, value, optionLabel) => {
    const onChange = vi.fn();
    const metadata = makeMetadata([{ key, label, type: 'enum', operators: ['eq'], options: [{ value, label: optionLabel }] }]);
    const presented = withProjectFilterPresentation('project', metadata);
    function Harness() {
        const [filter, setFilter] = useState<FilterGroup>({ type: 'group', logic: 'and', children: [{ type: 'condition', field: key, op: 'eq', value: '' }] });
        return <ThemeProvider><AdvancedFilterBuilder fields={presented.fields} value={filter} onChange={next => { onChange(next); setFilter(next!); }} /></ThemeProvider>;
    }
    render(<Harness />);
    const user = userEvent.setup();
    await user.click(screen.getByPlaceholderText('请选择目标值'));
    const option = await screen.findByRole('option', { name: optionLabel });
    expect(option.querySelector('svg')).not.toBeNull();
    await user.click(option);
    expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ children: [expect.objectContaining({ field: key, op: 'eq', value })] }));
    expect(metadata.fields[0].renderFilterOption).toBeUndefined();
});

it('leaves unrelated entities and fields untouched, including related-item status', () => {
    const fields: EntityFieldDef[] = ['project_type', 'project_level', 'benefit_achievement', 'tasks.status'].map(key => ({ key, label: key, type: 'enum', operators: ['eq'] }));
    const metadata = makeMetadata(fields);
    expect(withProjectFilterPresentation('bug', metadata)).toBe(metadata);
    expect(withProjectFilterPresentation('project', metadata).fields).toEqual(fields);
});

it.each([['condition', '条件视图', '按数据范围条件自动汇集'], ['fixed', '固定视图', '手动添加指定工作项']])('explains %s on the tag itself', async (type, label, description) => {
    render(<ThemeProvider><QueryViewTypeTag type={type} /></ThemeProvider>);
    const trigger = screen.getByLabelText(`${label}说明`);
    expect(trigger.textContent).toBe(label);
    expect(trigger.querySelector('svg')).toBeNull();
    fireEvent.mouseEnter(trigger);
    expect((await screen.findByRole('tooltip')).textContent).toContain(description);
});
