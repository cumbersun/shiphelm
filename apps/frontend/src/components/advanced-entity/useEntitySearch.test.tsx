import { act, fireEvent, render, renderHook, screen } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { useEntitySearch } from './useEntitySearch';

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

function Field() {
    const search = useEntitySearch();
    return <><input aria-label="搜索" value={search.keyword}
        onChange={(event) => search.setKeyword(event.target.value)}
        onCompositionStart={search.onCompositionStart}
        onCompositionEnd={(event) => search.onCompositionEnd(event.currentTarget.value)}
        onKeyDown={search.onKeyDown} />
        <output>{search.ready ? search.queryKeyword : '等待输入完成'}</output></>;
}

it('debounces the latest input and clears immediately without an old timer restoring it', () => {
    const { result } = renderHook(() => useEntitySearch());
    act(() => result.current.setKeyword('Work'));
    act(() => vi.advanceTimersByTime(200));
    act(() => result.current.setKeyword('Workflow'));
    act(() => vi.advanceTimersByTime(299));
    expect(result.current.ready).toBe(false);
    act(() => vi.advanceTimersByTime(1));
    expect(result.current.queryKeyword).toBe('Workflow');
    act(() => result.current.setKeyword('another'));
    act(() => result.current.setKeyword(''));
    expect(result.current.ready).toBe(true);
    expect(result.current.queryKeyword).toBe('');
    act(() => vi.advanceTimersByTime(1000));
    expect(result.current.queryKeyword).toBe('');
});

it('never makes partial IME text queryable, even when composition pauses or confirms with Enter', () => {
    render(<Field />);
    const input = screen.getByRole('textbox');
    fireEvent.change(input, { target: { value: 'old' } });
    fireEvent.compositionStart(input);
    fireEvent.change(input, { target: { value: 'ce shi' } });
    act(() => vi.advanceTimersByTime(1000));
    fireEvent.keyDown(input, { key: 'Enter', isComposing: true, keyCode: 229 });
    expect(screen.getByRole('status').textContent).toBe('等待输入完成');
    fireEvent.change(input, { target: { value: '测试' } });
    fireEvent.compositionEnd(input);
    fireEvent.keyDown(input, { key: 'Enter', keyCode: 229 });
    act(() => vi.advanceTimersByTime(299));
    expect(screen.getByRole('status').textContent).toBe('等待输入完成');
    act(() => vi.advanceTimersByTime(1));
    expect(screen.getByRole('status').textContent).toBe('测试');
});

it('commits immediately on explicit Enter without restoring a stale keyword later', () => {
    render(<Field />);
    const input = screen.getByRole('textbox');
    fireEvent.change(input, { target: { value: 'Workflow' } });
    fireEvent.keyDown(input, { key: 'Enter' });
    expect(screen.getByRole('status').textContent).toBe('Workflow');
    fireEvent.change(input, { target: { value: '测试' } });
    act(() => vi.advanceTimersByTime(300));
    expect(screen.getByRole('status').textContent).toBe('测试');
});

it('clearing during composition immediately releases the query gate', () => {
    const { result } = renderHook(() => useEntitySearch());
    act(() => result.current.onCompositionStart());
    act(() => result.current.setKeyword('ce'));
    act(() => result.current.clear());
    expect(result.current.composing).toBe(false);
    expect(result.current.ready).toBe(true);
    expect(result.current.queryKeyword).toBe('');
});

it('restores an initial command keyword without issuing an empty query first', () => {
    const { result } = renderHook(() => useEntitySearch('project'));
    expect(result.current.keyword).toBe('project');
    expect(result.current.queryKeyword).toBe('project');
    expect(result.current.ready).toBe(true);
});
