import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

const apiSource = readFileSync(resolve(__dirname, './requirementCollaborationAssessmentApi.ts'), 'utf8');
const workspaceSource = readFileSync(resolve(__dirname, '../views/requirement-lifecycle/work-item-execution-v5/RequirementCollaborationAssessmentWorkspace.tsx'), 'utf8');
const qualitySource = readFileSync(resolve(__dirname, '../views/requirement-lifecycle/work-item-execution-v5/RequirementQualityReviewWorkspace.tsx'), 'utf8');

 describe('requirement collaboration assessment E5 contract', () => {
    it('defines the frozen six-decision values and API operations', () => {
        expect(apiSource).toMatch(/export type CollaborationAssessmentStatus/);
        expect(apiSource).toMatch(/pending_confirmation/);
        expect(apiSource).toMatch(/tsNotificationForms/);
        expect(apiSource).toMatch(/useCollaborationAssessmentQuery/);
        expect(apiSource).toMatch(/useConfirmCollaborationAssessmentMutation/);
        expect(apiSource).toMatch(/useRetryCollaborationAssessmentMutation/);
    });

    it('keeps collaboration as a sibling review workspace', () => {
        expect(workspaceSource).toMatch(/RequirementCollaborationAssessmentWorkspace/);
        expect(workspaceSource).toMatch(/一键确认|确认/);
        expect(workspaceSource).toMatch(/重试/);
        expect(qualitySource).not.toMatch(/RequirementCollaborationAssessmentWorkspace/);
    });
    it('adds Gate UI evidence tooltips with info icons to all collaboration labels', () => {
        expect(workspaceSource).toMatch(/from '@gate\/gate-ui'/);
        expect(workspaceSource).toMatch(/IconInfoCircle/);
        expect(workspaceSource).toMatch(/Tooltip/);
        expect(workspaceSource).toMatch(/aiPrediction\?\.reasons|aiPrediction\.reasons/);
        expect(workspaceSource.match(/<DecisionLabel/g)?.length).toBeGreaterThanOrEqual(2);
        expect(workspaceSource.match(/<BinaryField/g)?.length).toBeGreaterThanOrEqual(4);
    });
    it('shows the collaboration confirmation progress beside the title', () => {
        expect(workspaceSource).toMatch(/已确认/);
        expect(workspaceSource).toMatch(/confirmedCount/);
        expect(workspaceSource).toMatch(/已确认 \{confirmedCount\}\/\{TOTAL_DECISION_COUNT\}/);
    });
    it('shows a muted Gate UI tag for AI prediction or PD edits on every decision row', () => {
        expect(workspaceSource).toMatch(/import \{ Tag \} from '@\/ui'/);
        expect(workspaceSource).toMatch(/AI预判/);
        expect(workspaceSource).toMatch(/PD已改/);
        expect(workspaceSource).toMatch(/DecisionStatusTag/);
        expect(workspaceSource).toMatch(/variant="status" tone="muted"/);
    });
    it('makes TS none selection clear every other notification form', () => {
        expect(workspaceSource).toMatch(/previousTsValues/);
        expect(workspaceSource).toMatch(/selectedNone/);
        expect(workspaceSource).toMatch(/\[\'none\'\]/);
    });
    it('uses the frozen GatePay option labels', () => {
        expect(workspaceSource).toMatch(/label="不涉及"/);
        expect(workspaceSource).toMatch(/label="L0无感"/);
        expect(workspaceSource).toMatch(/label="L1潜在影响"/);
        expect(workspaceSource).toMatch(/label="L2需改造"/);
    });
});
