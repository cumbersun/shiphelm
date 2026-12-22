import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import {
    clearBugStatusTransitionDraft,
    listMissingCloseRetrospectiveFields,
    planBugStatusTransitionSave,
    readBugStatusTransitionDraft,
    rememberBugStatusTransitionDraft,
    resetBugStatusTransitionDraftCacheForTests,
    shouldRequireCloseRetrospective,
    shouldRequireResolveDetails,
    shouldShowResolutionPanel,
    shouldShowResolveExtras,
} from './bugStatusTransitionPanel.js';

const popoverSource = readFileSync(new URL('./BugStatusTransitionPopover.tsx', import.meta.url), 'utf8');

const draft = {
    reason: 'fixed',
    fixDurationHours: '',
    note: '根因',
    impactScope: '范围',
    solution: '方案',
};

const filledCloseRetro = {
    missedReport: true,
    missedTest: true,
    improvement: '<p>措施</p>',
};

test('已解决目标始终展示解决信息面板（含影响范围）', () => {
    assert.equal(shouldShowResolutionPanel('resolved', 'test'), true);
    assert.equal(shouldShowResolutionPanel('resolved', 'prod'), true);
    assert.equal(shouldShowResolutionPanel('resolved', 'canary'), true);
    assert.equal(shouldShowResolutionPanel('resolved', undefined), true);
});

test('关闭目标不再展示解决信息面板，灰度/生产与测试一致', () => {
    assert.equal(shouldShowResolutionPanel('closed', 'prod'), false);
    assert.equal(shouldShowResolutionPanel('closed', 'canary'), false);
    assert.equal(shouldShowResolutionPanel('closed', 'test'), false);
    assert.equal(shouldShowResolutionPanel('closed', undefined), false);
    assert.equal(shouldShowResolutionPanel('reopened', 'prod'), false);
    assert.equal(shouldShowResolutionPanel('suspended', 'prod'), false);
});

test('解决结果为已修复或延迟修复时才展示影响范围与解决过程&方案', () => {
    assert.equal(shouldShowResolveExtras('fixed'), true);
    assert.equal(shouldShowResolveExtras('delayed'), true);
    assert.equal(shouldShowResolveExtras('wontfix'), false);
    assert.equal(shouldShowResolveExtras('duplicate'), false);
    assert.equal(shouldShowResolveExtras(''), false);
});

test('非已修复/延迟修复：不提交影响范围与方案，即使草稿里有值', () => {
    const plan = planBugStatusTransitionSave('resolved', 'prod', {
        ...draft,
        reason: 'wontfix',
        impactScope: '<p>不应提交</p>',
        solution: '<p>不应提交</p>',
    });
    assert.equal(plan.ok, true);
    if (!plan.ok) return;
    assert.equal(plan.patch, undefined);
    assert.deepEqual(plan.resolution, { reason: 'wontfix' });
});

test('灰度/生产且已修复或延迟修复时，已解决要校验根因、影响范围、方案', () => {
    assert.equal(shouldRequireResolveDetails('prod', 'fixed'), true);
    assert.equal(shouldRequireResolveDetails('canary', 'delayed'), true);
    assert.equal(shouldRequireResolveDetails('prod', 'wontfix'), false);
    assert.equal(shouldRequireResolveDetails('test', 'fixed'), false);
});

test('已解决扭转：根因走 note，影响范围与方案走 retrospective，与复盘共用', () => {
    const emptyExtras = planBugStatusTransitionSave('resolved', 'test', { ...draft, impactScope: '', solution: '' });
    assert.equal(emptyExtras.ok, true);
    if (!emptyExtras.ok) return;
    assert.equal(emptyExtras.patch, undefined);
    assert.deepEqual(emptyExtras.resolution, { reason: 'fixed' });
    assert.equal(emptyExtras.note, '根因');

    const withExtras = planBugStatusTransitionSave('resolved', 'prod', draft);
    assert.equal(withExtras.ok, true);
    if (!withExtras.ok) return;
    assert.deepEqual(withExtras.resolution, { reason: 'fixed' });
    assert.equal(withExtras.note, '根因');
    assert.deepEqual(withExtras.patch, {
        retrospective: { impactScope: '范围', solution: '方案' },
    });
});

test('灰度/生产已修复或延迟修复转到已解决：缺根因、影响范围或方案时拦截', () => {
    const missingNote = planBugStatusTransitionSave('resolved', 'prod', { ...draft, note: '' });
    assert.deepEqual(missingNote, { ok: false, message: '请填写缺陷根因' });

    const missingImpact = planBugStatusTransitionSave('resolved', 'canary', { ...draft, impactScope: '' });
    assert.deepEqual(missingImpact, { ok: false, message: '请填写影响范围' });

    const htmlEmpty = planBugStatusTransitionSave('resolved', 'prod', { ...draft, impactScope: '<p><br></p>' });
    assert.deepEqual(htmlEmpty, { ok: false, message: '请填写影响范围' });

    const missingSolution = planBugStatusTransitionSave('resolved', 'prod', { ...draft, solution: '<p><br></p>' });
    assert.deepEqual(missingSolution, { ok: false, message: '请填写解决过程&方案' });

    const delayedOk = planBugStatusTransitionSave('resolved', 'canary', { ...draft, reason: 'delayed' });
    assert.equal(delayedOk.ok, true);
});

test('非灰度/生产，或解决结果不是已修复/延迟修复时，已解决不强制根因影响范围方案', () => {
    const testPhase = planBugStatusTransitionSave('resolved', 'test', {
        ...draft,
        note: '',
        impactScope: '',
        solution: '',
    });
    assert.equal(testPhase.ok, true);

    const wontfix = planBugStatusTransitionSave('resolved', 'prod', {
        ...draft,
        reason: 'wontfix',
        note: '',
        impactScope: '',
        solution: '',
    });
    assert.equal(wontfix.ok, true);
});

test('状态弹窗：缺陷根因落库纯文本，影响范围与方案保留富文本原文', () => {
    const plan = planBugStatusTransitionSave('resolved', 'prod', {
        ...draft,
        note: '<p><strong>这条不应带标签。</strong></p>',
        impactScope: '<p>脏数据，阶段不是生产时必须隐藏</p><ol><li>测试</li></ol>',
        solution: '<p><em>修复步骤</em></p>',
    });
    assert.equal(plan.ok, true);
    if (!plan.ok) return;
    assert.equal(plan.note, '这条不应带标签。');
    assert.deepEqual(plan.patch, {
        retrospective: {
            impactScope: '<p>脏数据，阶段不是生产时必须隐藏</p><ol><li>测试</li></ol>',
            solution: '<p><em>修复步骤</em></p>',
        },
    });
});

test('灰度/生产已解决→已关闭：仅已修复/延迟修复才拦复盘；解决结果来自已落库 reason', () => {
    assert.equal(shouldRequireCloseRetrospective('prod', 'fixed'), true);
    assert.equal(shouldRequireCloseRetrospective('canary', 'delayed'), true);
    assert.equal(shouldRequireCloseRetrospective('prod', 'wontfix'), false);
    assert.equal(shouldRequireCloseRetrospective('prod', 'duplicate'), false);
    assert.equal(shouldRequireCloseRetrospective('test', 'fixed'), false);
    assert.equal(shouldRequireCloseRetrospective('prod', ''), false);

    const missing = planBugStatusTransitionSave(
        'closed',
        'prod',
        { ...draft, reason: '', note: '', impactScope: '' },
        undefined,
        'fixed',
    );
    assert.deepEqual(missing, {
        ok: false,
        message: '灰度/生产Bug请填写复盘字段',
        missingRetrospectiveFields: ['missedReport', 'missedTest', 'improvement'],
    });

    const canaryMissingReason = planBugStatusTransitionSave(
        'closed',
        'canary',
        draft,
        { missedReport: false, missedTest: false, improvement: '<p>措施</p>' },
        'delayed',
    );
    assert.deepEqual(canaryMissingReason, {
        ok: false,
        message: '灰度/生产Bug请填写复盘字段',
        missingRetrospectiveFields: ['notMissedTestReason'],
    });

    const ok = planBugStatusTransitionSave('closed', 'prod', draft, filledCloseRetro, 'fixed');
    assert.deepEqual(ok, { ok: true, status: 'closed' });

    // 非已修复/延迟修复：即使复盘全空也不拦
    const skipRetro = planBugStatusTransitionSave(
        'closed',
        'prod',
        { ...draft, reason: 'wontfix' },
        undefined,
        'wontfix',
    );
    assert.deepEqual(skipRetro, { ok: true, status: 'closed' });
});

test('非灰度/生产关闭不展开面板、不校验复盘字段', () => {
    const plan = planBugStatusTransitionSave('closed', 'test', { ...draft, reason: '', note: '', impactScope: '' }, undefined, 'fixed');
    assert.deepEqual(plan, { ok: true, status: 'closed' });
});

test('关闭复盘缺项：漏测为否时「不属于漏测的原因」必填', () => {
    assert.deepEqual(
        listMissingCloseRetrospectiveFields({ missedReport: true, missedTest: true, improvement: 'x' }),
        [],
    );
    assert.deepEqual(
        listMissingCloseRetrospectiveFields({ missedReport: true, missedTest: false, improvement: 'x' }),
        ['notMissedTestReason'],
    );
    assert.deepEqual(
        listMissingCloseRetrospectiveFields({
            missedReport: true,
            missedTest: false,
            notMissedTestReason: 'legacy_6m',
            improvement: 'x',
        }),
        [],
    );
    // 漏提为否不影响「不属于漏测的原因」——只跟漏测联动
    assert.deepEqual(
        listMissingCloseRetrospectiveFields({ missedReport: false, missedTest: true, improvement: 'x' }),
        [],
    );
});

test('复盘缺项时用已有 warning 提示弹出，并仍通知复盘区展开缺项', () => {
    assert.match(popoverSource, /requestRetrospectiveRequiredFields\(plan\.missingRetrospectiveFields\)/);
    assert.match(popoverSource, /showNotification\(\{ type: 'warning', message: plan\.message \}\)/);
    assert.doesNotMatch(popoverSource, /if \(!handled\)/);
});

test('弹窗关闭校验使用已落库的 bug.resolution.reason', () => {
    assert.match(
        popoverSource,
        /planBugStatusTransitionSave\(\s*targetStatus,\s*bug\.discoveryPhase,\s*resolutionDraft,\s*bug\.retrospective,\s*bug\.resolution\?\.reason,\s*\)/,
    );
});

test('弹窗按解决结果条件渲染影响范围与解决过程&方案', () => {
    assert.match(popoverSource, /shouldShowResolveExtras\(resolutionDraft\.reason\)/);
    assert.match(popoverSource, /showResolveExtras \? \(/);
});

test('弹窗接上影响范围与解决过程&方案字段，且不改状态选项矩阵', () => {
    assert.match(popoverSource, /shouldShowResolutionPanel\(targetStatus, bug\.discoveryPhase\)/);
    assert.match(popoverSource, /bug\.resolution\?\.reason/);
    assert.match(popoverSource, /影响范围/);
    assert.match(popoverSource, /解决过程&方案/);
    assert.match(popoverSource, /getBugStatusTransitionOptions\(bug\.status\)/);
    assert.match(popoverSource, /bug\.retrospective\?\.impactScope/);
    assert.match(popoverSource, /bug\.retrospective\?\.solution/);
    assert.match(popoverSource, /bug\.note/);
    assert.doesNotMatch(popoverSource, /确认/);
    assert.doesNotMatch(popoverSource, /requireCloseRetrospective/);
});

test('弹窗最高 600px：表单区可滚动，底部按钮区固定不随内容滚动', () => {
    assert.match(popoverSource, /maxHeight: 'min\(600px, calc\(100dvh - 32px\), var\(--radix-popover-content-available-height/);
    assert.match(popoverSource, /min-h-0 flex-1 overflow-x-hidden overflow-y-auto/);
    assert.match(popoverSource, /shrink-0[\s\S]*?>\s*流转\s*</);
    const scrollOpen = popoverSource.indexOf('overflow-y-auto');
    const scrollClose = popoverSource.indexOf('</div>', scrollOpen);
    const footerOpen = popoverSource.indexOf('shrink-0', scrollClose);
    assert.ok(scrollOpen > 0 && scrollClose > scrollOpen && footerOpen > scrollClose);
    assert.doesNotMatch(popoverSource.slice(scrollOpen, scrollClose), /shrink-0/);
});

test('弹窗间距对齐 Figma：内容区与底栏 gap 0（536+64），字段 gap 16', () => {
    // 最大高度600px：外层 gap=0，内容 Fill 536 + Footer 64
    const panelClass = popoverSource.match(/const panel = \(\s*<div\s+className="([^"]+)"/)?.[1] ?? '';
    assert.match(panelClass, /\bflex-col\b/);
    assert.match(panelClass, /\boverflow-hidden\b/);
    assert.doesNotMatch(panelClass, /\bgap-/);
    assert.match(popoverSource, /overflow-y-auto[^\n]*px-4 pt-5[^\n]*flex flex-col gap-4/);
    assert.match(popoverSource, /flex flex-col gap-4[\s\S]*?解决结果/);
    assert.match(popoverSource, /h-16 shrink-0[\s\S]*?px-4 pb-5 pt-4/);
    assert.doesNotMatch(popoverSource, /gap-6/);
});

test('未保存草稿：同 Bug 关闭后可恢复，流转成功后清除', () => {
    resetBugStatusTransitionDraftCacheForTests();
    rememberBugStatusTransitionDraft('bug-1', {
        targetStatus: 'resolved',
        draft: { ...draft, note: '未提交根因' },
    });
    assert.deepEqual(readBugStatusTransitionDraft('bug-1'), {
        targetStatus: 'resolved',
        draft: { ...draft, note: '未提交根因' },
    });
    assert.equal(readBugStatusTransitionDraft('bug-2'), null);

    clearBugStatusTransitionDraft('bug-1');
    assert.equal(readBugStatusTransitionDraft('bug-1'), null);
});

test('弹窗关闭时记住草稿，流转成功后清除；再次打开优先恢复', () => {
    assert.match(popoverSource, /rememberBugStatusTransitionDraft\(bug\.id/);
    assert.match(popoverSource, /readBugStatusTransitionDraft\(bug\.id\)/);
    assert.match(popoverSource, /clearBugStatusTransitionDraft\(bug\.id\)/);
});

test('弹窗三个长文本复用复盘 2000 字限制，超出禁用流转', () => {
    assert.match(popoverSource, /BUG_RETROSPECTIVE_RICH_TEXT_MAX_CHARACTERS/);
    assert.match(popoverSource, /function StatusTransitionFieldLabel/);
    assert.match(popoverSource, /countValue=\{resolutionDraft\.note\}/);
    assert.match(popoverSource, /countValue=\{resolutionDraft\.impactScope\}/);
    assert.match(popoverSource, /countValue=\{resolutionDraft\.solution\}/);
    assert.match(popoverSource, /justify-between/);
    assert.match(popoverSource, /resolutionOverLimit/);
    assert.match(popoverSource, /disabled=\{!targetStatus \|\| resolutionOverLimit\}/);
});

test('缺陷根因为纯文本输入；影响范围与解决过程&方案仍用同一套富文本样式', () => {
    assert.match(popoverSource, /缺陷根因[\s\S]*?<textarea/);
    assert.doesNotMatch(
        popoverSource.slice(popoverSource.indexOf('缺陷根因'), popoverSource.indexOf('影响范围')),
        /StatusTransitionRichText/,
    );
    assert.match(popoverSource, /function StatusTransitionRichText/);
    assert.equal([...popoverSource.matchAll(/<StatusTransitionRichText/g)].length, 2);
    assert.equal([...popoverSource.matchAll(/请描述问题引发的具体接口、代码块，或其他说明描述/g)].length, 1);
    assert.match(popoverSource, /placeholder="请描述问题的影响范围"/);
    assert.match(popoverSource, /placeholder="请描述问题的解决过程或方案"/);
    assert.match(popoverSource, /retrospectivePlainText\(bug\.note\)/);
    assert.match(popoverSource, /key=\{`impact-\$\{editorEpoch\}`\}/);
    assert.match(popoverSource, /key=\{`solution-\$\{editorEpoch\}`\}/);
    const css = readFileSync(new URL('../RichTextEditor.css', import.meta.url), 'utf8');
    assert.match(css, /\.bug-status-rich-text \.w-e-text-placeholder \{[^}]*font-style: normal/);
    assert.match(css, /\.bug-status-rich-text \.w-e-text-container \[data-slate-editor\] \{[^}]*padding: 0/);
    assert.match(css, /\.bug-status-rich-text \.w-e-text-container \[data-slate-editor\] p \{[^}]*margin: 0/);
});
