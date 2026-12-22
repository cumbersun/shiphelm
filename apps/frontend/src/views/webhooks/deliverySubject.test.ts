import { describe, expect, it } from 'vitest';
import { deliverySubject } from './deliverySubject';

describe('deliverySubject', () => {
    it('有编号有标题：编号在前', () => {
        expect(deliverySubject({ objectNo: 'BUG-1198', objectTitle: '超长', eventLabel: 'Bug 状态变了' })).toBe('BUG-1198 超长');
    });
    it('工作项没编号只有标题', () => {
        expect(deliverySubject({ objectTitle: 'M4-4.3', eventLabel: '工作项状态变了' })).toBe('M4-4.3');
    });
    it('测试件什么都没有：退回事件名，不留空', () => {
        expect(deliverySubject({ eventLabel: '项目信息变了' })).toBe('项目信息变了');
    });
    it('空白当没有', () => {
        expect(deliverySubject({ objectNo: '  ', objectTitle: '', eventLabel: 'x' })).toBe('x');
    });
});
