import { useState, type ComponentProps } from 'react';
import { Input, Select, SearchSelect, SearchMultiSelect } from '@gate/gate-ui';
import { IconSearch } from './icons';
import { CascaderOptionLabel } from './CascaderOptionViews';
import { PropertyMenuFeedback } from './PropertyMenuFeedback';
import { PropertySelectOption } from './PropertySelectOption';
import { PROPERTY_OPTION_CLASS, PROPERTY_SEARCH_CLASS, propertyMenuProps } from './propertyPresentation';

type MenuKind = Parameters<typeof propertyMenuProps>[0];
const menuClasses = { dropdown: PROPERTY_SEARCH_CLASS, option: PROPERTY_OPTION_CLASS };

/** Shared menu defaults. Business data, selection rules and commit timing stay with the field. */
export function PropertySelect({ menuKind = 'enum', classNames, search, ...props }: ComponentProps<typeof Select> & {
    menuKind?: MenuKind;
    search?: { value: string; onChange: (value: string) => void; placeholder: string };
}) {
    const [opened, setOpened] = useState(Boolean(props.defaultDropdownOpened));
    const close = () => { setOpened(false); props.onDropdownClose?.(); };
    return <Select size="xs" h={30} allowDeselect={false} noDefaultIcon withinPortal zIndex={1300}
        {...propertyMenuProps(menuKind)} dropdownPosition="bottom-start" maxDropdownHeight={260}
        nothingFound={<PropertyMenuFeedback />}
        {...props}
        dropdownOpened={props.dropdownOpened ?? opened}
        onDropdownOpen={() => { setOpened(true); props.onDropdownOpen?.(); }}
        onDropdownClose={close}
        renderOption={props.renderOption ?? (({ option, checked }) => {
            const label = typeof option === 'string' ? option : option.label ?? option.value;
            return <PropertySelectOption checked={checked}><CascaderOptionLabel text={label}>{label}</CascaderOptionLabel></PropertySelectOption>;
        })}
        topSection={search ? <div className="p-2"><Input size="xs" h={32} autoFocus
            value={search.value} placeholder={search.placeholder}
            leftSection={<IconSearch size={14} stroke={2} className="text-[var(--color-text-text-secondary)]" aria-hidden />}
            onPointerDown={event => event.stopPropagation()} onMouseDown={event => event.stopPropagation()} onClick={event => event.stopPropagation()}
            onChange={event => search.onChange(event.currentTarget.value)} /></div> : props.topSection}
        onKeyDownCapture={event => {
            props.onKeyDownCapture?.(event);
            if (event.defaultPrevented || event.key !== 'Escape' || event.nativeEvent.isComposing || event.keyCode === 229) return;
            event.preventDefault(); event.stopPropagation(); close();
        }} classNames={{ ...menuClasses, ...classNames }} />;
}

export function PropertySearchSelect({ menuKind = 'standard', classNames, ...props }: ComponentProps<typeof SearchSelect> & { menuKind?: MenuKind }) {
    return <SearchSelect {...propertyMenuProps(menuKind)} withSearchBox triggerSearchBoxFocus withCloseButton={false}
        allowDeselect={false} withinPortal zIndex={1300} dropdownPosition="bottom-start" maxDropdownHeight={300}
        nothingFound={<PropertyMenuFeedback />} {...props} classNames={{ ...menuClasses, ...classNames }} />;
}

export function PropertyMultiSelect({ menuKind = 'standard', classNames, ...props }: ComponentProps<typeof SearchMultiSelect> & { menuKind?: MenuKind }) {
    return <SearchMultiSelect {...propertyMenuProps(menuKind)} withSearchBox triggerSearchBoxFocus withCloseButton={false}
        withinPortal zIndex={1300} dropdownPosition="bottom-start" maxDropdownHeight={300}
        nothingFound={<PropertyMenuFeedback />} {...props} classNames={{ ...menuClasses, ...classNames }} />;
}
