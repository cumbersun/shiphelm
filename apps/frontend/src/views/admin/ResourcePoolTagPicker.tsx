import { SearchSelect } from '@gate/gate-ui';
import '@/components/advanced-entity/RequirementMultiValueCell.css';
import { createContext, useContext } from 'react';
import type { ComponentProps } from 'react';
import { Tag } from '@/ui/Tag';

export type ResourcePoolTagOption = {
    value: string;
    label: string;
    description?: string;
    group?: string;
};

type ResourcePoolTagPickerProps = {
    ariaLabel: string;
    value: string;
    options: ResourcePoolTagOption[];
    emptyLabel: string;
    searchPlaceholder?: string;
    onChange: (value: string | null) => void;
};

type SelectTargetProps = Parameters<NonNullable<ComponentProps<typeof SearchSelect>['targetComponent']>>[0];

const ResourcePoolTagTargetContext = createContext({
    ariaLabel: '',
    label: '',
    description: '',
    hasValue: false,
});

function ResourcePoolTagTarget({ onClick, dropdownOpened, disabled }: SelectTargetProps) {
    const { ariaLabel, label, description, hasValue } = useContext(ResourcePoolTagTargetContext);

    return (
        <button
            type="button"
            aria-label={ariaLabel}
            aria-expanded={dropdownOpened}
            disabled={disabled}
            title={description || undefined}
            className="inline-flex max-w-full cursor-pointer items-center border-0 bg-transparent p-0"
            onClick={onClick}
        >
            {/* 与需求列表多值单元格一致：中性单色标签，空值为次级色文字。 */}
            {hasValue ? (
                <Tag variant="mono" tone="brand" className="requirement-multi-tag requirement-business-tag max-w-full">{label}</Tag>
            ) : (
                <span className="text-[13px] font-normal leading-6 text-[var(--color-text-text-tertiary)]">{label}</span>
            )}
        </button>
    );
}

export function matchesResourcePoolOptionSearch(search: string, ...values: Array<string | undefined>) {
    const query = search.trim().toLocaleLowerCase();
    return !query || values.some((value) => value?.toLocaleLowerCase().includes(query));
}

export function ResourcePoolTagPicker({
    ariaLabel,
    value,
    options,
    emptyLabel,
    searchPlaceholder = '搜索选项',
    onChange,
}: ResourcePoolTagPickerProps) {
    const selectedOption = options.find((option) => option.value === value);
    const optionsByValue = new Map(options.map((option) => [option.value, option]));
    const hasValue = Boolean(value);
    const label = hasValue ? selectedOption?.label ?? value : emptyLabel;
    const description = hasValue ? selectedOption?.description ?? '' : '';

    return (
        <ResourcePoolTagTargetContext.Provider value={{ ariaLabel, label, description, hasValue }}>
            <SearchSelect
                aria-label={ariaLabel}
                data={options}
                value={value}
                onChange={(nextValue: string | null) => onChange(nextValue || null)}
                targetComponent={ResourcePoolTagTarget}
                withSearchBox
                searchPlaceholder={searchPlaceholder}
                filter={(search, option) => {
                    const optionValue = typeof option === 'string' ? option : option.value;
                    const optionData = optionsByValue.get(optionValue);
                    const optionLabel = typeof option === 'string' ? option : option.label ?? optionValue;
                    return matchesResourcePoolOptionSearch(
                        search,
                        optionLabel,
                        optionData?.description,
                        optionData?.group,
                    );
                }}
                noDefaultIcon
                dropdownPosition="bottom-start"
                dropdownStyle={{ minWidth: 200 }}
                maxDropdownHeight="16rem"
                popoverOffset={4}
                withinPortal
                zIndex={1200}
            />
        </ResourcePoolTagTargetContext.Provider>
    );
}
