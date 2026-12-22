import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

function declarations(file: string, selector: string) {
    const values: Record<string, string> = {};
    const css = readFileSync(new URL(file, import.meta.url), 'utf8');
    for (const [, selectors, body] of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
        if (!selectors.trim().split(',').map(value => value.trim()).includes(selector)) continue;
        for (const declaration of body.split(';')) {
            const colon = declaration.indexOf(':');
            if (colon !== -1) values[declaration.slice(0, colon).trim()] = declaration.slice(colon + 1).trim();
        }
    }
    return values;
}

test('task title wrappers do not introduce inline baseline space', () => {
    for (const selector of ['.requirement-task-title', '.requirement-task-title > div', '.requirement-task-title > div > span']) {
        const style = declarations('./requirementDetailSchedule.css', selector);
        assert.equal(style.display, 'flex');
        assert.equal(style['align-items'], 'center');
    }
});

test('release selector hover uses the same borderless soft feedback as the date field', () => {
    const style = declarations('./requirementDetailSchedule.css', '.requirement-task-release-select:hover:not(:disabled)');
    assert.equal(style.border, '0 !important');
    assert.equal(style['box-shadow'], 'none !important');
    assert.match(style.background, /--color-cmpt-button-soft-active/);
    const source = readFileSync(new URL('./TaskReleaseFields.tsx', import.meta.url), 'utf8');
    assert.match(source, /input: 'requirement-task-release-select /);
});

test('today footer has a compact explicit line height and symmetric padding', () => {
    const style = declarations('./AssigneeScheduleRangePicker.css', '.assignee-schedule-range-picker-dropdown .ant-picker-footer');
    assert.equal(style.padding, '4px var(--assignee-schedule-panel-pad-x)');
    assert.equal(style['line-height'], '24px');
    const action = declarations('./AssigneeScheduleRangePicker.css', '.assignee-schedule-range-picker-dropdown .ant-picker-ranges > li');
    assert.equal(action['line-height'], '24px');
});
