import assert from 'node:assert/strict';
import test from 'node:test';
import type { QueryPlatformSchema } from '@/api/queryPlatformApi.js';
import { loadQueryEntityMetadata } from './requirementManagementQueryAdapter.js';

const schema: QueryPlatformSchema = {
    entity: 'project',
    fieldGroups: [{
        dataType: 'enum',
        displayName: '业务线',
        fields: [{
            key: 'lead_business',
            label: '主导业务线',
            dataType: 'enum',
            capability: {
                filterable: true, filterUIVisible: true,
                operators: [{ operator: 'equals', displayName: '等于' }],
            },
            valueProvider: {
                endpoint: '/api/businesses-tree?spaceId={spaceId}',
                optionMapping: {
                    listPath: '$.data.list[*]',
                    valuePath: 'id',
                    displayNamePath: 'name',
                    hasChild: true,
                    nonSelectable: true,
                    children: {
                        listPath: 'businesses[*]',
                        valuePath: 'id',
                        displayNamePath: 'name',
                        hasChild: true,
                        children: {
                            listPath: 'children[*]',
                            valuePath: 'id',
                            displayNamePath: 'name',
                            hasChild: false,
                        },
                    },
                },
            },
        }],
    }],
};

test('loads schema-driven business filters from the three-level tree endpoint', async () => {
    const requestedEndpoints: string[] = [];
    const metadata = await loadQueryEntityMetadata('project', 'space-risk', {
        fetchSchema: async () => schema,
        fetchOptions: async (endpoint) => {
            requestedEndpoints.push(endpoint);
            return {
                code: 200,
                message: 'success',
                data: {
                    list: [{
                        id: 'space-risk',
                        name: 'Risk',
                        businesses: [{
                            id: 'business-parent',
                            name: 'Platform',
                            children: [{ id: 'business-child', name: 'Codriver' }],
                        }],
                    }],
                },
            };
        },
        fetchUsers: async () => ({ list: [], total: 0 }),
    });

    const options = await metadata.loadFieldOptions('lead_business');

    assert.deepEqual(requestedEndpoints, ['/api/businesses-tree?spaceId=space-risk']);
    assert.deepEqual(options, [{
        value: 'space-risk',
        label: 'Risk',
        nonSelectable: true,
        children: [{
            value: 'business-parent',
            label: 'Platform',
            children: [{
                value: 'business-child',
                label: 'Codriver',
                children: undefined,
            }],
        }],
    }]);
});
