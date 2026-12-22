import assert from 'node:assert/strict';
import test from 'node:test';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { ThemeProvider } from '@gate/gate-ui';

import { MindMapViewV5 } from './MindMapViewV5';

test('active ordinary node keeps its status color and selected fill while a review node is active', () => {
    const mindMap = createElement(MindMapViewV5, {
        phases: [
            ['review', {
                title: '需求信息审查',
                phaseOrder: 1,
                cards: [{
                    id: '__requirement_info_review__',
                    title: '需求信息审查',
                    isReview: true,
                }],
            }],
            ['design', {
                title: '设计',
                phaseOrder: 2,
                cards: [{
                    id: 'design_2',
                    nodeCode: 'design_2',
                    title: '需求开发',
                }],
            }],
        ],
        cardStates: {
            __requirement_info_review__: {
                id: '__requirement_info_review__',
                status: 'active',
                title: '需求信息审查',
                series: 'P',
            },
            design_2: {
                id: 'design_2',
                status: 'active',
                title: '需求开发',
                series: 'V',
            },
        },
        onCardClick: () => undefined,
        selectedCardId: 'design_2',
    });
    const markup = renderToStaticMarkup(createElement(ThemeProvider, null, mindMap));

    assert.match(markup, /aria-pressed="true"[^>]*data-node-tone="active"[^>]*class="[^"]*mindmap-v5-node/);
    assert.doesNotMatch(markup, /aria-pressed="true"[^>]*class="[^"]*border-\[/);
});
