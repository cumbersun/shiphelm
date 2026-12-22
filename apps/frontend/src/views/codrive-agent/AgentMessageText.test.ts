import assert from 'node:assert/strict';
import test from 'node:test';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { StaticRouter } from 'react-router-dom/server';
import { AgentMessageText } from './AgentMessageText';

function renderMessageText(text: string): string {
    return renderToStaticMarkup(
        createElement(
            StaticRouter,
            { location: '/' },
            createElement(AgentMessageText, { text }),
        ),
    );
}

test('renders the local-task guidance with direct internal links', () => {
    const html = renderMessageText(
        '当前暂不支持通过 Agent 直接发起本地任务执行。请[前往工作台](/)，找到目标任务后点击「去执行」；也可以[进入需求列表](/project-space/requirements)，打开对应需求后在节点任务卡片中点击「执行任务」。',
    );

    assert.match(
        html,
        /<a[^>]*data-agent-internal-link="true"[^>]*href="\/"[^>]*>前往工作台<\/a>/,
    );
    assert.match(
        html,
        /<a[^>]*data-agent-internal-link="true"[^>]*href="\/project-space\/requirements"[^>]*>进入需求列表<\/a>/,
    );
    assert.doesNotMatch(html, /type="button"[^>]*>前往工作台/);
});

test('keeps external links distinct from direct internal navigation', () => {
    const html = renderMessageText(
        '[外部文档](https://example.com) [后台](/admin)',
    );

    assert.match(
        html,
        /<a[^>]*href="https:\/\/example\.com\/?"[^>]*target="_blank"[^>]*>外部文档<\/a>/,
    );
    assert.doesNotMatch(html, /data-agent-internal-link="true"[^>]*>外部文档/);
    assert.doesNotMatch(html, /href="\/admin"/);
});

test('keeps the existing SkillHub guidance clickable', () => {
    const html = renderMessageText(
        '当前暂不支持通过 Agent 直接新建 Skill。请[前往 SkillHub](/skills)。',
    );

    assert.match(
        html,
        /<a[^>]*data-agent-internal-link="true"[^>]*href="\/skills"[^>]*>前往 SkillHub<\/a>/,
    );
});
