import assert from 'node:assert/strict';
import test from 'node:test';
import { shouldShowMergedAcceptanceReport } from './acceptanceReportViewMode';

test('completed production task stays on its submitted form; the document entry shows the merged report', () => {
    const report = { environment: 'production' as const, submissionCount: 1, canEdit: false };
    assert.equal(shouldShowMergedAcceptanceReport(false, report), false);
    assert.equal(shouldShowMergedAcceptanceReport(true, report), true);
    assert.equal(shouldShowMergedAcceptanceReport(true, { ...report, submissionCount: 0 }), false);
    assert.equal(shouldShowMergedAcceptanceReport(true, { ...report, environment: 'pre_release' }), false);
    const reopenedReport = { ...report, canEdit: true };
    assert.equal(shouldShowMergedAcceptanceReport(true, reopenedReport), true);
});
