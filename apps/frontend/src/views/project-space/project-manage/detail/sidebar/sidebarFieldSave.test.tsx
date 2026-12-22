import { act, renderHook } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { useSidebarSelectionDraft } from '../../../detail-sidebar/useSidebarSelectionDraft';
import { useProjectDetailFieldEdit } from '../useProjectDetailFieldEdit';

const mocks = vi.hoisted(() => ({ patch: vi.fn(), fetch: vi.fn() }));
vi.mock('@/api/requirementApi', () => ({ usePatchProjectMutation: () => ({ mutateAsync: mocks.patch }), fetchProjectDetail: mocks.fetch }));
vi.mock('@/utils/errorToast', () => ({ showErrorToast: vi.fn() }));

describe('属性保存与草稿', () => {
    it('多选退出后后台保存，失败保留草稿并支持重试', async () => {
        const save = vi.fn().mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(undefined);
        const { result } = renderHook(() => useSidebarSelectionDraft(['one'], save));
        act(() => result.current.open());
        act(() => result.current.change(['one', 'two']));
        await act(() => result.current.close());
        expect(result.current.opened).toBe(false);
        expect(result.current.draft).toEqual(['one', 'two']);
        expect(result.current.error).toBe(true);
        await act(() => result.current.close());
        expect(result.current.opened).toBe(false);
        expect(save).toHaveBeenNthCalledWith(2, ['one', 'two']);
    });
    it('保存期间重复关闭与选择不会产生并发请求或丢失草稿', async () => {
        let finish!: () => void;
        const save = vi.fn(() => new Promise<void>(resolve => { finish = resolve; }));
        const { result } = renderHook(() => useSidebarSelectionDraft([], save));
        act(() => result.current.open());
        act(() => result.current.change(['two']));
        let pending!: Promise<void>;
        act(() => { pending = result.current.close(); });
        act(() => { void result.current.close(); result.current.change(['three']); });
        expect(result.current.saving).toBe(true);
        expect(result.current.draft).toEqual(['two']);
        expect(save).toHaveBeenCalledOnce();
        await act(async () => { finish(); await pending; });
        expect(result.current.saving).toBe(false);
    });
    it('关闭时紧随其后的空 change 不会覆盖已选草稿', async () => {
        const save = vi.fn().mockResolvedValue(undefined);
        const { result } = renderHook(() => useSidebarSelectionDraft([], save));
        act(() => result.current.open());
        act(() => result.current.change(['proj-1', 'proj-2']));
        let pending!: Promise<void>;
        act(() => { pending = result.current.close(); });
        act(() => { result.current.change([]); });
        await act(async () => { await pending; });
        expect(save).toHaveBeenCalledWith(['proj-1', 'proj-2']);
        expect(result.current.opened).toBe(false);
    });
    it('表单选项先退出编辑，保存失败可重试原草稿', async () => {
        mocks.patch.mockReset().mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({});
        const project = { id: 'project', name: '项目', projectType: 'old' } as any;
        let values: any = {};
        const form = { setFieldsValue: vi.fn(next => { values = { ...values, ...next }; }), getFieldsValue: () => values, validateFields: vi.fn().mockResolvedValue({}) } as any;
        const client = new QueryClient();
        const wrapper = ({ children }: {children:ReactNode}) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
        const { result } = renderHook(() => useProjectDetailFieldEdit({ projectForDisplay: project, detailForm: form, businessLineOptions: [], setOptimisticProject: vi.fn(), effectiveProjectId:'project' }), {wrapper});
        act(() => result.current.handleStartDetailFieldEdit('projectType', ['projectType']));
        values.projectType = 'new';
        await act(() => result.current.handleSaveDetailField(['projectType']));
        expect(result.current.editingDetailField).toBeNull();
        expect(result.current.detailSaveError).toBe(true);
        expect(values.projectType).toBe('new');
        mocks.fetch.mockResolvedValue({...project, projectType:'new'});
        await act(() => result.current.retryDetailFieldSave());
        expect(result.current.editingDetailField).toBeNull();
        expect(result.current.detailSaveError).toBe(false);
        expect(mocks.patch).toHaveBeenCalledTimes(2);
    });
});
