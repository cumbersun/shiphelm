import { beforeEach, expect, test, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import { ProjectSpaceTemplatesPage } from './ProjectSpaceTemplatesPage';

const state = vi.hoisted(() => ({
    user: null as { is_super_admin: boolean } | null,
    templates: [] as { id: string; name: string; templateKey?: string; description?: string; version?: number; status: string; isDefault: boolean }[],
}));

vi.mock('@/store/useCurrentUserStore', () => ({
    useCurrentUserStore: (selector: (s: { user: typeof state.user }) => unknown) => selector({ user: state.user }),
}));
vi.mock('@/ui', async () => ({
    ...await import('@/ui/Dialog'),
    ...await import('@/ui/ListToolbarActions'),
    ...await import('@/ui/ListActionButtons'),
    ...await import('@/ui/data-table'),
    SearchInput: ({ value, onChange }: React.InputHTMLAttributes<HTMLInputElement>) => <input aria-label="搜索模板" value={value} onChange={onChange} />,
    DangerConfirmDialog: () => null,
    SectionLoading: () => null,
    Tag: ({ children }: { children: unknown }) => <span>{children as string}</span>,
}));
vi.mock('@/api/rolesApi', () => ({ useRolesQuery: () => ({ data: [], isFetching: false }) }));
vi.mock('@/api/requirementTemplateApi', () => ({
    useTemplatesQuery: () => ({ data: state.templates, isLoading: false, isError: false, refetch: vi.fn() }),
    useTemplateDetailQuery: () => ({}),
    useCreateTemplateMutation: () => ({ mutateAsync: vi.fn(), isPending: false }),
    useDeleteTemplateMutation: () => ({ mutate: vi.fn(), isPending: false }),
}));
vi.mock('./TemplateEditorView', () => ({ TemplateEditorView: () => null }));
vi.mock('@/views/requirement-lifecycle/MindMapView', () => ({ MindMapView: () => null }));

beforeEach(() => {
    Object.defineProperty(window, 'matchMedia', { configurable: true, value: (media: string) => ({
        media, matches: false, addListener: () => {}, removeListener: () => {},
        addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => true,
    }) });
    state.templates = [
        { id: 'draft', name: '草稿模板', status: 'DRAFT', isDefault: false },
        { id: 'published', name: '已发布模板', status: 'PUBLISHED', isDefault: false },
    ];
});

const button = (name: string) => screen.getByRole('button', { name }) as HTMLButtonElement;

test('非系统管理员不能新建、编辑或删除模板', () => {
    state.user = { is_super_admin: false };
    render(<ProjectSpaceTemplatesPage />);

    expect(button('新建模板').disabled).toBe(true);
    for (const name of ['草稿模板', '已发布模板']) {
        expect(button(`编辑${name}`).disabled).toBe(true);
        expect(button(`删除${name}`).disabled).toBe(true);
    }
});

test('系统管理员可新建、编辑模板，已发布模板仍不可删除', () => {
    state.user = { is_super_admin: true };
    render(<ProjectSpaceTemplatesPage />);

    expect(button('新建模板').disabled).toBe(false);
    expect(button('编辑草稿模板').disabled).toBe(false);
    expect(button('删除草稿模板').disabled).toBe(false);
    expect(button('编辑已发布模板').disabled).toBe(false);
    expect(button('删除已发布模板').disabled).toBe(true);
});

test('模板列表为空时，非系统管理员的新增入口不可点击', () => {
    state.user = { is_super_admin: false };
    state.templates = [];
    render(<ProjectSpaceTemplatesPage />);

    expect(button('新建模板').disabled).toBe(true);
    expect(screen.getByText('暂无需求流程模板')).toBeTruthy();
});
