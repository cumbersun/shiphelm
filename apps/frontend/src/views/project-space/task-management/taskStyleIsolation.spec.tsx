import { readFileSync } from 'node:fs';
import postcss from 'postcss';
import { expect, test } from 'vitest';

const missionCss = readFileSync('src/views/project-space/task-management/taskManagement.css', 'utf8');
const workItemCss = readFileSync('src/views/requirement-lifecycle/work-item-execution-v5/WorkItemExecutionViewV5.css', 'utf8');

test('临时任务 CSS 不命中普通任务详情，包括响应式规则', () => {
    const selectors: string[] = [];
    postcss.parse(missionCss).walkRules(rule => { selectors.push(...rule.selectors); });
    expect(selectors.filter(selector => /\.task-detail-/.test(selector))).toEqual([]);
    expect(selectors.filter(selector => !selector.includes('.task-drawer') && !selector.includes('[data-node-id='))).toEqual([]);
});

test('普通任务样式不命中临时任务，临时任务保留对齐的紧凑尺寸', () => {
    document.body.innerHTML = `<div class="task-drawer" data-node-id="task-detail-drawer"><div data-detail-header class="mission-detail-header"></div><div class="mission-detail-action-group"></div><button class="mission-detail-close"></button></div>`;
    postcss.parse(workItemCss).walkRules(rule => {
        if (rule.parent?.type === 'atrule' && rule.parent.name === 'keyframes') return;
        expect(document.querySelector(rule.selector), rule.selector).toBeNull();
    });
    const style = document.createElement('style');
    const sharedHeader = postcss.parse(readFileSync('src/ui/detailHeader.css', 'utf8'));
    sharedHeader.walkAtRules(rule => { rule.remove(); });
    style.textContent = missionCss + sharedHeader.toString();
    document.head.append(style);
    try {
        expect(getComputedStyle(document.querySelector('.mission-detail-header')!).height).toBe('40px');
        const group = getComputedStyle(document.querySelector('.mission-detail-action-group')!);
        expect(group.height).toBe('28px');
        expect(group.paddingLeft).toBe('0px');
        expect(group.borderTopWidth).toBe('0px');
        expect(getComputedStyle(document.querySelector('.mission-detail-close')!).width).toBe('28px');
    } finally { style.remove(); }
});

test('临时任务名称使用需求详情的品牌渐变，工具栏使用相同紧凑尺寸', () => {
    const markerCss = readFileSync('src/ui/SectionHeaderTitle.css', 'utf8');
    document.body.innerHTML = `<div class="task-drawer mission-detail-drawer" data-node-id="task-detail-drawer"><div class="mission-detail-header-actions"><button class="local-tools-header-trigger"><svg></svg></button><span class="mission-detail-action-divider"></span><button class="mission-detail-close"><img /></button></div></div>`;
    const style = document.createElement('style');
    style.textContent = markerCss + missionCss;
    document.head.append(style);
    try {
        const drawer = document.querySelector('.mission-detail-drawer')!;
        expect(getComputedStyle(drawer).getPropertyValue('--color-detail-section-marker')).toContain('linear-gradient');
        for (const icon of document.querySelectorAll('.mission-detail-header-actions svg, .mission-detail-close img')) {
            expect(getComputedStyle(icon).width).toBe('14px');
            expect(getComputedStyle(icon).height).toBe('14px');
        }
        expect(getComputedStyle(document.querySelector('.mission-detail-action-divider')!).height).toBe('14px');
        expect(getComputedStyle(document.querySelector('.local-tools-header-trigger')!).height).toBe('28px');
    } finally { style.remove(); }
});
