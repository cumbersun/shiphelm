import assert from 'node:assert/strict';
import test from 'node:test';

import type { AcceptanceReportContent, EnvironmentAcceptanceContent } from '@/api/acceptanceReportApi';
import { acceptanceReportErrors, validatePreReleaseDifference } from './acceptanceReportValidation';

function validReport(): AcceptanceReportContent {
    return {
        schemaVersion: 1,
        environment: 'test',
        basicInfo: {
            acceptor: 'PD', acceptanceEnvironment: '测试环境', acceptanceChannel: 'Web',
            deviceModel: 'iOS', acceptanceDate: '2026-10-10', testAccount: 'tester',
        },
        scope: {
            coreFlow: { columns: [{ id: 'content', title: '内容' }], rows: [{ id: 'core', cells: { content: { value: '流程', type: 'text' } } }] },
            keyMetrics: { columns: [{ id: 'content', title: '内容' }], rows: [{ id: 'metric', cells: { content: { value: '指标', type: 'text' } } }] },
        },
        checklist: { groups: [{ id: 'group', title: '分组', items: [{ id: 'item', text: '验收项', sortOrder: 1 }] }] },
        checklistResults: { item: { passed: true, remark: '' } },
        resultHtml: '<p>验收结果</p>',
        conclusion: 'passed',
        remainingIssues: '',
    };
}

test('acceptance report submission allows blank key metrics while enforcing other required sections', () => {
    const report = validReport();
    assert.deepEqual(acceptanceReportErrors(report), {});

    report.basicInfo.testAccount = ' ';
    assert.equal(acceptanceReportErrors(report).testAccount, '请填写测试账号');
    report.basicInfo.testAccount = 'tester';

    report.scope.coreFlow.rows[0].cells.content.value = ' ';
    assert.equal(acceptanceReportErrors(report).coreFlow, '请至少填写一行核心流程');
    report.scope.coreFlow.rows[0].cells.content.value = '流程';

    report.scope.keyMetrics.rows[0].cells.content.value = '';
    assert.deepEqual(acceptanceReportErrors(report), {});

    report.checklistResults = {};
    assert.equal(acceptanceReportErrors(report)['checklist-item'], '请选择通过或不涉及，或填写未通过原因');
    report.checklistResults = { item: { passed: false, remark: '不通过原因' } };
    assert.deepEqual(acceptanceReportErrors(report), {});
    report.checklistResults = { item: { passed: null, remark: '' } };
    assert.equal(acceptanceReportErrors(report)['checklist-item'], '请选择通过或不涉及，或填写未通过原因');
    report.checklistResults = { item: { passed: null, notApplicable: true, remark: '' } };
    assert.deepEqual(acceptanceReportErrors(report), {});
    report.checklistResults = { item: { passed: false, remark: '' } };
    assert.deepEqual(acceptanceReportErrors(report), {});
    report.checklistResults = { item: { passed: null, remark: '历史未通过原因' } };
    assert.deepEqual(acceptanceReportErrors(report), {});
    report.checklistResults = { item: { passed: null, notApplicable: false, remark: '保留的备注' } };
    assert.equal(acceptanceReportErrors(report)['checklist-item'], '请选择通过或不涉及，或填写未通过原因');

    report.resultHtml = '<p><br></p>';
    assert.equal(acceptanceReportErrors(report).resultHtml, '请填写验收结果');
    report.resultHtml = '<p>验收结果</p>';

    report.conclusion = '';
    assert.equal(acceptanceReportErrors(report).conclusion, '请选择验收结论');
});

test('pre-release differences require non-empty rich text only when a difference is selected', () => {
    const content: EnvironmentAcceptanceContent = {
        schemaVersion: 1, environment: 'pre_release', versionLabel: 'v1.2.0-rc.3',
        scopeResults: {}, conclusion: 'passed', bugIds: [],
    };
    assert.equal(validatePreReleaseDifference(content), '请选择与测试环境是否有差异');
    content.diffFromTest = true;
    content.differenceHtml = '<p><br></p>';
    assert.equal(validatePreReleaseDifference(content), '请填写与测试环境的差异说明');
    content.differenceHtml = '<p>配置不同</p>';
    assert.equal(validatePreReleaseDifference(content), null);
    content.diffFromTest = false;
    content.differenceHtml = '';
    assert.equal(validatePreReleaseDifference(content), null);
});
