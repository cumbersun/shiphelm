import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(new URL('./AdvancedFilterBuilder.tsx', import.meta.url), 'utf8');
// Draft, nested Escape and focus behavior are tested with real controls in AdvancedFilterPopover.test.tsx.

test('allows filtering the condition field selector by its visible label', () => {
    assert.match(
        source,
        /<FieldTypeSelect[\s\S]*?value=\{condition\.field\}[\s\S]*?data=\{fieldOptions\}/,
    );
    assert.match(source, /nothingFound=\{[\s\S]*?EmptyState variant="compact" label="暂无匹配字段"/);
});

test('debounces searchable value-provider options and delegates filtering to the endpoint', () => {
    assert.match(
        source,
        /field\.optionsSearchable && normalizedKeyword[\s\S]*?window\.setTimeout\(loadOptions, 300\)/,
    );
    assert.match(source, /loadFieldOptions\(field\.key, normalizedKeyword\)/);
    assert.match(source, /disableInternalSearch=\{Boolean\(field\.optionsSearchable\)\}/);
    assert.match(source, /onSearchChange=\{field\.optionsSearchable \? setKeyword : undefined\}/);
});

test('uses Gate UI controls for filter actions and ordinary values', () => {
    assert.match(source, /Button as GateButton/);
    assert.match(source, /Input as GateInput/);
    assert.match(source, /NumberInput as GateNumberInput/);
    assert.match(source, /Select as GateSelect/);
    assert.match(source, /SearchMultiSelect as GateSearchMultiSelect/);
});

test('uses Gate date pickers above the filter popover for date values', () => {
    assert.match(source, /ManagementDatePicker, ManagementDateRangePicker/);
    assert.match(source, /const FILTER_DATE_PICKER_Z_INDEX = 1500/);
    assert.match(
        source,
        /<ManagementDateRangePicker[\s\S]*?withinPortal[\s\S]*?zIndex=\{FILTER_DATE_PICKER_Z_INDEX\}/,
    );
    assert.match(
        source,
        /<ManagementDatePicker[\s\S]*?withinPortal[\s\S]*?zIndex=\{FILTER_DATE_PICKER_Z_INDEX\}/,
    );
    assert.doesNotMatch(source, /import \{ Cascader, DatePicker \} from 'antd'/);
    assert.doesNotMatch(source, /<DatePicker(?:\.RangePicker)?/);
});

test('keeps a partially selected date range until the end date is chosen', () => {
    assert.match(source, /function FilterDateRangeValue/);
    assert.match(source, /const \[draftValue, setDraftValue\] = useState<\[Date \| null, Date \| null\]>/);
    assert.match(
        source,
        /const nextDates = dates \?\? \[null, null\];[\s\S]*?setDraftValue\(nextDates\);[\s\S]*?value: nextDates.some\(Boolean\) \? nextDates.map/,
    );
    assert.doesNotMatch(
        source,
        /value: dates\?\.\[0\] && dates\[1\][\s\S]*?: undefined/,
    );
});

test('keeps long operator labels visible in the dropdown', () => {
    assert.match(
        source,
        /<GateSelect[\s\S]*?\{\.\.\.FILTER_VALUE_DROPDOWN_PROPS\}[\s\S]*?value=\{condition\.op\}[\s\S]*?data=\{operatorOptions\}/,
    );
});

test('caps filter dropdown width and only enables the full-label tooltip when text overflows', () => {
    assert.match(source, /const FILTER_DROPDOWN_MAX_WIDTH = 500/);
    assert.match(
        source,
        /const FILTER_DROPDOWN_MIDDLEWARES:[\s\S]*?size: \{[\s\S]*?rects\.reference\.width[\s\S]*?elements\.floating\.style\.minWidth[\s\S]*?elements\.floating\.style\.maxWidth/,
    );
    assert.match(
        source,
        /const FILTER_VALUE_DROPDOWN_PROPS = \{[\s\S]*?option: '!min-w-0 !max-w-full !whitespace-nowrap'[\s\S]*?popoverWidth: 'max-content' as const[\s\S]*?popoverMaxWidth: FILTER_DROPDOWN_MAX_WIDTH[\s\S]*?middlewares: FILTER_DROPDOWN_MIDDLEWARES[\s\S]*?renderOption: renderFilterDropdownOption[\s\S]*?zIndex: 1500/,
    );
    assert.doesNotMatch(source, /middlewares: \{ size: true \}/);
    assert.match(source, /function OverflowTooltipText[\s\S]*?scrollWidth - textElement\.clientWidth > 1[\s\S]*?disabled=\{!overflowing\}[\s\S]*?className="block min-w-0 flex-1 truncate text-\[12px\] font-normal/);
    assert.match(source, /<OverflowTooltipText>\{optionLabel\}<\/OverflowTooltipText>/);
    assert.doesNotMatch(source, /placeholder="搜索并选择(?:目标值|人员)"/);
    assert.match(source, /searchPlaceholder="搜索目标值"/);
    assert.match(source, /searchPlaceholder="搜索人员"/);
});

test('uses normalized select data for filter value pickers', () => {
    assert.match(source, /ensureSelectOptionsForValues/);
    assert.match(source, /mergeFilterConditionOptions/);
    assert.match(source, /normalizeSelectOptions/);
    assert.match(source, /const displayOptions = useMemo/);
    assert.match(source, /updateFilterConditionValue/);
});

test('selects the chosen parent business-line value in multi-value filters', () => {
    assert.match(source, /<BusinessLineMultiCascader[\s\S]*?selectParentAsValue/);
    assert.doesNotMatch(source, /selectParentChildren/);
});

test('keeps the hierarchical target-value popover above the filter panel', () => {
    assert.match(source, /<CascaderSelect[\s\S]*?maxWidth=\{FILTER_DROPDOWN_MAX_WIDTH\}[\s\S]*?zIndex=\{1500\}/);
    assert.match(source, /<CascaderSelect[\s\S]*?searchable[\s\S]*?searchPlaceholder="搜索目标值"/);
    assert.match(source, /renderOption=\{\(option\) => \([\s\S]*?<OverflowTooltipText>\{option\.label\}<\/OverflowTooltipText>/);
    assert.match(source, /renderValue=\{\(selectedOptions\) => \([\s\S]*?text-\[12px\] font-normal/);
});

test('renders the custom target for hierarchical multi-value filters', () => {
    assert.match(source, /function createCascaderMultiValueTarget/);
    assert.match(source, /targetComponent=\{createCascaderMultiValueTarget\(displayOptions, '请选择目标值'\)\}/);
});

test('allows adding nested condition groups from the root and nested levels', () => {
    assert.match(source, /const addGroup = \(\) =>/);
    assert.match(source, /onClick=\{addGroup\}/);
    assert.match(source, /添加条件组/);
    assert.match(source, /\{onRemove \? \([\s\S]*?删除组/);
});

test('filter menus can flip within the viewport instead of being squeezed below the input', () => {
    assert.match(source, /withinPortal: true/);
    assert.match(source, /flip: \{ boundary: \[\], rootBoundary: 'viewport', padding: 8 \}/);
    assert.match(source, /shift: \{ boundary: \[\], rootBoundary: 'viewport' \}/);
    assert.match(source, /size: \{\s*boundary: \[\],\s*rootBoundary: 'viewport'/);
    assert.match(source, /--filter-dropdown-max-height/);
    assert.match(source, /maxDropdownHeight: 'min\(300px, var\(--filter-dropdown-max-height, 300px\)\)'/);
});
