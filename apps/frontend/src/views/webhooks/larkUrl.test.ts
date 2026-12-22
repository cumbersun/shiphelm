import { describe, expect, it } from 'vitest';
import { isLarkBotUrl } from './larkUrl';

// 用例与后端 TestIsLarkBotURL 一一对应，两边规则不许漂。
describe('isLarkBotUrl', () => {
    it('认出官方群机器人地址', () => {
        expect(isLarkBotUrl('https://open.larksuite.com/open-apis/bot/v2/hook/6dea50e3-9b46-41a1-bae1-253a40c09021')).toBe(true);
        expect(isLarkBotUrl('https://open.feishu.cn/open-apis/bot/v2/hook/abc')).toBe(true);
        expect(isLarkBotUrl('HTTPS://OPEN.LARKSUITE.COM/open-apis/bot/v2/hook/abc')).toBe(true);
    });

    it('不认相似但不是群机器人的地址', () => {
        expect(isLarkBotUrl('https://open.larksuite.com/open-apis/im/v1/messages')).toBe(false);
    });

    it('域名不对一律不认——可能是钓鱼', () => {
        expect(isLarkBotUrl('https://example.com/open-apis/bot/v2/hook/abc')).toBe(false);
        expect(isLarkBotUrl('https://open.larksuite.com.evil.tld/open-apis/bot/v2/hook/abc')).toBe(false);
    });

    it('认不出的一律当原始 JSON，不抛异常', () => {
        expect(isLarkBotUrl('not a url at all')).toBe(false);
        expect(isLarkBotUrl('')).toBe(false);
        expect(isLarkBotUrl('https://my-service.internal/codrive-hook')).toBe(false);
    });
});
