import { useRequirementQuery, useProjectsQuery, useAllUsersQuery } from '@/api/requirementApi';
import { getEditableBusinessTreeCascaderOptions, useBusinessTreeQuery, type BusinessLineCascaderOption } from '@/api/parentBusinessApi';
import { useIterationsQuery, formatIterationOptionLabel } from '@/api/iterationApi';
import type { FormValue, RuntimeField } from './runtimeApi';

/** Only configured fields participate in dependency edits and submission. */
export function changeWorkflowField(values: Record<string, FormValue>, key: string, value: FormValue): Record<string, FormValue> {
    const next = { ...values, [key]: value };
    if (key === 'lead_business_id' && value !== values[key]) {
        if ('iteration_id' in values) next.iteration_id = '';
        if (Array.isArray(values.collaboration_business_ids)) next.collaboration_business_ids = values.collaboration_business_ids.filter(id => id !== value);
    }
    return next;
}

export function useWorkflowFieldOptions(requirementId: string, fields: RuntimeField[], values: Record<string, FormValue>) {
    const dynamic = fields.some(field => field.optionsSource);
    const requirement = useRequirementQuery(dynamic ? requirementId : undefined);
    const spaceId = requirement.data?.spaceId;
    const hasSource = (source: string) => fields.some(field => field.optionsSource === source);
    const projects = useProjectsQuery(spaceId ? { spaceId } : undefined, { enabled: hasSource('PROJECTS') && Boolean(spaceId) });
    const needsBusinesses = hasSource('BUSINESS_LINES') || hasSource('ITERATIONS');
    const businesses = useBusinessTreeQuery(spaceId, { enabled: needsBusinesses && Boolean(spaceId) });
    const flattened: BusinessLineCascaderOption[] = [];
    const visit = (options: BusinessLineCascaderOption[]) => options.forEach(option => {
        if (!option.nonSelectable) flattened.push(option);
        if (option.children) visit(option.children);
    });
    visit(getEditableBusinessTreeCascaderOptions(businesses.data?.list ?? []));
    const lead = String(values.lead_business_id ?? requirement.data?.leadBusinessId ?? '');
    const mode = flattened.find(option => option.value === lead)?.iterationType;
    const iterationType = mode === 'week' || mode === 'biweek' ? mode : undefined;
    const iterations = useIterationsQuery(iterationType ? { iterationType } : undefined, { enabled: hasSource('ITERATIONS') && Boolean(iterationType) });
    const users = useAllUsersQuery({ status: 'ACTIVE' }, { enabled: hasSource('USERS') });
    const resolved = fields.map(field => {
        if (!field.optionsSource) return field;
        let options: NonNullable<RuntimeField['options']> = [];
        if (field.optionsSource === 'PROJECTS') options = (projects.data?.list ?? []).map(project => ({ value: project.id, displayName: project.name }));
        if (field.optionsSource === 'BUSINESS_LINES') options = flattened.filter(option => field.fieldKey !== 'collaboration_business_ids' || option.value !== lead).map(option => ({ value: option.value, displayName: option.title || option.label, disabled: option.disabled }));
        if (field.optionsSource === 'ITERATIONS') options = (iterations.data?.list ?? []).slice().sort((a, b) => String(a.startDate).localeCompare(String(b.startDate))).flatMap(iteration => iteration.id ? [{ value: iteration.id, displayName: formatIterationOptionLabel(iteration) }] : []);
        if (field.optionsSource === 'USERS') options = (users.data ?? []).map(user => ({ value: user.id, displayName: user.username || user.userKey || user.id, avatarUrl: user.avatarUrl }));
        // Keep the existing selection readable even if it is no longer selectable.
        const current = values[field.fieldKey];
        for (const id of Array.isArray(current) ? current : typeof current === 'string' && current ? [current] : []) {
            if (!options.some(option => option.value === id)) {
                const label = field.fieldKey === 'project_id' && id === requirement.data?.projectId ? requirement.data.projectName
                    : field.fieldKey === 'iteration_id' && id === requirement.data?.iterationId ? requirement.data.iterationName : undefined;
                options.push({ value: id, displayName: label || id, disabled: true });
            }
        }
        if (field.formType === 'SINGLE_SELECT' && !field.required) options.unshift({ value: '', displayName: '不选择' });
        return { ...field, options };
    });
    const queries = [requirement, ...(hasSource('PROJECTS') ? [projects] : []), ...(needsBusinesses ? [businesses] : []), ...(hasSource('ITERATIONS') && iterationType ? [iterations] : []), ...(hasSource('USERS') ? [users] : [])];
    return { fields: resolved, loading: dynamic && queries.some(query => query.isFetching), error: dynamic && queries.some(query => query.isError), retry: () => Promise.all(queries.map(query => query.refetch())) };
}
