import { PROPERTY_NEUTRAL_ICON_CLASS } from './propertyPresentation';
import { IconCalendar, IconFileText, IconLayoutGrid, IconLanguage, IconLanguageOff, IconCheck } from './icons';
const props = { size: 16, stroke: 1.5, 'aria-hidden': true as const, className: `shrink-0 ${PROPERTY_NEUTRAL_ICON_CLASS}` };
export function PropertyCalendarIcon() { return <IconCalendar {...props} />; }
export function PropertyProjectIcon() { return <IconFileText {...props} />; }
export function PropertyTypeIcon() { return <IconLayoutGrid {...props} />; }
export function PropertyLanguageIcon({ involved = true }: { involved?: boolean }) {
    const Icon = involved ? IconLanguage : IconLanguageOff;
    return <Icon {...props} />;
}
export function PropertyOptionCheck({ checked = true }: { checked?: boolean }) {
    return <IconCheck size={16} stroke={1.5} aria-hidden className="shrink-0 text-[var(--color-text-text-primary)]" style={{ visibility: checked ? 'visible' : 'hidden' }} />;
}
