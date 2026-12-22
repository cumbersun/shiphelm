import { afterEach, describe, expect, test, vi } from 'vitest';
import { cleanup, render, waitFor } from '@testing-library/react';
import { MermaidBlock } from './MermaidBlock';

/**
 * C025 回归：mermaid.render 不传第三个参数时会把临时测量节点
 * `<div id="d{id}"><svg id="{id}">` 挂到 document.body，失败路径下不自清理，
 * 于是「Syntax error in text」炸弹图泄漏到宿主页面，关闭弹窗也带不走。
 *
 * 这里按真实行为模拟：插入临时节点后抛错。
 */
const initializeSpy = vi.fn();

vi.mock('mermaid', () => ({
    default: {
        initialize: (...args: unknown[]) => initializeSpy(...args),
        render: async (id: string, code: string) => {
            const temp = document.createElement('div');
            temp.id = `d${id}`;
            temp.innerHTML = `<svg id="${id}"><text>Syntax error in text</text></svg>`;
            document.body.appendChild(temp);
            if (code.includes('BOOM')) throw new Error('Parse error on line 1');
            temp.remove();
            return { svg: `<svg id="${id}"><g/></svg>` };
        },
    },
}));

function bodyLeftovers() {
    return document.body.querySelectorAll('[id^="dmermaid-block-"], [id^="mermaid-block-"], [id^="imermaid-block-"]');
}

afterEach(() => {
    cleanup();
    document.body.querySelectorAll('[id*="mermaid-block-"]').forEach((n) => n.remove());
    initializeSpy.mockClear();
});

describe('MermaidBlock 临时节点清理（C025）', () => {
    test('渲染失败后不在 body 留下 mermaid 临时节点', async () => {
        const { getByText } = render(<MermaidBlock code="BOOM not-a-diagram" />);
        await waitFor(() => getByText(/流程图渲染失败/));
        expect(bodyLeftovers()).toHaveLength(0);
    });

    test('渲染失败的块被卸载后，body 上没有炸弹图残留', async () => {
        const { getByText, unmount } = render(<MermaidBlock code="BOOM not-a-diagram" />);
        await waitFor(() => getByText(/流程图渲染失败/));
        unmount();
        expect(document.body.textContent).not.toMatch(/Syntax error in text/);
        expect(bodyLeftovers()).toHaveLength(0);
    });

    test('渲染成功路径同样不留残留', async () => {
        const { container, unmount } = render(<MermaidBlock code="flowchart TD\n A-->B" />);
        await waitFor(() => expect(container.querySelector('.mermaid-block-diagram')).not.toBeNull());
        unmount();
        expect(bodyLeftovers()).toHaveLength(0);
    });

    test('关闭 mermaid 自带的错误图渲染，改由组件自己展示', async () => {
        const { getByText } = render(<MermaidBlock code="BOOM" />);
        await waitFor(() => getByText(/流程图渲染失败/));
        expect(initializeSpy).toHaveBeenCalledWith(
            expect.objectContaining({ suppressErrorRendering: true, securityLevel: 'strict' }),
        );
    });
});
