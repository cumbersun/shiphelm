import assert from 'node:assert/strict';
import test from 'node:test';
import {
  CREATABLE_GROUP_TYPE_OPTIONS,
  formatGroupType,
  groupTypeOptionsForForm,
  isGroupTypeLocked,
} from './groupTypeOptions';

test('formats the system-managed OWNER group without exposing it during creation', () => {
  assert.equal(formatGroupType('OWNER'), 'Owner 组');
  assert.equal(
    CREATABLE_GROUP_TYPE_OPTIONS.some((option) => option.value === 'OWNER'),
    false,
  );
});

test('keeps an existing OWNER group visible and locks its type', () => {
  assert.deepEqual(groupTypeOptionsForForm('OWNER'), [
    { value: 'OWNER', label: 'Owner 组' },
  ]);
  assert.equal(isGroupTypeLocked('OWNER'), true);
  assert.equal(isGroupTypeLocked('NORMAL'), false);
});
