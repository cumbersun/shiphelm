import assert from 'node:assert/strict';
import test from 'node:test';
import { renderToStaticMarkup } from 'react-dom/server';
import { RequirementBusinessLineCell, RequirementListTimeCell, RequirementListPeopleCell } from './RequirementListCells';

test('业务线保留多项文字与全文入口，空值不生成空标签', () => {
    const html = renderToStaticMarkup(<RequirementBusinessLineCell value="平台、工具" />);
    assert.match(html, /title="平台、工具"/);
    assert.match(html, /平台/); assert.match(html, /工具/);
    assert.doesNotMatch(html, /bg-blue-50|text-blue-600/);
    assert.equal(renderToStaticMarkup(<RequirementBusinessLineCell value="-" />).includes('monoBrand'), false);
});
test('多人展示保留成员顺序、前三头像与剩余计数', () => {
    const items = Array.from({ length: 5 }, (_, index) => ({ id: String(index), name: `成员${index + 1}` }));
    const html = renderToStaticMarkup(<RequirementListPeopleCell items={items} roleLabel="PD" />);
    assert.match(html, /查看 PD 成员/); assert.match(html, /\+2/);
    assert.match(html, /成员1、成员2、成员3、成员4、成员5/);
    assert.deepEqual(items.map(item => item.id), ['0', '1', '2', '3', '4']);
});
test('时间单元格呈现同源秒级时间，缺失值保留占位', () => {
    assert.match(renderToStaticMarkup(<RequirementListTimeCell value="2026-10-22T12:30:01Z" includeTime />), /2026-10-22 20:30:01/);
    assert.match(renderToStaticMarkup(<RequirementListTimeCell value={null} />), />-<\/span>/);
});
