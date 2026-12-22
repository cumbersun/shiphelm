import { describe, expect, it } from 'vitest';
import type { QueryPlatformSchema } from '@/api/queryPlatformApi';
import {
    buildQueryEntitySearchRequest,
    mapQuerySchemaToFields,
} from '@/views/project-space/requirementManagementQueryAdapter';

const containsText = (key: string, label: string): NonNullable<QueryPlatformSchema['fieldGroups'][number]['fields']>[number] => ({
    key,
    label,
    dataType: 'text',
    capability: { filterable: true, filterUIVisible: true, operators: [{ operator: 'contains', displayName: '包含' }] },
});

function bugFields(withBugNo: boolean) {
    return mapQuerySchemaToFields({
        entity: 'bug',
        fieldGroups: [{
            dataType: 'text',
            displayName: '文本',
            fields: withBugNo
                ? [containsText('title', '标题'), containsText('bug_no', 'ID')]
                : [containsText('title', '标题')],
        }],
    });
}

describe('BUG 列表搜索框', () => {
    it('关键字同时匹配标题或 ID', () => {
        const result = buildQueryEntitySearchRequest('bug', {
            page: 1,
            pageSize: 20,
            config: { baseView: 'all', keyword: ' 123 ' },
        }, bugFields(true));

        expect(result.warnings).toEqual([]);
        expect(result.request.filter).toEqual({
            logic: 'or',
            children: [
                { field: 'title', operator: 'contains', value: '123' },
                { field: 'bug_no', operator: 'contains', value: '123' },
            ],
        });
    });

    it('Schema 没有 bug_no 时只按标题搜索', () => {
        const result = buildQueryEntitySearchRequest('bug', {
            page: 1,
            pageSize: 20,
            config: { baseView: 'all', keyword: '登录' },
        }, bugFields(false));

        expect(result.request.filter).toEqual(
            { field: 'title', operator: 'contains', value: '登录' },
        );
    });
});
