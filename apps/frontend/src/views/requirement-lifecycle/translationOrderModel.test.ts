import assert from 'node:assert/strict';
import test from 'node:test';
import {
    buildTransflowCreateUrl,
    DEFAULT_TRANSFLOW_CREATE_PAGE_URL,
    isSafeExternalHttpUrl,
    resolveTranslationOrderId,
    resolveTransflowRequirementUrl,
    resolveTransflowIntegrationReadiness,
} from './translationOrderModel.ts';

test('builds the Transflow create link with only requirement link and source enum', () => {
    const result = new URL(buildTransflowCreateUrl({
        createPageUrl: 'https://trans-flow.example.com/flow-zh/translation-tasks?existing=1',
        requirementUrl: 'https://codrive.example.com/project-space/requirements/req-1?spaceId=space-1',
        sourceCode: '11',
    }));

    assert.equal(result.searchParams.get('existing'), '1');
    assert.equal(
        result.searchParams.get('requirementUrl'),
        'https://codrive.example.com/project-space/requirements/req-1?spaceId=space-1',
    );
    assert.equal(result.searchParams.has('codriveUrl'), false);
    assert.equal(result.searchParams.get('from'), '11');
    assert.equal(result.searchParams.has('taskName'), false);
});

test('defaults to no create URL and preserves local requirement URLs', () => {
    assert.equal(DEFAULT_TRANSFLOW_CREATE_PAGE_URL, '');
    const url = 'http://localhost:5173/project-space/requirements/req-1?spaceId=space-1#translation';
    assert.equal(resolveTransflowRequirementUrl(url), url);
});

test('only opens valid http or https detail links', () => {
    assert.equal(isSafeExternalHttpUrl('https://trans-flow.example.com/tasks/1'), true);
    assert.equal(isSafeExternalHttpUrl('http://localhost:3000/tasks/1'), true);
    assert.equal(isSafeExternalHttpUrl('javascript:alert(1)'), false);
    assert.equal(isSafeExternalHttpUrl('not-a-url'), false);
});

test('keeps BFF requests enabled and gates only the external create entry by config', () => {
    assert.deepEqual(resolveTransflowIntegrationReadiness({}), {
        apiReady: true,
        createReady: false,
    });
    assert.deepEqual(resolveTransflowIntegrationReadiness({
        createPageUrl: '',
        sourceCode: '',
    }), {
        apiReady: true,
        createReady: false,
    });
    assert.equal(resolveTransflowIntegrationReadiness({
        createPageUrl: 'javascript:alert(1)',
        sourceCode: '10',
    }).createReady, false);
    assert.deepEqual(resolveTransflowIntegrationReadiness({
        createPageUrl: 'https://trans-flow.example.com/flow-zh/translation-tasks',
        sourceCode: '10',
    }), {
        apiReady: true,
        createReady: true,
    });
});

test('resolves a Transflow order ID from either an ID or a detail URL', () => {
    assert.equal(resolveTranslationOrderId('  6a90e9fb55ffe40c151b0c1d  '), '6a90e9fb55ffe40c151b0c1d');
    assert.equal(
        resolveTranslationOrderId('https://trans-flow.example.com/flow-zh/translation-tasks/terms?taskId=6a90e9fb55ffe40c151b0c1d&type=1'),
        '6a90e9fb55ffe40c151b0c1d',
    );
    assert.equal(
        resolveTranslationOrderId('https://transflow.example.com/translation-tasks/tf_9001'),
        'tf_9001',
    );
    assert.equal(
        resolveTranslationOrderId('https://transflow.example.com/translation-tasks?translationOrderId=tf_9002'),
        'tf_9002',
    );
    assert.equal(resolveTranslationOrderId('https://transflow.example.com/translation-tasks'), null);
    assert.equal(resolveTranslationOrderId('https://trans-flow.example.com/flow-zh/translation-tasks/terms'), null);
});
