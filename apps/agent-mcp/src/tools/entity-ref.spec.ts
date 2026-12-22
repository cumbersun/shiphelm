import { describe, expect, it } from 'vitest';
import { entityRefMatches, looksLikeEntityNumber } from './entity-ref';

// 2026-09-02 实测：后端放开了"只给数字"，但 requirement.context / bug.get 的回参校验
// 和 activity.save 的写契约还只认 REQ-<数字>，于是后端解析成功的响应被 MCP 判成串号拒掉。
// 判据收成一份后，这组用例负责钉住它。
describe('entityRefMatches', () => {
    const ID = 'e1b7ab5a-574a-4d97-a86b-050fdb655739';

    it('matches by stable id', () => {
        expect(entityRefMatches(ID, ID, 'REQ-2065')).toBe(true);
    });

    it('matches by full number, case-insensitively', () => {
        expect(entityRefMatches('REQ-2065', ID, 'REQ-2065')).toBe(true);
        expect(entityRefMatches('req-2065', ID, 'REQ-2065')).toBe(true);
    });

    it('matches when only the digits are given', () => {
        expect(entityRefMatches('2065', ID, 'REQ-2065')).toBe(true);
        expect(entityRefMatches('101', 'bug-1', 'BUG-101')).toBe(true);
    });

    // 数字必须整段相等，否则精确判据退化成前缀猜测。
    it('does not match a partial number', () => {
        expect(entityRefMatches('206', ID, 'REQ-2065')).toBe(false);
        expect(entityRefMatches('2065', ID, 'REQ-20650')).toBe(false);
    });

    it('rejects a different row', () => {
        expect(entityRefMatches('REQ-2065', 'other-id', 'REQ-9999')).toBe(false);
        expect(entityRefMatches('2065', 'other-id', 'REQ-9999')).toBe(false);
    });

    it('handles blank and malformed input without throwing', () => {
        expect(entityRefMatches('', ID, 'REQ-2065')).toBe(false);
        expect(entityRefMatches('  ', ID, 'REQ-2065')).toBe(false);
        expect(entityRefMatches('2065', ID, undefined)).toBe(false);
        expect(entityRefMatches('2065', undefined, 'REQ-2065')).toBe(true);
        expect(entityRefMatches('2065', ID, 'NODASH')).toBe(false);
    });
});

describe('looksLikeEntityNumber', () => {
    it('accepts full numbers and bare digits', () => {
        for (const v of ['REQ-2065', 'req-2065', 'BUG-101', '2065', '101']) {
            expect(looksLikeEntityNumber(v), v).toBe(true);
        }
    });

    it('rejects stable ids and arbitrary text', () => {
        for (const v of ['e1b7ab5a-574a-4d97-a86b-050fdb655739', 'abc', '权限测试', '', 'REQ-']) {
            expect(looksLikeEntityNumber(v), v).toBe(false);
        }
    });

    /**
     * 项目编号是**零填充**的（PRJ-0851），而 REQ-/BUG-/WI- 不填充。用户复述时前导零常丢，
     * 字面比会把一次正常读判成"返回的不是我要的那个"——2026-09-22 test e2e 实测：
     * project.get 传 851 被判错，传 0851 才过。数字部分按数值比，不按字面比。
     */
    it('编号的数字部分按数值比，零填充与否都算同一个', () => {
        expect(entityRefMatches('851', 'uuid-1', 'PRJ-0851')).toBe(true);
        expect(entityRefMatches('0851', 'uuid-1', 'PRJ-0851')).toBe(true);
        expect(entityRefMatches('PRJ-0851', 'uuid-1', 'PRJ-0851')).toBe(true);
        // 不填充的家族行为不变
        expect(entityRefMatches('2065', 'uuid-1', 'REQ-2065')).toBe(true);
        // 数值不同仍要判错，别把去零做成"都算命中"
        expect(entityRefMatches('852', 'uuid-1', 'PRJ-0851')).toBe(false);
        expect(entityRefMatches('85', 'uuid-1', 'PRJ-0851')).toBe(false);
    });

});
