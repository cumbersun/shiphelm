import assert from 'node:assert/strict';
import test from 'node:test';
import {fixLegacyPersonnelFilter} from './legacyPersonnelFilter';
test('legacy scalar, mixed lists, nested related conditions and management all use concrete people without mutating input',()=>{
 const source={filter:{logic:'and',children:[{field:'pd',operator:'equals',value:'$current_user',dicts:{'$current_user':'当前登录用户'}},{field:'dev',operator:'in',value:['$current_user','fixed','user-a']},{field:'related_tasks',operator:'any',value:{field:'assignee_user',operator:'equals',value:'$current_user'}}]},management:{config:{filter:{type:'condition',field:'qc',op:'eq',value:'$current_user'}}}};
 const copy=JSON.stringify(source);
 const fixed=fixLegacyPersonnelFilter(source,'user-a','李四');
 assert.equal(JSON.stringify(source),copy);
 assert.ok(!JSON.stringify(fixed).includes('$current_user'));
 assert.deepEqual(fixed.filter.children[0].value,'user-a');
 assert.deepEqual(fixed.filter.children[0].dicts,{'user-a':'李四'});
 assert.deepEqual(fixed.filter.children[1].value,['user-a','fixed']);
 assert.deepEqual(fixLegacyPersonnelFilter(source,'user-b').filter.children[0].value,'user-b');
});
test('fixed people, text literals, dates and empty checks stay intact; missing identity blocks legacy token',()=>{
 const fixed={filter:{logic:'and',children:[{field:'pd',operator:'equals',value:'fixed'},{field:'pd',operator:'is_empty'},{field:'title',operator:'equals',value:'$current_user'},{field:'created_at',operator:'equals',value:'2026-10-26T00:00:00+08:00'}]}};
 assert.deepEqual(fixLegacyPersonnelFilter(fixed,'user-a'),fixed);
 assert.equal(fixLegacyPersonnelFilter(fixed,'user-a'),fixed, 'unchanged conditions must retain identity so inputs do not remount');
 assert.throws(()=>fixLegacyPersonnelFilter({field:'pd',value:'$current_user'}),/请登录/);
});
