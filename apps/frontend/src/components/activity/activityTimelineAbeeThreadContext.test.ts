import { readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';

const panelPath = path.join(
    path.dirname(fileURLToPath(import.meta.url)),
    'ActivityTimelinePanel.tsx',
);

describe('ActivityTimelinePanel @Abee thread context wiring', () => {
    it('fetches page/thread context and passes activity blocks into limen submit', () => {
        const source = readFileSync(panelPath, 'utf8');
        expect(source).toMatch(/fetchAllActivityTimeline/);
        expect(source).toMatch(/fetchAllActivityReplies/);
        expect(source).toMatch(/buildActivityPageContextBlock/);
        expect(source).toMatch(/buildActivityPageContextAnchor/);
        expect(source).toMatch(/activityPageContextBlock/);
        expect(source).toMatch(/buildActivityThreadContextBlock/);
        expect(source).toMatch(/activityThreadContextBlock/);
        expect(source).toMatch(/activityContextRulesBlock:\s*ACTIVITY_ABEE_CONTEXT_RULES_BLOCK/);
        expect(source).toMatch(/anchorReplyId:\s*target\?\.itemType === 'reply' \? target\.id : undefined/);
    });

    // 与悬浮窗对齐：page_context.entity 需带编号/标题，模型不必再查一次才能认出当前对象。
    it('passes entitySummary from requirement/bug detail caches into limen submit', () => {
        const source = readFileSync(panelPath, 'utf8');
        expect(source).toMatch(/useRequirementQuery/);
        expect(source).toMatch(/useBugDetailQuery/);
        expect(source).toMatch(/entitySummary:\s*boundEntitySummary/);
        expect(source).toMatch(/boundRequirementSummary\s*\?\?\s*boundBugSummary/);
    });
});
