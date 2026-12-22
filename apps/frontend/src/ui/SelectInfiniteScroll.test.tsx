import { act, fireEvent, render, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { SelectInfiniteScroll } from './SelectInfiniteScroll';

function Options(props: Parameters<typeof SelectInfiniteScroll>[0]) {
    return <div role="listbox"><SelectInfiniteScroll {...props} /></div>;
}

function scrollTo(scrollTop: number) {
    const list = screen.getByRole('listbox');
    Object.defineProperties(list, { clientHeight: { configurable: true, value: 100 }, scrollHeight: { configurable: true, value: 500 } });
    fireEvent.scroll(list, { target: { scrollTop } });
}

it('loads only near the bottom and coalesces scroll events during a pending page', async () => {
    let finish!: () => void;
    const onLoadMore = vi.fn(() => new Promise<void>((resolve) => { finish = resolve; }));
    render(<Options enabled hasMore onLoadMore={onLoadMore} />);
    scrollTo(100);
    expect(onLoadMore).not.toHaveBeenCalled();
    scrollTo(390);
    scrollTo(400);
    expect(onLoadMore).toHaveBeenCalledOnce();
    await act(async () => { finish(); });
});

it('does not load while closed, fetching or at the last page', () => {
    const onLoadMore = vi.fn().mockResolvedValue(undefined);
    const view = render(<Options enabled={false} hasMore onLoadMore={onLoadMore} />);
    scrollTo(400);
    view.rerender(<Options enabled hasMore loading onLoadMore={onLoadMore} />);
    scrollTo(400);
    view.rerender(<Options enabled hasMore={false} onLoadMore={onLoadMore} />);
    scrollTo(400);
    expect(onLoadMore).not.toHaveBeenCalled();
});

it('permits another scroll retry after a failed page and removes the old listener on close', async () => {
    const onLoadMore = vi.fn().mockRejectedValueOnce(new Error('failed')).mockResolvedValue(undefined);
    const view = render(<Options enabled hasMore onLoadMore={onLoadMore} />);
    await act(async () => { scrollTo(400); });
    await act(async () => { scrollTo(400); });
    expect(onLoadMore).toHaveBeenCalledTimes(2);
    view.rerender(<Options enabled={false} hasMore onLoadMore={onLoadMore} />);
    scrollTo(400);
    expect(onLoadMore).toHaveBeenCalledTimes(2);
});
