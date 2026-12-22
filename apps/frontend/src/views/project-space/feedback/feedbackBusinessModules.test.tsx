import { describe, expect, it } from 'vitest';
import { feedbackBusinessModules, feedbackModuleSelection } from './feedbackBusinessModules';
import type { BusinessTreeResponse } from '@/api/parentBusinessApi';

describe('feedback resource-pool modules', () => {
    it('uses enabled modules of the selected parent or child business only', () => {
        const tree = [{ id: 'space', businesses: [{ id: 'parent', modules: [{ id: 'p', businessId: 'parent', name: '父模块', status: 'ACTIVE' }], children: [{ id: 'child', modules: [{ id: 'a', businessId: 'child', name: '同名模块', status: 'ACTIVE' }, { id: 'disabled', businessId: 'child', name: '已停用', status: 'INACTIVE' }, { id: 'foreign', businessId: 'other', name: '其他业务', status: 'ACTIVE' }] }] }] }] as BusinessTreeResponse['list'];
        expect(feedbackBusinessModules(tree, 'child').map((module) => module.id)).toEqual(['a']);
        expect(feedbackBusinessModules(tree, 'parent').map((module) => module.id)).toEqual(['p']);
        expect(feedbackBusinessModules(tree, '').length).toBe(0);
    });
    it('keeps saved legacy or unavailable labels without offering them as new choices', () => {
        const attributes = { site: '', businessModule: '历史模块', collaborationBusinessIds: [], clientTypes: [], tagIds: [] };
        expect(feedbackModuleSelection(attributes, []).options[0]).toMatchObject({ label: '历史模块', disabled: true });
        expect(feedbackModuleSelection({ ...attributes, businessModuleId: 'removed-id' }, []).value).toBe('removed-id');
    });
});
