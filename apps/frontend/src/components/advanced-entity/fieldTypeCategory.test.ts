import assert from 'node:assert/strict';
import test from 'node:test';
import { availableFieldTypeCategories, getFieldTypeCategory, groupFieldsByType, matchesFieldType } from './fieldTypeCategory';
import type { EntityFieldDef } from './advancedEntityTypes';
const field = (type: EntityFieldDef['type'], label = '字段'): EntityFieldDef => ({key:label,label,type,operators:['eq']});
test('covers scalar, personnel and collection-backed relation field types', () => {
    for (const [type, category] of [['text','text'],['number','number'],['enum','select'],['boolean','select'],['user','people'],['mine','people'],['date','time'],['relation','relation'],['other','other']] as const) {
        assert.equal(getFieldTypeCategory(field(type)),category);
    }
    assert.equal(getFieldTypeCategory({...field('other'),related:{entity:'requirement',fields:[]}}),'relation');
});
test('only offers categories present in the capability-filtered input', () => {
    assert.deepEqual(availableFieldTypeCategories([field('date'),field('user')]).map(c=>c.label),['全部','人员','时间']);
});
test('all-type search spans categories and an explicit category narrows results', () => {
    const title=field('text','需求名称');
    assert.equal(matchesFieldType(title,'people',''),false);
    assert.equal(matchesFieldType(title,'all',' 名称 '),true);
    assert.equal(matchesFieldType(title,'people',' 名称 '),false);
    assert.equal(matchesFieldType(title,'all','PMO'),false);
});
test('all fields are grouped in category order while preserving the order within each type', () => {
    const fields = [field('user', 'PMO'), field('text', '需求名称'), field('date', '创建时间'), field('user', 'PD'), field('enum', '优先级')];
    assert.deepEqual(groupFieldsByType(fields).map((group) => [group.label, group.fields.map((item) => item.label)]), [
        ['文本', ['需求名称']], ['选择', ['优先级']], ['人员', ['PMO', 'PD']], ['时间', ['创建时间']],
    ]);
    assert.deepEqual(groupFieldsByType(fields.filter((item) => matchesFieldType(item, 'all', '需求'))).map((group) => group.label), ['文本']);
    assert.deepEqual(groupFieldsByType([]), []);
});

test('relation fields can be discovered by schedule child labels without mixing type categories', () => {
    const nodes: EntityFieldDef = { ...field('relation', '需求节点'), related: { entity: 'requirement_node', fields: [field('date', '排期开始时间'), field('date', '排期结束时间')] } };
    assert.equal(matchesFieldType(nodes, 'all', '排期'), true);
    assert.equal(matchesFieldType(nodes, 'relation', '排期'), true);
    assert.equal(matchesFieldType(nodes, 'time', '排期'), false);
    assert.equal(matchesFieldType(nodes, 'all', '不存在'), false);
});


test('finds nested related schedule fields while preserving the parent category', () => {
    const task: EntityFieldDef = { ...field('relation', '关联任务'), related: { entity: 'task', fields: [field('date', '排期结束时间')] } };
    const requirement: EntityFieldDef = { ...field('relation', '关联需求'), related: { entity: 'requirement', fields: [task] } };
    assert.equal(matchesFieldType(requirement, 'all', ' 排期 '), true);
    assert.equal(matchesFieldType(requirement, 'relation', '排期'), true);
    assert.equal(matchesFieldType(requirement, 'time', '排期'), false);
    assert.equal(matchesFieldType(requirement, 'all', '未知字段'), false);
});
