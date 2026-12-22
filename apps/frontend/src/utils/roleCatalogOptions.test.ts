import assert from 'node:assert/strict';
import test from 'node:test';
import { buildRoleCatalogOptions } from './roleCatalogOptions.ts';

test('builds unique role options from the API catalog', () => {
    assert.deepEqual(buildRoleCatalogOptions([
        { roleKey: 'DEV', roleName: '开发' },
        { roleKey: 'RD', roleName: '研发' },
        { roleKey: 'DEV', roleName: '重复项' },
        { roleKey: '  ', roleName: '无效项' },
    ]), [
        { value: 'DEV', label: '开发 (DEV)' },
        { value: 'RD', label: '研发 (RD)' },
    ]);
});
