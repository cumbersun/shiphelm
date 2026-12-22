import { test } from 'node:test';
import assert from 'node:assert/strict';
import { workflowReply, findReplyDocument, documentHref } from './replyPresentation';
import type { DocumentMaterial } from './runtimeApi';
const material: DocumentMaterial = { outputRecordId: 'out', materialId: 'm', sourceType: 'LOCAL_FILE', sourceRunId: 'run', contentVersion: 'v', outputId: 'doc', type: 'MARKDOWN', title: '方案', selected: false, localFileRef: { relativePath: 'docs/plan.md', evidence: { kind: 'reply_link' } } };
const payload = JSON.stringify({ schemaVersion: 1, instanceId: 'i', stepId: 's', outputs: [] });
test('hides protocol blocks and preserves normal reply and real file links', () => {
    const reply = '已生成 [方案](docs/plan.md)。\n\n```workflow-result\n' + payload + '\n```';
    assert.equal(workflowReply(reply, 'run', [material]), '已生成 [方案](docs/plan.md)。');
});
test('protocol-only fenced, JSON-fenced and bare replies gain links from persisted same-run materials', () => {
    for (const text of [payload, '```workflow-result\n' + payload + '\n```', '```json\n' + payload + '\n```']) {
        assert.equal(workflowReply(text, 'run', [material]), '[方案](workflow-document:m)');
        assert.equal(workflowReply(text, 'other', [material]), '');
    }
});
test('incomplete protocol does not expose streaming JSON, ordinary JSON and prose remain', () => {
    assert.equal(workflowReply('说明\n```workflow-result\n{"instanceId":', 'run'), '说明');
    assert.equal(workflowReply('{"title":"普通 JSON"}'), '{"title":"普通 JSON"}');
    assert.equal(workflowReply('```json\n{"title":"普通 JSON"}\n```'), '```json\n{"title":"普通 JSON"}\n```');
});
test('preview resolves registered document references and preserves producing run boundary', () => {
    assert.equal(findReplyDocument([material], documentHref(material), 'run'), material);
    assert.equal(findReplyDocument([material], 'docs/plan.md', 'run'), material);
    assert.equal(findReplyDocument([material], 'docs/plan.md', 'other'), undefined);
    assert.equal(findReplyDocument([material], '../secret.md', 'run'), undefined);
});

test('encoded local document titles and relative links resolve without granting new file access', () => {
    const doc = { ...material, localFileRef: { relativePath: 'docs/需求 方案.md', evidence: { kind: 'reply_link' as const } } };
    assert.equal(findReplyDocument([doc], './docs/%E9%9C%80%E6%B1%82%20%E6%96%B9%E6%A1%88.md', 'run'), doc);
    assert.equal(findReplyDocument([doc], 'docs/%xx.md', 'run'), undefined);
});

test('FORM-only results show readable guidance instead of internal JSON or a blank reply', () => {
    const form = JSON.stringify({ schemaVersion: 1, instanceId: 'i', stepId: 's', outputs: [{ type: 'FORM', suggestions: { title: { value: '需求名称', reason: '规范命名' } } }] });
    for (const text of [form, '```workflow-result\n' + form + '\n```', '```json\n' + form + '\n```']) {
        assert.equal(workflowReply(text), '请在右侧查看 AI 建议，按需采纳后确认。');
    }
    assert.equal(workflowReply('已整理需求名称的建议。\n```workflow-result\n' + form + '\n```'), '已整理需求名称的建议。');
});
test('empty FORM suggestions and incomplete results do not claim suggestions or writeback succeeded', () => {
    const form = JSON.stringify({ schemaVersion: 1, instanceId: 'i', stepId: 's', outputs: [{ type: 'FORM', suggestions: {} }] });
    assert.equal(workflowReply('```workflow-result\n' + form + '\n```'), '本轮没有新的表单建议，你可以继续补充信息或手动填写。');
    assert.equal(workflowReply('```workflow-result\n{"outputs":[{"type":"FORM"'), '');
});
