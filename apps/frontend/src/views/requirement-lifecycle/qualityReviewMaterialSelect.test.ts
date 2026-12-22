import assert from 'node:assert/strict';
import test from 'node:test';
import {
    isQualityReviewSourceNode,
    isQualityReviewWorkItem,
    listQualityReviewMaterialCandidates,
    resolveQualityReviewMaterialSelection,
} from './qualityReviewMaterialSelect.ts';

test('lists md and lark candidates and prefers FINAL', () => {
    const candidates = listQualityReviewMaterialCandidates([
        {
            id: 'draft-md',
            name: 'draft.md',
            fileName: 'draft.md',
            format: 'markdown',
            artifact_kind: 'FILE',
            artifact_type: 'DRAFT',
            updatedAt: 300,
        },
        {
            id: 'final-md',
            name: 'Codrive需求信息审查与AI辅助优化-PRD.md',
            fileName: 'Codrive需求信息审查与AI辅助优化-PRD.md',
            format: 'markdown',
            artifact_kind: 'FILE',
            artifact_type: 'FINAL',
            updatedAt: 100,
        },
        {
            id: 'final-link',
            name: '需求方案设计 · Codrive 需求质量审查支持 Lark 在线文档 PRD 产物审查',
            artifact_kind: 'LINK',
            artifact_type: 'FINAL',
            source_url: 'https://example.feishu.cn/docx/abc',
            updatedAt: 200,
        },
    ]);
    assert.equal(candidates.length, 2);
    assert.equal(candidates[0].artifactId, 'final-link');
    assert.equal(candidates[0].kind, 'link');
    assert.equal(candidates[1].artifactId, 'final-md');
    assert.equal(candidates[1].kind, 'md');
});

test('falls back to draft when no FINAL exists', () => {
    const candidates = listQualityReviewMaterialCandidates([
        {
            id: 'draft-md',
            name: 'draft.md',
            fileName: 'draft.md',
            format: 'markdown',
            artifact_kind: 'FILE',
            artifact_type: 'DRAFT',
            updatedAt: 1,
        },
    ]);
    assert.equal(candidates.length, 1);
    assert.equal(candidates[0].isFinal, false);
});

test('detects research_1 quality source node', () => {
    assert.equal(isQualityReviewSourceNode('research_1'), true);
    assert.equal(isQualityReviewSourceNode('start_1'), false);
});

test('detects quality review work item', () => {
    assert.equal(isQualityReviewWorkItem({
        workItemType: 'review',
        review: { reviewType: 'REQUIREMENT_QUALITY_REVIEW' },
    }), true);
    assert.equal(isQualityReviewWorkItem({
        workItemType: 'requirement',
        review: { reviewType: 'REQUIREMENT_QUALITY_REVIEW' },
    }), false);
});

test('resolveQualityReviewMaterialSelection keeps current id across candidate ref churn', () => {
    const candidates = [
        { artifactId: 'bitable' },
        { artifactId: 'sheet' },
        { artifactId: 'docx' },
    ];
    assert.equal(resolveQualityReviewMaterialSelection('', candidates), 'bitable');
    assert.equal(resolveQualityReviewMaterialSelection('docx', candidates), 'docx');
    assert.equal(resolveQualityReviewMaterialSelection('docx', [...candidates]), 'docx');
    assert.equal(resolveQualityReviewMaterialSelection('gone', candidates), 'bitable');
});
