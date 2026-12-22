import assert from 'node:assert/strict';
import test from 'node:test';
import { isReplacedPersonnelShortcut, presentCreatorFilter, getPersonnelFilterOperatorOptions } from './selectionFilterValue';
import type { EntityFieldDef, FilterGroup } from './advancedEntityTypes';
const fields: EntityFieldDef[] = [
    {key:'user',label:'参与人',type:'user',operators:['eq']},
    {key:'watcher',label:'关注人',type:'user',operators:['eq']},
    {key:'requirement_creator',label:'创建人',type:'user',operators:['eq']},
];
const actor={userId:'person-a',username:'张三'};
const old=(field:string):FilterGroup=>({type:'group',logic:'and',children:[{type:'condition',field,op:'eq'}]});
test('legacy watching becomes a concrete selectable watcher',()=>{
    assert.deepEqual(presentCreatorFilter(old('mine_watching'),fields,actor).children,[{type:'condition',field:'watcher',op:'eq',value:'person-a',dicts:{'person-a':'张三'}}]);
});
test('legacy requirement participation preserves participant OR creator rather than narrowing results',()=>{
    const converted=presentCreatorFilter(old('mine_participated'),fields,actor);
    assert.deepEqual(converted.children,[{type:'group',logic:'or',children:[
        {type:'condition',field:'user',op:'eq',value:'person-a',dicts:{'person-a':'张三'}},
        {type:'condition',field:'requirement_creator',op:'eq',value:'person-a',dicts:{'person-a':'张三'}},
    ]}]);
    assert.equal(presentCreatorFilter(converted,fields,actor),converted);
});
test('without identity the replacement remains incomplete',()=>{
    const converted=presentCreatorFilter(old('mine_watching'),fields);
    assert.equal(converted.children[0].type,'condition');
    assert.equal((converted.children[0] as {value?:unknown}).value,undefined);
});
test('shortcut replacement is limited to sources with equivalent concrete fields',()=>{
    assert.equal(isReplacedPersonnelShortcut('mine_participated',fields),true);
    assert.equal(isReplacedPersonnelShortcut('mine_watching',fields),true);
    assert.equal(isReplacedPersonnelShortcut('mine_participated',fields.filter(f=>f.key!=='requirement_creator')),false);
    const unsupported=old('mine_participated');
    assert.equal(presentCreatorFilter(unsupported,[],actor),unsupported);
});

test('personnel operators match Meegle wording and order without an extra set-equality option', () => {
    const field: EntityFieldDef = { key: 'user', label: '参与人', type: 'user', operators: ['eq','neq','in','notIn','containsAll','notContainsAll','setEquals','empty','notEmpty'] };
    assert.deepEqual(getPersonnelFilterOperatorOptions(field)?.map(option => option.label), ['存在选项属于','全部选项均不属于','包含','不包含','等于','不等于','为空','不为空']);
    assert.equal(getPersonnelFilterOperatorOptions(field)?.some(option => option.value === 'setEquals'), false);
    const legacy = getPersonnelFilterOperatorOptions(field, 'setEquals')!;
    assert.equal(legacy.length, 8);
    assert.deepEqual(legacy[4], { value: 'setEquals', label: '等于' });
});
test('personnel menu respects supported capabilities and leaves other field types unchanged', () => {
    assert.deepEqual(getPersonnelFilterOperatorOptions(fields[0]), [{ value: 'eq', label: '等于' }]);
    assert.equal(getPersonnelFilterOperatorOptions({ key:'tags',label:'标签',type:'enum',operators:['setEquals'] }), undefined);
});
