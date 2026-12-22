import { useRef } from 'react';
import type { FilterGroup } from '@/components/advanced-entity/advancedEntityTypes';
import { trackUsage, usageId, useUsageExposure } from './usage';

type Control = 'filter' | 'group';
export function filterFields(group?: FilterGroup): string[] {
    return group?.children.flatMap(child => child.type === 'group' ? filterFields(child) : [child.field]) ?? [];
}
export function useQueryUsage(surface: string, section: string, filterKey?: string, groupKey?: string) {
    const panels = useRef({ filter: '', group: '' });
    const pending = useRef<{ key: string; apply_id: string }>();
    const dimensions = { surface, section };
    useUsageExposure('query_control_view', filterKey, { ...dimensions, control: 'filter' });
    useUsageExposure('query_control_view', groupKey, { ...dimensions, control: 'group' });
    function open(control: Control) {
        const id = usageId();
        panels.current[control] = id;
        trackUsage('query_panel_open', { ...dimensions, control, panel_id: id });
    }
    function apply(control: Control, fields: string[], resultKey?: string, fromPanel = true) {
        const apply_id = usageId();
        const dims = {
            ...dimensions, control, apply_id,
            apply_mode: surface === 'requirement_detail' || !fromPanel ? 'immediate' : 'confirm',
            panel_id: fromPanel ? panels.current[control] || undefined : undefined,
        };
        trackUsage('query_apply', { ...dims, action: fields.length ? 'apply' : 'clear' });
        for (const field_key of new Set(fields)) trackUsage('query_apply_field', { ...dims, field_key });
        pending.current = resultKey && fields.length ? { key: resultKey, apply_id } : undefined;
    }
    function finish(key: string, total: number | undefined, failed = false) {
        const operation = pending.current;
        if (!operation || operation.key !== key || (!failed && total === undefined)) return;
        pending.current = undefined;
        trackUsage('query_result', { ...dimensions, apply_id: operation.apply_id,
            result: failed ? 'fail' : 'success', zero_results: failed ? undefined : total === 0 });
    }
    return { open, apply, finish };
}
