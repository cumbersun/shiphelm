import type { EntityFieldDef } from '@/components/advanced-entity/advancedEntityTypes';
import type { QueryEntityMetadata } from '../requirementManagementQueryAdapter';
import { ProjectHealthStatusCell } from './detail/sidebar/projectHealthIcons';
import { ProjectStatusIcon } from './create/projectCreateOptions';

/** Add presentation at the UI boundary; keep option values, labels and query metadata intact. */
export function withProjectFilterPresentation(queryEntity: string, metadata: QueryEntityMetadata): QueryEntityMetadata {
    if (queryEntity !== 'project') return metadata;
    return { ...metadata, fields: metadata.fields.map((field): EntityFieldDef => {
        const key = field.key.replace(/_/g, '').toLowerCase();
        if (key === 'healthstatus') return { ...field, renderFilterOption: option => (
            <ProjectHealthStatusCell value={option.value} label={option.label} />
        ) };
        if (key === 'status' || key === 'projectstatus') return { ...field, renderFilterOption: option => (
            <span className="flex min-w-0 items-center gap-2">
                <ProjectStatusIcon status={option.value} /><span className="truncate">{option.label}</span>
            </span>
        ) };
        return field;
    }) };
}
