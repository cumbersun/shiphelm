import { Tooltip } from '@gate/gate-ui';
import { getBusinessFilterPresentation } from './businessFilterPresentation';
import { IconCalendar, IconFileText, IconLink, IconListTree, IconUser, IconHash } from '@/ui/icons';
import { Tag } from '@/ui/Tag';
import type { EntityFieldDef, SelectOption } from './advancedEntityTypes';

export function renderFieldIcon(field: Pick<EntityFieldDef, 'type' | 'filterIcon'>) {
    const Icon = field.type === 'user' || field.type === 'mine' ? IconUser
        : field.type === 'date' ? IconCalendar : field.type === 'number' ? IconHash
            : field.type === 'relation' ? IconLink : field.type === 'enum' ? IconListTree : IconFileText;
    return <span className="filter-option-icon" aria-hidden>{field.filterIcon ?? <Icon size={14} stroke={1.5} />}</span>;
}

export function renderValueLabel(option: SelectOption, field?: EntityFieldDef, asTag = false) {
    const presentation = getBusinessFilterPresentation(option, field);
    if (presentation.unavailable) {
        return <Tooltip label={presentation.tooltip} multiline position="top" zIndex={1700} enterDelay={400}
            classNames={{ tooltip: 'requirement-toolbar-summary-tooltip' }}>
            <span className="inline-flex min-w-0 max-w-full text-text-text-secondary" data-business-name-unavailable={option.value}>
                {asTag
                    ? <Tag variant="status" tone="muted" className="filter-value-tag"><span className="truncate text-text-text-secondary">{presentation.label}</span></Tag>
                    : <span className="truncate">{presentation.label}</span>}
            </span>
        </Tooltip>;
    }
    if (field?.renderFilterOption) return field.renderFilterOption(option);
    const label = <>{field?.type === 'user' && (option.avatarUrl
        ? <img src={option.avatarUrl} alt="" className="filter-option-avatar" />
        : <IconUser size={14} stroke={1.5} aria-hidden />)}<span>{option.label}</span></>;
    return asTag
        ? <Tag variant="status" tone="muted" className="filter-value-tag">{label}</Tag>
        : <span className="filter-option-label">{label}</span>;
}
