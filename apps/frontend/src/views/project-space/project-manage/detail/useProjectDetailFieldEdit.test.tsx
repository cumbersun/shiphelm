import { act, renderHook } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { useProjectDetailFieldEdit } from './useProjectDetailFieldEdit';
import type { Project } from '@/api/requirementApi';
import type { FormInstance } from 'antd';
import type { ProjectDetailFormValues } from './detailFormModel';

const api = vi.hoisted(() => ({ patch: vi.fn(), fetch: vi.fn() }));
vi.mock('@/api/requirementApi', () => ({ usePatchProjectMutation: () => ({ mutateAsync: api.patch }), fetchProjectDetail: api.fetch }));
vi.mock('@/utils/errorToast', () => ({ showErrorToast: vi.fn() }));
const project = { id: 'p1', name: '项目', projectType: 'old' } as Project;
function mount() {
    let values = { projectType: 'old' };
    const form = { setFieldsValue: vi.fn(), getFieldsValue: () => values, validateFields: vi.fn().mockResolvedValue(undefined) };
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    client.setQueryData(['projects', 'test'], { list: [project] });
    const optimistic = vi.fn();
    const hook = renderHook(() => useProjectDetailFieldEdit({
        projectForDisplay: project, detailForm: form as unknown as FormInstance<ProjectDetailFormValues>,
        businessLineOptions: [], effectiveProjectId: 'p1', setOptimisticProject: optimistic,
    }), { wrapper: ({ children }) => <QueryClientProvider client={client}>{children}</QueryClientProvider> });
    act(() => hook.result.current.handleStartDetailFieldEdit('projectType', ['projectType']));
    values = { projectType: 'new' };
    return { ...hook, form, optimistic, client, setValue: (projectType: string) => { values = { projectType }; } };
}
beforeEach(() => { vi.clearAllMocks(); api.patch.mockResolvedValue({}); api.fetch.mockResolvedValue({ ...project, projectType: 'new' }); });

describe('project form selection transaction', () => {
    it('closes validated selection while saving and retries the original patch after failure', async () => {
        let reject!: (error: Error) => void;
        api.patch.mockImplementationOnce(() => new Promise((_, no) => { reject = no; }));
        const { result, setValue, client } = mount();
        let pending!: Promise<void>;
        await act(async () => { pending = result.current.handleSaveDetailField(['projectType']); });
        expect(result.current.editingDetailField).toBeNull();
        expect(result.current.savingDetailField).toBe(true);
        await act(async () => { reject(new Error('offline')); await pending; });
        expect(result.current.detailSaveError).toBe(true);
        expect(client.getQueryData<{ list: Project[] }>(['projects', 'test'])?.list[0].projectType).toBe('old');
        setValue('unrelated-form-change');
        await act(async () => result.current.retryDetailFieldSave());
        expect(api.patch.mock.calls.map(call => call[0])).toEqual([{ projectType: 'new' }, { projectType: 'new' }]);
        expect(result.current.detailSaveError).toBe(false);
    });
    it('leaves invalid input editable and does not write', async () => {
        const { result, form } = mount();
        form.validateFields.mockRejectedValue({ errorFields: ['invalid'] });
        await act(async () => result.current.handleSaveDetailField(['projectType']));
        expect(result.current.editingDetailField).toBe('projectType');
        expect(api.patch).not.toHaveBeenCalled();
    });
    it('does not retry a successful write when the subsequent refresh fails', async () => {
        api.fetch.mockRejectedValueOnce(new Error('refresh offline'));
        const { result, optimistic } = mount();
        await act(async () => result.current.handleSaveDetailField(['projectType']));
        expect(result.current.detailSaveError).toBe(false);
        expect(optimistic).toHaveBeenLastCalledWith(expect.objectContaining({ projectType: 'new' }));
        act(() => result.current.retryDetailFieldSave());
        expect(api.patch).toHaveBeenCalledTimes(1);
    });
    it('ignores delayed close events after cancellation', async () => {
        const { result } = mount();
        act(() => result.current.handleCancelDetailFieldEdit());
        await act(async () => result.current.handleSaveDetailField(['projectType']));
        expect(api.patch).not.toHaveBeenCalled();
    });
});
