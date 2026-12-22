import { describe, expect, test } from 'vitest';
import { getAssigneeScheduleErrorMessage } from './assigneeScheduleApi';

describe('人员排期错误提示', () => {
    test('403 提示无权查看排期', () => {
        const error = Object.assign(new Error('forbidden'), { apiCode: '403' });
        expect(getAssigneeScheduleErrorMessage(error)).toBe('无权查看该成员的排期。');
    });

    test('其他错误保留重试提示', () => {
        expect(getAssigneeScheduleErrorMessage(new Error('network'))).toBe('人员排期加载失败，请重新打开重试');
    });
});
