import { act, renderHook } from '@testing-library/react';
import { describe, it, expect, vi } from 'vitest';
import { propertySelectionEqual, usePropertySelectionDraft } from './usePropertySelectionDraft';

describe('property selection transactions', () => {
    it('cancels to the opening value and never saves; reopens from the latest value', () => {
        const save = vi.fn();
        const { result, rerender } = renderHook(({ value }) => usePropertySelectionDraft({ value, onSave: save, equal: propertySelectionEqual }), { initialProps: { value: ['a'] } });
        act(() => result.current.open());
        act(() => result.current.updateDraft(['b']));
        act(() => result.current.cancel());
        expect(result.current.draft).toEqual(['a']);
        expect(result.current.opened).toBe(false);
        expect(save).not.toHaveBeenCalled();
        rerender({ value: ['c'] });
        act(() => result.current.open());
        expect(result.current.draft).toEqual(['c']);
    });
    it('confirms a local form draft synchronously, without requiring a server write', () => {
        const save = vi.fn();
        const { result } = renderHook(() => usePropertySelectionDraft({ value: ['a'], onSave: save, equal: propertySelectionEqual }));
        act(() => result.current.open());
        act(() => result.current.updateDraft(['b']));
        act(() => { void result.current.commit(); });
        expect(save).toHaveBeenCalledExactlyOnceWith(['b']);
        expect(result.current.opened).toBe(false);
    });
    it('unchanged multi selections do not save, including a reordered array', () => {
        const save = vi.fn();
        const { result } = renderHook(() => usePropertySelectionDraft({ value: ['a', 'b'], onSave: save, equal: propertySelectionEqual }));
        act(() => result.current.open());
        act(() => { void result.current.commit(['b', 'a']); });
        expect(save).not.toHaveBeenCalled();
        expect(result.current.opened).toBe(false);
    });
    it('retains a failed detail draft for retry and closes only after success', async () => {
        const save = vi.fn().mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(undefined);
        const { result } = renderHook(() => usePropertySelectionDraft({ value: 'a', onSave: save }));
        act(() => result.current.open());
        act(() => result.current.updateDraft('b'));
        await act(async () => { await result.current.commit(); });
        expect(result.current.opened).toBe(true);
        expect(result.current.error).toBe('保存失败，请重试');
        expect(result.current.draft).toBe('b');
        await act(async () => { await result.current.commit(); });
        expect(save).toHaveBeenCalledTimes(2);
        expect(result.current.opened).toBe(false);
    });
    it('blocks duplicate submits and cancellation while saving', async () => {
        let finish!: () => void;
        const save = vi.fn(() => new Promise<void>(resolve => { finish = resolve; }));
        const { result } = renderHook(() => usePropertySelectionDraft({ value: 'a', onSave: save }));
        act(() => result.current.open());
        act(() => result.current.updateDraft('b'));
        let pending!: Promise<void>;
        act(() => { pending = result.current.commit(); });
        act(() => { void result.current.commit(); result.current.cancel(); });
        expect(save).toHaveBeenCalledTimes(1);
        expect(result.current.opened).toBe(true);
        expect(result.current.localSaving).toBe(true);
        await act(async () => { finish(); await pending; });
        expect(result.current.opened).toBe(false);
    });
    it('does not commit a cancelled selection from a late callback', () => {
        const save = vi.fn();
        const { result } = renderHook(() => usePropertySelectionDraft({ value: 'a', onSave: save }));
        act(() => result.current.open());
        const lateCommit = result.current.commit;
        act(() => result.current.cancel());
        act(() => { void lateCommit('b'); });
        expect(save).not.toHaveBeenCalled();
    });
    it('closes without saving if permission becomes read-only', () => {
        const save = vi.fn();
        const { result, rerender } = renderHook(({ readOnly }) => usePropertySelectionDraft({ value: 'a', onSave: save, readOnly }), { initialProps: { readOnly: false } });
        act(() => result.current.open());
        act(() => result.current.updateDraft('b'));
        rerender({ readOnly: true });
        expect(result.current.opened).toBe(false);
        expect(result.current.draft).toBe('a');
        act(() => result.current.open());
        expect(result.current.opened).toBe(false);
        expect(save).not.toHaveBeenCalled();
    });
    it('accepts a fresh empty array without a render loop', () => {
        const { result, rerender } = renderHook(() => usePropertySelectionDraft({ value: [] as string[], onSave: vi.fn(), equal: propertySelectionEqual }));
        rerender();
        expect(result.current.draft).toEqual([]);
    });
});
