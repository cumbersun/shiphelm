import { useEffect, useRef, useState } from 'react';
import styles from './FieldTypeSelect.module.css';
import { SearchInput } from '@/ui/SearchInput';
import { Select, Tabs, type SelectProps } from '@gate/gate-ui';
import type { EntityFieldDef } from './advancedEntityTypes';
import { availableFieldTypeCategories, groupFieldsByType, isFieldVisibleInPicker, matchesFieldType, type FieldTypeCategory } from './fieldTypeCategory';

export function FieldTypeTabs({ fields, value, onChange }: {
    fields: EntityFieldDef[]; value: FieldTypeCategory; onChange: (value: FieldTypeCategory) => void;
}) {
    const categories = availableFieldTypeCategories(fields);
    return <div className={styles.categories} onMouseDown={(event) => event.preventDefault()}>
        <Tabs className={styles.root} type="primary" size="sm" removeTabsPx removeAnimation aria-label="字段类型分类"
            value={categories.some((item) => item.value === value) ? value : 'all'}
            onChange={(next) => { if (next) onChange(next as FieldTypeCategory); }}
            classNames={{ list: styles.list, tab: styles.tab }}>
            <Tabs.List>{categories.map((item) => <Tabs.Tab key={item.value} value={item.value}>{item.label}</Tabs.Tab>)}</Tabs.List>
        </Tabs>
    </div>;
}

/** Keep the full option lookup so switching categories never changes the selected label. */
export function FieldTypeSelect({ fields, filter, onDropdownClose, searchAriaLabel = '搜索筛选字段', ...props }: SelectProps & { fields: EntityFieldDef[]; searchAriaLabel?: string }) {
    const [category, setCategory] = useState<FieldTypeCategory>('all');
    const [search, setSearch] = useState('');
    const [opened, setOpened] = useState(false);
    const searchContainerRef = useRef<HTMLDivElement>(null);
    const dropdownOpened = props.dropdownOpened ?? opened;
    useEffect(() => {
        if (!dropdownOpened) return;
        // Let the Select finish focusing its trigger before moving to the portal search.
        const frame = requestAnimationFrame(() => searchContainerRef.current?.querySelector('input')?.focus({ preventScroll: true }));
        return () => cancelAnimationFrame(frame);
    }, [dropdownOpened]);
    const keys = new Set(props.data?.map((item) => typeof item === 'string' ? item : item.value));
    const available = fields.filter((field) => keys.has(field.key) && isFieldVisibleInPicker(field));
    const activeCategory = availableFieldTypeCategories(available).some((item) => item.value === category) ? category : 'all';
    const options = new Map(props.data.map((item) => [typeof item === 'string' ? item : item.value, item]));
    const groupedData = groupFieldsByType(available).flatMap((group) => group.fields.map((field) => {
        const item = options.get(field.key)!;
        const { group: _group, ...option } = typeof item === 'string' ? { value: item, label: item, group: undefined } : { group: undefined, ...item };
        return activeCategory === 'all' ? { ...option, group: group.label } : option;
    }));
    // Keep unknown saved options in the lookup; the field filter below hides them.
    const knownKeys = new Set(available.map((field) => field.key));
    const data = [...groupedData, ...props.data.filter((item) => !knownKeys.has(typeof item === 'string' ? item : item.value))];
    return <Select {...props} inlineSearchable={false}
        data={data}
        renderGroup={(group) => <span className={styles.groupLabel}>{group?.group}</span>}
        onInput={(event) => { setCategory('all'); props.onInput?.(event); }}
        topSection={<div>
            <div ref={searchContainerRef} className={styles.searchRow} onMouseDown={(event) => event.stopPropagation()}><SearchInput size="xs" h={28} className="!rounded-[6px]" styles={{ input: { height: 28, minHeight: 28, borderRadius: 6, fontSize: 13, fontWeight: 400, lineHeight: '20px' } }} aria-label={searchAriaLabel} placeholder="搜索字段" value={search}
                onChange={(event) => { setSearch(event.target.value); setCategory('all'); }} onClear={() => setSearch('')} /></div>
            <FieldTypeTabs fields={available} value={activeCategory} onChange={setCategory} />
        </div>}
        filter={(keyword, option) => {
            const key = typeof option === 'string' ? option : option.value;
            const field = available.find((item) => item.key === key);
            return Boolean(field && matchesFieldType(field, activeCategory, search || keyword)) && (!filter || filter(keyword, option));
        }}
        onDropdownOpen={() => { setOpened(true); props.onDropdownOpen?.(); }}
        onDropdownClose={() => { setOpened(false); setSearch(''); setCategory('all'); onDropdownClose?.(); }} />;
}
