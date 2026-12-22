import assert from 'node:assert/strict';
import test from 'node:test';
import type { Message } from '@langchain/langgraph-sdk';
import {
    collectEntityCodes,
    indexResolvedEntities,
    pickCodesToResolve,
    toEntityItem,
} from './limenEntityResolve';

const ai = (text: string) => ({ type: 'ai', content: text }) as unknown as Message;
const human = (text: string) => ({ type: 'human', content: text }) as unknown as Message;

test('只扫 AI 回复里的编号——用户自己打的编号不代表本轮创建了它', () => {
    const codes = collectEntityCodes([human('帮我看看 BUG-9999'), ai('已建成 BUG-2503 和 REQ-2325')]);
    assert.deepEqual(codes.bugCodes, ['BUG-2503']);
    assert.deepEqual(codes.requirementCodes, ['REQ-2325']);
});

test('同一编号重复出现只收一次', () => {
    const codes = collectEntityCodes([ai('REQ-2325 REQ-2325 REQ-2326')]);
    assert.deepEqual(codes.requirementCodes, ['REQ-2325', 'REQ-2326']);
});

test('主线程已经扫到的编号不再回查（省一次请求）', () => {
    assert.deepEqual(pickCodesToResolve(['BUG-1', 'BUG-2'], new Set(['BUG-1'])), ['BUG-2']);
});

/**
 * F25 红线：Bug 侧走的是 /api/bugs?keyword=（模糊 ILIKE），不保证只回一条。
 * 生成指向**错误**单子的链接，比不给链接恶劣得多——用户点进去看到的是别人的单。
 */
test('编号对不上的记录一律丢弃，宁可没链接也不给错链接', () => {
    const found = indexResolvedEntities(
        [
            { id: 'id-1', bug_no: 'BUG-2503', title: '对的那条' },
            { id: 'id-2', bug_no: 'BUG-25030', title: '模糊匹配捎带出来的' },
        ],
        'bug',
        new Set(['BUG-2503']),
    );
    assert.equal(found.size, 1);
    assert.equal(found.get('BUG-2503')?.id, 'id-1');
    assert.equal(found.has('BUG-25030'), false);
});

test('snake_case 与 camelCase 两种字段风格都认（/api/bugs vs /api/query 实测差异）', () => {
    assert.equal(toEntityItem({ id: 'a', bug_no: 'BUG-1', title: 't' }, 'bug')?.subtitle, 'BUG-1');
    assert.equal(toEntityItem({ id: 'b', requirementNo: 'REQ-1', title: 't' }, 'requirement')?.subtitle, 'REQ-1');
});

test('缺稳定 id / 编号 / 标题的记录整条丢弃，不生成半残链接', () => {
    assert.equal(toEntityItem({ bug_no: 'BUG-1', title: 't' }, 'bug'), null);
    assert.equal(toEntityItem({ id: 'a', title: 't' }, 'bug'), null);
    assert.equal(toEntityItem({ id: 'a', bug_no: 'BUG-1' }, 'bug'), null);
});

test('路由键按类型正确落位', () => {
    assert.equal(toEntityItem({ id: 'a', bug_no: 'BUG-1', title: 't' }, 'bug')?.routeKey, 'bug_detail');
    assert.equal(toEntityItem({ id: 'b', requirement_no: 'REQ-1', title: 't' }, 'requirement')?.routeKey, 'requirement_detail');
});
