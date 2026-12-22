import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { OBJECT_TYPE_BY_EVENT, FIELD_DOCS, buildEventSample, fieldDocsForEvent, eventCarriesChanges } from './eventFieldDocs';

/**
 * 字段字典的守卫。
 *
 * 事件目录抽屉里"这条事件推什么字段"全靠这份字典。漏一条，用户看到的就是空白，
 * 而这种空白不会报错——只会让接收方去猜。所以：37 条事件必须条条有字典。
 * 37 这个数来自后端 events.go，这里用后端源码解析出来，避免两边各写一份而漂移。
 */
function supportedEventsFromBackend(): string[] {
    const source = readFileSync(
        join(__dirname, '../../../../backend/internal/pkg/webhook/events.go'),
        'utf8',
    );
    const block = source.slice(source.indexOf('var supportedEventTypes'), source.indexOf('// SupportedEventTypes returns'));
    return [...block.matchAll(/"([a-z_]+\.[a-z_]+)"/g)].map((match) => match[1]);
}

describe('事件字段字典', () => {
    const events = supportedEventsFromBackend();

    it('后端目录解析得到 37 条事件', () => {
        expect(events).toHaveLength(37);
    });

    it('每一条可订阅事件都能查到字段字典', () => {
        const missing = events.filter((event) => !fieldDocsForEvent(event));
        expect(missing, `这些事件没有字段说明，接收方只能靠猜：${missing.join(', ')}`).toEqual([]);
    });

    it('字典里不出现后端没有的事件（写错字会在这里暴露）', () => {
        const extra = Object.keys(OBJECT_TYPE_BY_EVENT).filter((event) => !events.includes(event));
        expect(extra).toEqual([]);
    });

    it('每类对象都说清楚了 object 块与 changes 口径', () => {
        Object.values(FIELD_DOCS).forEach((doc) => {
            expect(doc.summary.length, `${doc.objectType} 缺一句话说明`).toBeGreaterThan(0);
            expect(doc.objectFields.length, `${doc.objectType} 的 object 块没有字段说明`).toBeGreaterThan(0);
            expect(doc.changesNote.length, `${doc.objectType} 没说清楚带不带 changes`).toBeGreaterThan(0);
        });
    });

    it('样例是合法 JSON，且 eventType 与本条一致', () => {
        events.forEach((event) => {
            const parsed = JSON.parse(buildEventSample(event));
            expect(parsed.eventType).toBe(event);
            expect(parsed.object.type).toBe(OBJECT_TYPE_BY_EVENT[event]);
            // 带 changes 的事件样例里必须真有 changes，别让样例和说明打架
            expect(Boolean(parsed.changes), `${event} 的样例与 changes 口径不一致`).toBe(eventCarriesChanges(event));
        });
    });

    it('删除事件的样例状态是 deleted 且翻成「已删除」', () => {
        const parsed = JSON.parse(buildEventSample('bug.deleted'));
        expect(parsed.object.status).toBe('deleted');
        expect(parsed.object.status_label).toBe('已删除');
    });
});
