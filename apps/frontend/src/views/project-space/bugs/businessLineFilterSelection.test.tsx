import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { AdvancedFilterBuilder } from '@/components/advanced-entity/AdvancedFilterBuilder';
import type { EntityFieldDef, FilterGroup } from '@/components/advanced-entity/advancedEntityTypes';

vi.mock('@/ui', async () => ({
    CascaderSelect: (await import('@/ui/CascaderSelect')).CascaderSelect,
    MultiCascaderSelect: (await import('@/ui/MultiCascaderSelect')).MultiCascaderSelect,
    PopupMenu: () => null,
}));

describe('business line equality filter', () => {
    it.each([
        ['lead_business', '主导业务线'],
        ['collaborator_business', '协作业务线'],
    ])('includes an all-inactive parent and its children in the in filter for %s', (fieldKey, fieldLabel) => {
        const onChange = vi.fn();
        const fields: EntityFieldDef[] = [{
            key: fieldKey,
            label: fieldLabel,
            type: 'enum',
            operators: ['eq', 'in'],
            options: [{
                value: 'parent',
                label: '一级神',
                children: [
                    { value: 'child-a', label: '烈空坐', inactive: true },
                    { value: 'child-b', label: '盖欧卡', inactive: true },
                ],
            }],
        }];
        const filter: FilterGroup = {
            type: 'group',
            logic: 'and',
            children: [{ type: 'condition', field: fieldKey, op: 'eq' }],
        };

        render(<AdvancedFilterBuilder fields={fields} value={filter} onChange={onChange} />);
        fireEvent.click(screen.getByRole('combobox', { name: '请选择目标值' }));
        fireEvent.click(screen.getByRole('button', { name: '一级神' }));

        expect(onChange).toHaveBeenLastCalledWith({
            ...filter,
            children: [{
                type: 'condition',
                field: fieldKey,
                op: 'in',
                value: ['parent', 'child-a', 'child-b'],
                dicts: { parent: '一级神', 'child-a': '烈空坐', 'child-b': '盖欧卡' },
            }],
        });
    });
});
