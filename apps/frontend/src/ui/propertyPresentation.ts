import './propertyDisplay.css';

/** Shared property typography and menu density. Business values remain unchanged. */
/** Neutral field icons must not inherit the darker value text color. */
export const PROPERTY_NEUTRAL_ICON_CLASS = 'text-[var(--color-text-text-secondary,#84888c)]';
export const PROPERTY_VALUE_TEXT_CLASS = 'min-w-0 truncate select-none text-[12px] property-value-weight leading-[16px] text-[var(--detail-property-text)]';
export const PROPERTY_MUTED_TEXT_CLASS = 'min-w-0 truncate select-none text-[12px] property-value-weight leading-[16px] text-[var(--color-text-text-tertiary)]';
export const PROPERTY_COUNT_CLASS = 'property-count';
export const PROPERTY_OPTION_CLASS = 'property-option !min-h-8 !py-0 !px-2 !text-[13px] !font-normal !leading-[18px]';
export const PROPERTY_SEARCH_CLASS = 'property-search property-menu';
export function propertyPersonName(name: string) { return name.split('-')[0].trim() || name; }
export function propertyCategoryPath(value: string) { return value.split('/').map(part => part.trim()).join(' / '); }

/** Content-sized property menus; do not let SearchMultiSelect turn max height into min height. */
export function propertyMenuProps(kind: 'standard' | 'enum' | 'people' | 'project' | 'requirement' | 'tag' | 'iteration' = 'standard') {
    const width = { standard: 280, enum: 240, iteration: 320, people: 340, project: 360, requirement: 480, tag: 300 }[kind];
    return {
        popoverWidth: `min(${width}px, calc(100vw - 32px))`,
        popoverMaxWidth: 'calc(100vw - 32px)',
        minDropdownHeight: 0,
    } as const;
}
