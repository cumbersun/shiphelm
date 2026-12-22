import { expect, test } from 'vitest';
import { mergeTaskDrawerParams, mergeTaskFullscreenParams, readTaskFullscreen } from './taskDetailPreview';

test('全屏标记写入 URL 并可读取', () => {
    const params = mergeTaskFullscreenParams(new URLSearchParams('spaceId=s1&independentTask=t1'), true);
    expect(readTaskFullscreen(params)).toBe(true);
    expect(readTaskFullscreen(mergeTaskFullscreenParams(params, false))).toBe(false);
});

test('关闭详情时任务 id、全屏和评论定位在同一次写入中清除，保留其他参数', () => {
    const params = mergeTaskDrawerParams(new URLSearchParams('spaceId=s1&viewId=v1&independentTask=t1&taskFullscreen=1&comment=c1'), null);
    expect(params.toString()).toBe('spaceId=s1&viewId=v1');
});

test('切换任务时保留全屏状态，清除上一条的评论定位', () => {
    const params = mergeTaskDrawerParams(new URLSearchParams('spaceId=s1&independentTask=t1&taskFullscreen=1&comment=c1'), 't2');
    expect(params.get('independentTask')).toBe('t2');
    expect(params.get('taskFullscreen')).toBe('1');
    expect(params.has('comment')).toBe(false);
});
