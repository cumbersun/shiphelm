import { describe, expect, it } from 'vitest';
import { buildResourcePoolPeopleQuery, filterResourcePoolModulesByBusinessIds } from './resourcePoolApi';

describe('resource pool people query mapping', () => {
    it('maps filters without sending false flags', () => {
        const params = buildResourcePoolPeopleQuery({ name: ' Ada ', businessIds: ['b1', 'b2'], role: 'FE', groupBy: ['business', 'role'] });
        expect(params.toString()).toBe('name=Ada&businessIds=b1%2Cb2&role=FE&groupBy=business%2Crole');
    });

    it('maps explicit empty predicates', () => {
        const params = buildResourcePoolPeopleQuery({ noBusiness: true, noRole: true });
        expect(params.get('noBusiness')).toBe('true');
        expect(params.get('noRole')).toBe('true');
    });

    it('combines unassigned people with selected business lines', () => {
        const params = buildResourcePoolPeopleQuery({ businessIds: ['b1', 'b2'], noBusiness: true });
        expect(params.toString()).toBe('businessIds=b1%2Cb2&noBusiness=true');
    });
});

describe('resource pool module options', () => {
    const modules = [
        { id: 'module-a', name: '模块 A', businessId: 'business-a', status: 'ACTIVE' },
        { id: 'module-b', name: '模块 B', businessId: 'business-b', status: 'ACTIVE' },
        { id: 'module-c', name: '模块 C', businessId: 'business-c', status: 'ACTIVE' },
    ];

    it('only returns modules owned by the selected business lines', () => {
        expect(filterResourcePoolModulesByBusinessIds(modules, ['business-b'])).toEqual([modules[1]]);
    });

    it('combines multiple business lines and returns no modules when none are selected', () => {
        expect(filterResourcePoolModulesByBusinessIds(modules, ['business-a', 'business-c'])).toEqual([modules[0], modules[2]]);
        expect(filterResourcePoolModulesByBusinessIds(modules, [])).toEqual([]);
    });
});
