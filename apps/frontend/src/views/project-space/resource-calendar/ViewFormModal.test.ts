import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(new URL('./ViewFormModal.tsx', import.meta.url), 'utf8');
const globalStyles = readFileSync(new URL('../../../index.css', import.meta.url), 'utf8');

test('uses 400-weight form labels with a 4px control gap', () => {
    assert.equal((source.match(/mb-1/g) ?? []).length, 6);
    assert.doesNotMatch(source, /mb-2[^\n]*font-medium/);
    assert.doesNotMatch(source, /mb-1[^\n]*font-medium/);
});

test('adds the annotated 8px between the modal title and form content', () => {
    assert.match(source, /header: '[^']*!pb-6[^']*'/);
    assert.doesNotMatch(source, /header: '[^']*!pb-4[^']*'/);
});

test('uses the provided 12px people-range information icon', () => {
    assert.match(source, /function PeopleRangeInfoIcon/);
    assert.match(source, /width="12"/);
    assert.match(source, /height="12"/);
    assert.match(source, /viewBox="0 0 12 12"/);
    assert.match(source, /M6 11C8\.76142 11 11 8\.76142 11 6/);
    assert.doesNotMatch(source, /InfoCircleFilled/);
});

test('uses the shared Gate date range picker while preserving Dayjs form state', () => {
    assert.match(source, /import \{ ManagementDateRangePicker \}/);
    assert.match(source, /<ManagementDateRangePicker/);
    assert.match(source, /formState\.dateRange\?\.\[0\]\.toDate\(\)/);
    assert.match(source, /dayjs\(value\[0\]\)/);
    assert.doesNotMatch(source, /const \{ RangePicker \} = DatePicker/);
    assert.doesNotMatch(source, /<RangePicker/);
});

test('keeps the date trigger within the responsive field width with room for its hover ring', () => {
    assert.match(source, /className="w-full p-px sm:w-\[calc\(\(100%_-_12px\)\/2\)\]"/);
    assert.match(source, /<ManagementDateRangePicker[\s\S]*?w="100%"/);
    assert.doesNotMatch(source, /<ManagementDateRangePicker[\s\S]*?w="358px"/);
});

test('vertically centers empty people selectors', () => {
    assert.match(
        globalStyles,
        /\.resource-calendar-people-trigger \{[\s\S]*?align-items: center;/,
    );
    assert.doesNotMatch(
        globalStyles,
        /\.resource-calendar-people-trigger \{[\s\S]*?align-items: flex-start;/,
    );
});

test('keeps modal people selectors at the annotated 40px height', () => {
    assert.match(
        globalStyles,
        /\.resource-calendar-people-trigger \{[\s\S]*?min-height: 40px;/,
    );
});

test('keeps a half-picked date range so the second date can still be selected', () => {
    assert.match(source, /const \[dateRangeDraft, setDateRangeDraft\] = useState/);
    assert.match(source, /<ManagementDateRangePicker[\s\S]*?value=\{dateRangeDraft\}/);
    assert.match(source, /setDateRangeDraft\(nextDraft\)/);
});
