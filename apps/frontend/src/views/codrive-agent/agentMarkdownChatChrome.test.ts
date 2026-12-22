import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const css = readFileSync(new URL('../../index.css', import.meta.url), 'utf8');
const agentMessageText = readFileSync(
    new URL('./AgentMessageText.tsx', import.meta.url),
    'utf8',
);

test('uses compact paragraph and block spacing only in agent chat markdown', () => {
    assert.match(
        css,
        /\.agent-markdown-chat p\s*\{\s*margin:\s*1px 0;/,
    );
    assert.match(
        css,
        /\.agent-markdown-chat p \+ p\s*\{\s*margin-top:\s*3px;/,
    );
    assert.match(
        css,
        /\.agent-markdown-chat > p\s*\{\s*margin:\s*0 !important;/,
        'Agent response paragraphs must clear Streamdown block spacing',
    );
    assert.match(
        css,
        /\.agent-markdown-chat > p \+ p\s*\{\s*margin-top:\s*2px !important;/,
        'Agent response paragraphs must use a compact explicit gap',
    );
    assert.match(
        css,
        /\.agent-markdown\.agent-markdown-chat h1,\s*\.agent-markdown\.agent-markdown-chat h2,\s*\.agent-markdown\.agent-markdown-chat h3,\s*\.agent-markdown\.agent-markdown-chat h4\s*\{\s*margin:\s*10px 0 3px;/,
        'Agent response headings should use tighter block spacing',
    );
    assert.match(
        css,
        /\.agent-markdown\.agent-markdown-chat ul,\s*\.agent-markdown\.agent-markdown-chat ol\s*\{\s*margin:\s*5px 0;/,
        'Agent response lists should stay compact beside paragraphs',
    );
    assert.match(
        css,
        /\.agent-markdown\.agent-markdown-chat blockquote\s*\{\s*margin:\s*6px 0;[\s\S]*font-size:\s*0\.92em;/,
        'Agent response quotes should keep a compact vertical rhythm',
    );
});

test('tightens vertical rhythm only for Codrive Agent responses', () => {
    assert.match(
        css,
        /\.agent-markdown\.agent-codrive-response\s*\{\s*line-height:\s*1\.55;/,
    );
    assert.match(
        css,
        /\.agent-markdown\.agent-codrive-response ul,\s*\.agent-markdown\.agent-codrive-response ol\s*\{\s*margin:\s*2px 0;/,
    );
    assert.match(
        css,
        /\.agent-markdown\.agent-codrive-response li\s*\{\s*margin:\s*0;/,
    );
    assert.match(
        css,
        /\.agent-markdown\.agent-codrive-response blockquote\s*\{\s*margin:\s*3px 0;/,
    );
    assert.match(
        css,
        /\.agent-markdown-chat\s*\{\s*line-height:\s*1\.72;/,
        'Topic chat markdown must keep its existing vertical rhythm',
    );
});

test('uses compact tables only in Codrive Agent responses', () => {
    assert.match(
        agentMessageText,
        /agent-markdown agent-markdown-chat agent-codrive-response/,
    );
    assert.match(
        agentMessageText,
        /agent-codrive-response text-\[13px\]/,
        'ordinary Codrive Agent reply text should remain 13px',
    );
    assert.match(
        css,
        /\.agent-codrive-response \[data-streamdown="table-header-cell"\],\s*\.agent-codrive-response \[data-streamdown="table-cell"\]\s*\{\s*padding:\s*4px 6px;\s*font-size:\s*12px;/,
        'Streamdown applies text-sm directly to table cells, so the compact font must target those cells',
    );
    assert.match(
        css,
        /\.agent-codrive-response \[data-streamdown="table-cell"\]/,
    );
    assert.doesNotMatch(
        css,
        /\.agent-codrive-response table\s*\{\s*font-size:/,
    );
    assert.doesNotMatch(
        css,
        /\.agent-markdown-chat table\s*\{\s*font-size:\s*12px;/,
    );
});

test('keeps the transparent table surface with horizontal separators only', () => {
    assert.match(
        css,
        /\.agent-codrive-response \[data-streamdown="table-wrapper"\]\s*\{[^}]*--agent-table-grid:\s*var\(--color-line-border-subtle, var\(--app-border\)\);[^}]*border:\s*0;[^}]*background-color:\s*transparent;[^}]*\}/,
        'the table wrapper should stay transparent and borderless',
    );
    assert.match(
        css,
        /\.agent-codrive-response \[data-streamdown="table-wrapper"\]\s*\{[^}]*position:\s*relative;[^}]*gap:\s*0;[^}]*margin:\s*4px 0;[^}]*padding:\s*0;/,
        'the table wrapper should remove the toolbar row gap',
    );
    assert.match(
        css,
        /\.agent-codrive-response \[data-streamdown="table-wrapper"\] > :first-child:not\(:last-child\)\s*\{[^}]*position:\s*absolute;[^}]*top:\s*3px;[^}]*right:\s*6px;[^}]*height:\s*20px;/,
        'copy and download controls should align with the right side of the table header',
    );
    assert.match(
        css,
        /\.agent-codrive-response \[data-streamdown="table-wrapper"\] table thead th:last-child\s*\{\s*padding-right:\s*56px;\s*\}/,
        'the final table header cell should reserve room for the controls',
    );
    assert.match(
        css,
        /\.agent-codrive-response \[data-streamdown="table-wrapper"\] table\s*\{\s*margin:\s*0;\s*\}/,
        'the table should not add a second vertical margin inside its wrapper',
    );
    assert.match(
        css,
        /\.agent-codrive-response \[data-streamdown="table-wrapper"\] \+ p\s*\{\s*margin-top:\s*12px !important;\s*\}/,
        'the paragraph after a table should keep a readable gap',
    );
    assert.doesNotMatch(
        css,
        /\.agent-codrive-response \[data-streamdown="table-wrapper"\][^}]*border-right:/,
        'Agent response tables should not render vertical separators',
    );
    assert.match(
        css,
        /\.agent-codrive-response \[data-streamdown="table-wrapper"\] table thead th,\s*\.agent-codrive-response \[data-streamdown="table-wrapper"\] table tbody tr:not\(:last-child\) td\s*\{\s*border-bottom:\s*1px solid var\(--agent-table-grid\);\s*\}/,
        'header and body rows should retain the darker horizontal separators',
    );
    assert.doesNotMatch(
        css,
        /\.agent-codrive-response\s*\{[^}]*background(?:-color)?:/,
        'the table tint must not change the whole assistant response bubble',
    );
    assert.match(
        css,
        /\.agent-codrive-response \[data-streamdown="table-wrapper"\] > :first-child:not\(:last-child\) button svg\s*\{\s*width:\s*12px;\s*height:\s*12px;\s*\}/,
        'copy and download icons should render at 12px without shrinking their buttons',
    );
});

test('keeps the table header and cells transparent', () => {
    assert.match(
        css,
        /\.agent-codrive-response \[data-streamdown="table-header"\]\s*\{\s*background-color:\s*transparent;\s*\}/,
        'the full table header should have no background color',
    );
    assert.match(
        css,
        /\.agent-codrive-response \[data-streamdown="table-header-cell"\],\s*\.agent-codrive-response \[data-streamdown="table-cell"\]\s*\{[^}]*background-color:\s*transparent;/,
        'header and body cells should have no background color',
    );
    assert.doesNotMatch(css, /--agent-table-(?:surface|header-surface):/);
});

test('lets assistant replies use the message width without early paragraph wrapping', () => {
    assert.match(
        agentMessageText,
        /text-\[var\(--color-link-default,#0068ff\)\][^\n]*hover:underline/,
        'the collapse control should use the Codrive V5 link color',
    );
    assert.match(
        agentMessageText,
        /variant === 'limenPlain'[\s\S]*\[overflow-wrap:anywhere\]/,
        'Limen assistant replies should wrap long UUIDs and URLs inside the available message width',
    );
    assert.match(
        css,
        /\.agent-markdown\.agent-codrive-response :where\(p, h1, h2, h3, h4, ul, ol, blockquote\)\s*\{\s*max-width:\s*100%;\s*\}/,
        'Codrive replies should override the shared 70ch/72ch reading measure',
    );
    assert.match(
        css,
        /\.agent-codrive-response p\s*\{\s*text-wrap:\s*wrap;\s*\}/,
        'Codrive reply paragraphs should use normal wrapping instead of pretty early wrapping',
    );
});
