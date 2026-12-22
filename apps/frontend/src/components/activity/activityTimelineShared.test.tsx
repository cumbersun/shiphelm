import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { openPreviewModal } from '@/components/GlobalPreviewModal/store';
import { ActivityContent, formatAbsoluteTime, formatRelativeTime } from './activityTimelineShared';

vi.mock('@/components/GlobalPreviewModal/store', () => ({ openPreviewModal: vi.fn() }));

vi.mock('@gate/gate-ui', () => ({
    Avatar: () => null,
    Checkbox: () => null,
}));

vi.mock('@/store/useCurrentUserStore', () => ({
    useCurrentUserStore: (selector: (state: { user: { userId: string } | null }) => unknown) => selector({ user: null }),
}));

vi.mock('@/api/requirementApi', () => ({
    useAllUsersQuery: () => ({ data: [] }),
}));

class ResizeObserverStub {
    observe() {}
    unobserve() {}
    disconnect() {}
}

Object.defineProperty(window, 'ResizeObserver', { value: ResizeObserverStub });
Object.defineProperty(globalThis, 'ResizeObserver', { value: ResizeObserverStub });

afterEach(() => {
    cleanup();
    vi.useRealTimers();
    vi.clearAllMocks();
});

describe('activity time formatting', () => {
    it('formats hover precision with seconds and UTC offset', () => {
        expect(formatAbsoluteTime(1_700_000_000)).toMatch(/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2} \(UTC[+-]\d{1,2}(?::\d{2})?\)$/);
    });

    it('keeps inline timeline labels compact while reserving precision for Tooltip', () => {
        vi.useFakeTimers();
        const now = new Date(2026, 7, 19, 10, 0, 0).getTime();
        vi.setSystemTime(now);

        expect(formatRelativeTime(Math.floor((now - 86_400_000) / 1000))).toBe('昨天');
        expect(formatRelativeTime(Math.floor((now - 8 * 86_400_000) / 1000))).not.toContain(':');
    });
});

describe('ActivityContent', () => {
    it('renders Markdown tables through the shared DataTable component', () => {
        const { container } = render(
            <ActivityContent content={{ raw: '| 名称 | 状态 |\n| --- | --- |\n| 动态区 | 已完成 |\n| 表格 | 需要调整 |' }} />,
        );

        expect(screen.getByText('名称')).toBeTruthy();
        expect(screen.getByText('状态')).toBeTruthy();
        expect(screen.getByText('动态区')).toBeTruthy();
        expect(screen.getByText('已完成')).toBeTruthy();
        expect(screen.getByText('表格')).toBeTruthy();
        expect(screen.getByText('需要调整')).toBeTruthy();
        const headers = container.querySelectorAll('th');
        expect(headers).toHaveLength(2);
        expect(headers[0].className).not.toContain('border-l');
        expect(headers[1].className).toContain('border-l');
        expect(headers[1].className).toContain('border-[var(--color-border-subtle,var(--app-border,#e5e7eb))]');
        const cells = container.querySelectorAll('[data-dt-cell="true"]');
        expect(cells).toHaveLength(4);
        expect(cells[0].className).not.toContain('border-l');
        expect(cells[1].className).toContain('border-l');
        expect(cells[1].className).toContain('border-[var(--color-border-subtle,var(--app-border,#e5e7eb))]');
        expect(cells[2].className).not.toContain('border-l');
        expect(cells[3].className).toContain('border-l');
        expect(cells[0].className).not.toContain('!border-b-0');
        expect(cells[1].className).not.toContain('[border-bottom-style:none]');
        expect(cells[2].className).toContain('!border-b-0');
        expect(cells[3].className).toContain('[border-bottom-style:none]');
    });

    it('renders Markdown quotes inside the shared typography layer', () => {
        const { container } = render(<ActivityContent content={{ raw: '> 这是引用内容' }} />);

        const quote = container.querySelector('blockquote');
        expect(quote).toBeTruthy();
        // 引用、标题、正文的字号行高统一由 markdownTypography.css 出，组件里不再逐个挂 className，
        // 否则编辑器和预览又会各写一套。这里只锁「容器挂了共享层」这件事。
        expect(container.querySelector('.markdown-typography')).toBeTruthy();
        expect(quote?.className).toBeFalsy();
        expect(screen.getByText('这是引用内容')).toBeTruthy();
    });

    it('constrains Markdown images and opens their photo preview', () => {
        const { container } = render(
            <ActivityContent content={{ raw: '![设计截图](https://files.example/design.png)' }} />,
        );
        const preview = screen.getByRole('button', { name: '预览图片：设计截图' });
        const image = container.querySelector('img');
        expect(image?.className).toContain('max-h-[210px]');
        expect(image?.className).toContain('max-w-[210px]');
        expect(image?.className).toContain('object-contain');
        fireEvent.click(preview);
        expect(openPreviewModal).toHaveBeenCalledWith({
            url: 'https://files.example/design.png', fileName: '设计截图', kind: 'image',
        });
    });

    it('lays consecutive Markdown images out horizontally with gaps', () => {
        const { container } = render(
            <ActivityContent content={{ raw: '![第一张](https://files.example/one.png)\n\n![第二张](https://files.example/two.png)' }} />,
        );

        const imageGroup = container.querySelector('.flex.flex-wrap.gap-2');
        expect(imageGroup).toBeTruthy();
        expect(imageGroup?.querySelectorAll('button[aria-label^="预览图片"]')).toHaveLength(2);
    });

    it('renders reserved color links as inline-styled spans instead of anchors', () => {
        const { container } = render(
            <ActivityContent content={{ raw: '前面[红色文字](#activity-color-c=%23ff0000)后面' }} />,
        );

        expect(screen.getByText('红色文字')).toBeTruthy();
        const colored = screen.getByText('红色文字').closest('span');
        expect(colored).toBeTruthy();
        expect(colored?.getAttribute('style')).toContain('rgb(255, 0, 0)');
        expect(container.querySelector('a[href^="#activity-color-"]')).toBeNull();
    });
});
