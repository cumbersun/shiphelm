import { beforeEach, expect, test, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { CreateTemplateModal } from './ProjectSpaceTemplatesPage';

const api = vi.hoisted(() => ({ create: vi.fn(), detail: vi.fn(), error: vi.fn(), roles: [] as { roleKey: string; roleId: string }[] }));
vi.mock('@/ui', async () => ({
    ...await import('@/ui/Dialog'),
    CreateButton: () => null,
    DangerConfirmDialog: () => null,
    DeleteButton: () => null,
    EditButton: () => null,
    SectionLoading: () => null,
    Tag: () => null,
}));
vi.mock('@/api/rolesApi', () => ({ useRolesQuery: () => ({ data: api.roles, isFetching: false }) }));
vi.mock('@/api/requirementTemplateApi', () => ({
    useCreateTemplateMutation: () => ({ mutateAsync: api.create, isPending: false }),
    useTemplateDetailQuery: (id: unknown) => { api.detail(id); return {}; },
}));
vi.mock('./TemplateEditorView', () => ({ TemplateEditorView: () => null }));
vi.mock('./ProjectSpaceSidebarToggle', () => ({ ProjectSpaceSidebarToggle: () => null }));
vi.mock('@/views/requirement-lifecycle/MindMapView', () => ({ MindMapView: () => null }));
vi.mock('@/utils/errorToast', () => ({ showErrorToast: (e: unknown) => api.error(e) }));

beforeEach(() => {
    vi.clearAllMocks();
    Object.defineProperty(window, 'matchMedia', { configurable: true, value: (media: string) => ({
        media, matches: false, addListener: () => {}, removeListener: () => {},
        addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => true,
    }) });
    api.roles = ['PD', 'UI', 'PMO', 'DEV', 'QC'].map(roleKey => ({ roleKey, roleId: `env-${roleKey}` }));
    api.create.mockResolvedValue({ id: 'created' });
});
async function fill(preset: string) {
    const created = vi.fn();
    render(<CreateTemplateModal open onClose={() => {}} onCreated={created} templateList={[]} />);
    const option = screen.getByRole('option', { name: preset }) as HTMLOptionElement;
    fireEvent.change(screen.getByRole('combobox'), { target: { value: option.value } });
    fireEvent.change(screen.getByPlaceholderText('例：标准研发流程'), { target: { value: '预设测试' } });
    fireEvent.change(screen.getByPlaceholderText('例：standard_dev_flow'), { target: { value: 'preset_test' } });
    fireEvent.click(screen.getByRole('button', { name: /创\s*建/ }));
    return created;
}
test.each([['内置预设：产品需求', 8], ['内置预设：快速优化', 4]])('选择 %s 后提交草稿并打开编辑器', async (label, count) => {
    const created = await fill(label as string);
    await waitFor(() => expect(created).toHaveBeenCalledWith('created'));
    const payload = api.create.mock.calls[0][0];
    expect(payload).toMatchObject({ name: '预设测试', templateKey: 'preset_test', status: 'DRAFT', isDefault: false });
    expect(payload.phases).toHaveLength(count as number);
    if (label === '内置预设：产品需求') {
        expect(payload.phases[6]).toMatchObject({
            phaseCode: 'PRE_RELEASE',
            nodes: [{
                nodeCode: 'pre_release_1',
                title: '预发验证',
                statusText: '预发测试中',
            }],
        });
    }
    expect(api.detail.mock.calls.every(([id]) => id === null)).toBe(true);
});
test('缺失角色阻止提交并显示错误', async () => {
    api.roles = [];
    const created = await fill('内置预设：产品需求');
    await waitFor(() => expect(api.error).toHaveBeenCalled());
    expect(api.error.mock.calls[0][0].message).toContain('PD');
    expect(api.create).not.toHaveBeenCalled();
    expect(created).not.toHaveBeenCalled();
});
test('创建接口失败保留弹窗并显示错误', async () => {
    api.create.mockRejectedValueOnce(new Error('保存失败'));
    const created = await fill('内置预设：快速优化');
    await waitFor(() => expect(api.error).toHaveBeenCalled());
    expect(created).not.toHaveBeenCalled();
    expect((screen.getByPlaceholderText('例：标准研发流程') as HTMLInputElement).value).toBe('预设测试');
});
