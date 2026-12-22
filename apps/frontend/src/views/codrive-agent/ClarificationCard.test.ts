import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(new URL('./ClarificationCard.tsx', import.meta.url), 'utf8');

// ---- T49（BUG-1773）：contract 没有"可选/必填"字段，canSubmit 曾要求 payload.questions 里
// 每一题都必须作答才能点确认，导致模型在问题文本里标"（可选）"的字段不填也拦确认。
// formatClarificationAnswersToQA 早就把未作答当合法输入处理（"[No preference]"），
// canSubmit 不该比它更严——不再要求全部作答。 ----

test('confirm is never blocked on unanswered questions (contract has no required/optional field)', () => {
    assert.doesNotMatch(
        source,
        /payload\.questions\.every\(/,
        'canSubmit must not require every question to be answered — the contract has no way to mark a question optional',
    );
    assert.match(source, /const canSubmit = true/);
});

test('uses the same primary colors as the Composer send action for confirm', () => {
    assert.match(source, /bg-\[var\(--agent-composer-send-bg\)\]/);
    assert.match(source, /text-\[var\(--agent-composer-send-fg\)\]/);
});
