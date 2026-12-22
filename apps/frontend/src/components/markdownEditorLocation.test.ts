import assert from 'node:assert/strict';
import test from 'node:test';
import { Schema } from '@milkdown/prose/model';
import {
    buildMarkdownEditorMappedLocations,
    resolveMarkdownEditorLocations,
} from './markdownEditorLocation';

const schema = new Schema({
    nodes: {
        doc: { content: 'block+' },
        paragraph: { content: 'text*', group: 'block' },
        heading: { content: 'text*', group: 'block', attrs: { level: { default: 1 } } },
        ordered_list: { content: 'list_item+', group: 'block' },
        list_item: { content: 'paragraph+' },
        table: { content: 'table_row+', group: 'block' },
        table_row: { content: 'table_cell+' },
        table_cell: { content: 'paragraph+' },
        text: { group: 'inline' },
    },
});

function paragraph(value: string) {
    return schema.node('paragraph', null, value ? schema.text(value) : undefined);
}

function cell(value: string) {
    return schema.node('table_cell', null, [paragraph(value)]);
}

function row(...values: string[]) {
    return schema.node('table_row', null, values.map(cell));
}

const doc = schema.node('doc', null, [
    schema.node('heading', { level: 2 }, schema.text('3. 能力清单')),
    schema.node('table', null, [
        row('ID', '能力包', '说明', '触发', '分期'),
        row('QS9', '生效条件摘要', '列表上方展示当前生效的筛选文案', '任一筛选生效时', 'P0'),
        row('QS10', '空结果态', '交集无数据时的引导', '筛选后 count=0', 'P0'),
    ]),
    schema.node('heading', { level: 2 }, schema.text('4. 验收标准')),
    paragraph('其他正文'),
]);

test('resolves a Markdown table quote to the whole table row instead of its parent heading', () => {
    const result = resolveMarkdownEditorLocations(doc, [{
        quote: '| ~~QS10~~ | **空结果态** | 交集无数据时的引导 | 筛选后 count=0 | P0 |',
        headingPath: ['3. 能力清单'],
        occurrence: 1,
    }]);

    assert.deepEqual(result.missingLocationIndexes, []);
    assert.equal(result.highlights.length, 1);
    assert.equal(result.highlights[0]?.nodeType, 'table_row');
    assert.deepEqual(result.highlights[0]?.locationIndexes, [0]);
});

test('resolves an ordered-list quote with its Markdown marker to the rendered list item', () => {
    const orderedListDoc = schema.node('doc', null, [
        schema.node('heading', { level: 2 }, schema.text('14. 开放问题')),
        schema.node('ordered_list', null, [
            schema.node('list_item', null, [
                paragraph('Agent「已停止」的判定：心跳超时多久算停止？ waiting_human 是否一律进待你介入？'),
            ]),
        ]),
    ]);
    const result = resolveMarkdownEditorLocations(orderedListDoc, [{
        quote: '8. Agent「已停止」的判定：心跳超时多久算停止？ waiting_human 是否一律进待你介入？',
        headingPath: ['14. 开放问题'],
        occurrence: 1,
    }]);

    assert.deepEqual(result.missingLocationIndexes, []);
    assert.equal(result.highlights.length, 1);
    assert.equal(result.highlights[0]?.nodeType, 'list_item');
    assert.deepEqual(result.highlights[0]?.locationIndexes, [0]);
});

test('falls back to the source heading when a quote becomes stale after another finding is edited', () => {
    const result = resolveMarkdownEditorLocations(doc, [{
        quote: '| QS11 | 不存在的能力 |',
        headingPath: ['3. 能力清单'],
        occurrence: 1,
    }]);

    assert.deepEqual(result.missingLocationIndexes, []);
    assert.equal(result.highlights.length, 1);
    assert.equal(result.highlights[0]?.nodeType, 'heading');
    assert.deepEqual(result.highlights[0]?.locationIndexes, [0]);
});

test('normalizes section markers when a stale quote falls back to its heading', () => {
    const result = resolveMarkdownEditorLocations(doc, [{
        quote: '已经被其他 finding 修改的原文',
        headingPath: ['§3 能力清单'],
        occurrence: 1,
    }]);

    assert.deepEqual(result.missingLocationIndexes, []);
    assert.equal(result.highlights[0]?.nodeType, 'heading');
});

test('rebuilds current quotes and heading paths for every tracked manual location', () => {
    const currentDoc = schema.node('doc', null, [
        schema.node('heading', { level: 1 }, schema.text('PRD')),
        schema.node('heading', { level: 2 }, schema.text('2. 范围边界')),
        paragraph('本期涉及端为 Web。'),
        paragraph('补充验收负责人。'),
    ]);
    const resolution = resolveMarkdownEditorLocations(currentDoc, [
        { quote: '本期涉及端为 Web。', headingPath: ['PRD', '2. 范围边界'], occurrence: 1 },
        { quote: '补充验收负责人。', headingPath: ['PRD', '2. 范围边界'], occurrence: 1 },
    ]);
    const markdown = '# PRD\n\n## 2. 范围边界\n\n本期涉及端为 Web。\n\n补充验收负责人。';
    const mapped = buildMarkdownEditorMappedLocations(
        currentDoc,
        resolution.highlights,
        markdown,
        (node) => node.type.name === 'heading'
            ? `${'#'.repeat(Number(node.attrs.level))} ${node.textContent}`
            : node.textContent,
    );

    assert.deepEqual(mapped.map((item) => item.locationIndex), [0, 1]);
    assert.deepEqual(mapped[0]?.location.headingPath, ['PRD', '2. 范围边界']);
    assert.equal(mapped[0]?.location.quote, '本期涉及端为 Web。');
    assert.equal(mapped[1]?.location.quote, '补充验收负责人。');
});

test('resolves all locations and merges duplicate node highlights', () => {
    const result = resolveMarkdownEditorLocations(doc, [
        { quote: '| QS10 | 空结果态 | 交集无数据时的引导 | 筛选后 count=0 | P0 |', occurrence: 1 },
        { quote: '| QS10 | 空结果态 | 交集无数据时的引导 | 筛选后 count=0 | P0 |', occurrence: 1 },
        { quote: null, headingPath: ['4. 验收标准'], occurrence: 1 },
    ]);

    assert.deepEqual(result.missingLocationIndexes, []);
    assert.equal(result.highlights.length, 2);
    assert.deepEqual(result.highlights[0]?.locationIndexes, [0, 1]);
    assert.equal(result.highlights[1]?.nodeType, 'heading');
    assert.deepEqual(result.highlights[1]?.locationIndexes, [2]);
});
