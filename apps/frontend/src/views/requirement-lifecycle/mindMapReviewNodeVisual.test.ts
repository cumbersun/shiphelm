import assert from 'node:assert/strict';
import test from 'node:test';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { ThemeProvider } from '@gate/gate-ui';
import { MindMapViewV5 } from './MindMapViewV5';
import type { CardLifecycleStatus } from '@/types/requirementWorkflow';

for (const status of ['pending', 'active', 'done', 'skipped', 'terminated'] as CardLifecycleStatus[]) {
    test(`review ${status} preserves its state when selected without a colored border`, () => {
        const markup = renderToStaticMarkup(createElement(ThemeProvider, null, createElement(MindMapViewV5, {
            phases: [['review', { title: '审查', phaseOrder: 1, cards: [{ id: 'review', title: '质量审查', isReview: true }] }]],
            cardStates: { review: { id: 'review', status, title: '质量审查', series: 'P' } },
            selectedCardId: 'review', onCardClick: () => undefined,
        })));
        assert.match(markup, new RegExp(`aria-pressed="true"[^>]*data-node-tone="${status === 'active' ? 'review' : status}"`));
        assert.doesNotMatch(markup, /aria-pressed="true"[^>]*class="[^"]*border-\[/);
        if (status === 'terminated') assert.match(markup, /aria-label="已终止"/);
        else assert.match(markup, /review-ai-/);
    });
}
