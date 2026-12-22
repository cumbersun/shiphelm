import { MultiSelect, Tooltip } from '@gate/gate-ui';
import { createContext, useContext, useEffect, useRef, useState } from 'react';
import type { ComponentProps } from 'react';
import { EmptyState } from '@/ui/EmptyState';
import { ResourcePoolCompactTagList } from './ResourcePoolCompactTagList';
import type { ResourcePoolTagOption } from './ResourcePoolTagPicker';

type ResourcePoolModulePickerProps = {
    ariaLabel: string;
    value: string[];
    options: ResourcePoolTagOption[];
    emptyLabel: string;
    onChange: (value: string[]) => Promise<boolean>;
};

type MultiSelectTargetProps = Parameters<NonNullable<ComponentProps<typeof MultiSelect>['targetComponent']>>[0];

type SelectedModuleDisplay = { id: string; name: string; path: string };

export function ResourcePoolModuleBusinessPrerequisite({ ariaLabel, onSelectBusinessLine }: {
    ariaLabel: string;
    onSelectBusinessLine: () => void;
}) {
    return (
        <button
            type="button"
            aria-label={ariaLabel}
            title="点击选择业务线，之后即可选择模块"
            className="inline-flex cursor-pointer items-center rounded border-0 bg-transparent p-0 text-left text-[13px] font-normal leading-6 text-[var(--color-text-text-tertiary)] hover:text-[var(--color-text-text-secondary)]"
            onClick={onSelectBusinessLine}
        >
            请先选择业务线
        </button>
    );
}

const ResourcePoolModuleTargetContext = createContext<{
    ariaLabel: string;
    emptyLabel: string;
    selectedModules: SelectedModuleDisplay[];
    hasValue: boolean;
    hasOptions: boolean;
}>({ ariaLabel: '', emptyLabel: '', selectedModules: [], hasValue: false, hasOptions: false });

function ResourcePoolModuleTarget({ onClick, dropdownOpened, disabled }: MultiSelectTargetProps) {
    const { ariaLabel, emptyLabel, selectedModules, hasValue, hasOptions } = useContext(ResourcePoolModuleTargetContext);

    const trigger = (
        <button
            type="button"
            aria-label={ariaLabel}
            aria-expanded={hasOptions ? dropdownOpened : false}
            disabled={disabled || !hasOptions}
            className={`flex max-w-full items-center gap-1 border-0 bg-transparent p-0 text-left ${disabled || !hasOptions ? 'cursor-not-allowed' : 'cursor-pointer'}`}
            onClick={onClick}
        >
            {hasValue ? (
                <ResourcePoolCompactTagList
                    ariaLabel="已选模块"
                    items={selectedModules.map(({ name, path }) => ({ label: name, tooltipLabel: path }))}
                    emptyLabel={emptyLabel}
                />
            ) : (
                <span className="text-[13px] font-normal leading-6 text-[var(--color-text-text-tertiary)]">{emptyLabel}</span>
            )}
        </button>
    );

    if (!hasOptions) {
        return (
            <Tooltip label="暂无可选模块">
                <span className="inline-flex max-w-full">{trigger}</span>
            </Tooltip>
        );
    }

    return trigger;
}

export function ResourcePoolModulePicker({ ariaLabel, value, options, emptyLabel, onChange }: ResourcePoolModulePickerProps) {
    const [draftValue, setDraftValue] = useState(value);
    const [saving, setSaving] = useState(false);
    const draftValueRef = useRef(value);
    const serverValueRef = useRef(value);
    const dropdownOpenRef = useRef(false);

    useEffect(() => {
        const changed = value.length !== serverValueRef.current.length
            || value.some((moduleId, index) => moduleId !== serverValueRef.current[index]);
        if (!changed) return;

        serverValueRef.current = value;
        if (!dropdownOpenRef.current) {
            draftValueRef.current = value;
            setDraftValue(value);
        }
    }, [value]);

    const handleDraftChange = (nextValue: string[]) => {
        draftValueRef.current = nextValue;
        setDraftValue(nextValue);
    };

    const handleDropdownClose = () => {
        dropdownOpenRef.current = false;
        const nextValue = draftValueRef.current;
        const unchanged = nextValue.length === serverValueRef.current.length
            && nextValue.every((moduleId, index) => moduleId === serverValueRef.current[index]);
        if (unchanged) return;

        setSaving(true);
        void onChange(nextValue)
            .then((saved) => {
                if (!saved) {
                    draftValueRef.current = serverValueRef.current;
                    setDraftValue(serverValueRef.current);
                }
            })
            .catch(() => {
                draftValueRef.current = serverValueRef.current;
                setDraftValue(serverValueRef.current);
            })
            .finally(() => setSaving(false));
    };

    const hasValue = draftValue.length > 0;
    const hasOptions = options.length > 0;
    const selectedModules = draftValue.map((moduleId) => {
        const option = options.find((item) => item.value === moduleId);
        const name = option?.label ?? moduleId;
        return {
            id: moduleId,
            name,
            path: option?.description ?? (option?.group ? `${option.group} / ${name}` : name),
        };
    });

    return (
        <ResourcePoolModuleTargetContext.Provider value={{ ariaLabel, emptyLabel, selectedModules, hasValue, hasOptions }}>
            <MultiSelect
                aria-label={ariaLabel}
                data={options}
                value={draftValue}
                onChange={handleDraftChange}
                onDropdownOpen={() => { dropdownOpenRef.current = true; }}
                onDropdownClose={handleDropdownClose}
                targetComponent={ResourcePoolModuleTarget}
                nothingFound={<EmptyState variant="compact" label="无匹配模块" />}
                disabled={saving || !hasOptions}
                noDefaultIcon
                dropdownPosition="bottom-start"
                dropdownStyle={{ minWidth: 200 }}
                maxDropdownHeight="16rem"
                popoverOffset={4}
                withinPortal
                zIndex={1200}
            />
        </ResourcePoolModuleTargetContext.Provider>
    );
}
