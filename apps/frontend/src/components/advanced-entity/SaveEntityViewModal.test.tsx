/**
 * @file src/components/advanced-entity/SaveEntityViewModal.test.tsx
 * @module query-views
 * @description 视图管理测试。
 * @owner beckham-be
 */
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import * as GateUI from '@gate/gate-ui';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ComponentProps } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ViewReadScopeSelect } from './ViewReadScopeSelect';
import { SaveEntityViewModal } from './SaveEntityViewModal';
import { defaultViewSettings } from '@/api/queryViewManagementDefaults';

// Keep the modal's state/effects real; replace only picker UI dependencies.
vi.mock('@/ui', () => ({
    InlineLoading: () => <span>加载中</span>,
    UserSelect: ({ options, selectedIds, onSelectedIdsChange, disabled, dropdownPosition, withinPortal, zIndex }: {
        options: Array<{ value: string; label: string; avatarUrl?: string; disabled?: boolean }>;
        selectedIds: string[];
        onSelectedIdsChange: (ids: string[]) => void;
        disabled?: boolean;
        dropdownPosition?: string;
        withinPortal?: boolean;
        zIndex?: number;
    }) => (
        <select multiple value={selectedIds} disabled={disabled} data-dropdown-position={dropdownPosition} data-within-portal={withinPortal} data-z-index={zIndex}
            onChange={(event) => onSelectedIdsChange(Array.from(event.currentTarget.selectedOptions, (option) => option.value))}>
            {options.map((option) => <option key={option.value} value={option.value} disabled={option.disabled} data-avatar-url={option.avatarUrl}>{option.label}</option>)}
        </select>
    ),
}));

vi.mock('@/api/queryViewManagementApi', async original => ({ ...(await original<object>()), fetchViewManagementCatalog: async () => ({ folders: [], favorites: [], canCreateRoot: false, businesses: [{ id: 'root', name: '平台', memberIds: ['viewer'] }, { id: 'child', parentId: 'root', name: '研发', memberIds: ['viewer'] }, { id: 'child-2', parentId: 'root', name: '测试', memberIds: [] }, { id: 'standalone', name: '独立业务线', memberIds: ['viewer'] }] }) }));
vi.mock('@gate/popover', () => ({ Popover: ({ opened, content, children, position, flip }: { opened: boolean; content: React.ReactNode; children: React.ReactNode; position?: string; flip?: boolean }) => <div data-popover-position={position} data-popover-flip={flip}>{children}{opened ? content : null}</div> }));

vi.mock('antd', () => ({
    Select: ({ options, value, onChange, disabled, placeholder }: {
        options: Array<{ value: string; label: string }>;
        value: string[];
        onChange: (ids: string[]) => void;
        disabled?: boolean;
        placeholder?: string;
    }) => (
        <select multiple aria-label={placeholder} value={value} disabled={disabled}
            onChange={(event) => onChange(Array.from(event.currentTarget.selectedOptions, (option) => option.value))}>
            {options.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
        </select>
    ),
}));

type ModalProps = ComponentProps<typeof SaveEntityViewModal>;
const users = [{ value: 'editor', label: '协作者甲' }, { value: 'viewer', label: '成员乙' }];

it('shows saved member avatars before directory loading and retains them when directory results omit avatars', async () => {
    let resolveDirectory!: (options: Array<{ value: string; label: string }>) => void;
    const directory = new Promise<Array<{ value: string; label: string }>>((resolve) => { resolveDirectory = resolve; });
    renderModal({ initialName: '头像回显', initialVisibility: 'specified',
        initialCollaborators: [
            { type: 'user', id: 'editor', name: '协作者甲', role: 'editor', avatarUrl: 'https://example.com/editor.png' },
            { type: 'user', id: 'viewer', name: '成员乙', role: 'viewer', avatarUrl: 'https://example.com/viewer.png' },
        ], searchCollaborators: async () => directory });
    for (const option of screen.getAllByRole('option', { name: '协作者甲' })) expect(option.getAttribute('data-avatar-url')).toBe('https://example.com/editor.png');
    expect(screen.getByRole('option', { name: '成员乙' }).getAttribute('data-avatar-url')).toBe('https://example.com/viewer.png');
    await act(async () => { resolveDirectory(users); await directory; });
    for (const option of screen.getAllByRole('option', { name: '协作者甲' })) expect(option.getAttribute('data-avatar-url')).toBe('https://example.com/editor.png');
    for (const option of screen.getAllByRole('option', { name: '成员乙' })) expect(option.getAttribute('data-avatar-url')).toBe('https://example.com/viewer.png');
});

function renderModal(overrides: Partial<ModalProps> = {}) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    let props: ModalProps = { canCreateSpaceView: true, open: true, title: '另存为', submitText: '创建', onCancel: vi.fn(), onSubmit: vi.fn(), ...overrides };
    const element = () => <QueryClientProvider client={client}><SaveEntityViewModal {...props} /></QueryClientProvider>;
    const view = render(element());
    return {
        onSubmit: props.onSubmit,
        rerender: (next: Partial<ModalProps> = {}) => {
            props = { ...props, ...next };
            view.rerender(element());
        },
    };
}

function nameInput() {
    return screen.getByPlaceholderText('请输入视图名称') as HTMLInputElement;
}

it('personal views retain their own private ACL regardless of directory', () => {
    const view = renderModal({ managementMode: true, initialName: '个人视图', entity: 'requirements',
        initialManagement: { ...defaultViewSettings(), ownership: 'personal', folderId: 'personal' },
        folderOptions: [{ value: 'personal', label: '我的目录', scope: 'personal' }],
    });
    expect(screen.getByText('可见范围')).toBeTruthy();
    expect((screen.getByRole('radio', { name: /公开/ }) as HTMLInputElement).disabled).toBe(true);
    expect((screen.getByRole('radio', { name: /指定成员/ }) as HTMLInputElement).checked).toBe(true);
    expect(screen.getByRole('button', { name: '选择业务线或人员' })).toBeTruthy();
    fireEvent.mouseEnter(screen.getByRole('button', { name: '所属文件夹说明' }));
    expect(screen.getByRole('tooltip').textContent).toContain('不决定视图的可见范围和编辑权限');
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    expect(view.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ visibility: 'private', collaborators: [], management: expect.objectContaining({ ownership: 'personal', folderId: 'personal' }) }));
});

it.each([false, true])('personal views can save specified viewers (editing=%s)', (editing) => {
    const view = renderModal({ managementMode: true, editing, initialName: '个人共享视图',
        initialVisibility: 'private', collaboratorOptions: users,
        initialManagement: { ...defaultViewSettings(), ownership: 'personal', folderId: 'personal' },
        folderOptions: [{ value: 'personal', label: '我的目录', scope: 'personal' }],
    });
    fireEvent.click(screen.getByRole('radio', { name: /公开/ }));
    expect((screen.getByRole('radio', { name: /指定成员/ }) as HTMLInputElement).checked).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '选择业务线或人员' }));
    fireEvent.click(screen.getByRole('checkbox', { name: '选择人员：成员乙' }));
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    expect(view.onSubmit).toHaveBeenCalledWith(expect.objectContaining({
        visibility: 'specified', collaborators: [{ type: 'user', id: 'viewer', name: '成员乙', role: 'viewer' }],
        management: expect.objectContaining({ ownership: 'personal' }),
    }));
});

beforeEach(() => {
    const consoleError = console.error;
    vi.spyOn(console, 'error').mockImplementation((...args: unknown[]) => {
        // Fail promptly on the original infinite effect loop instead of hanging the runner.
        if (String(args[0]).includes('Maximum update depth exceeded')) throw new Error('表单陷入循环初始化');
        consoleError(...args);
    });
});

afterEach(() => vi.restoreAllMocks());

describe('SaveEntityViewModal initialization', () => {
    it('preserves edits and submits chosen visibility, people and navigation after a parent rerender', async () => {
        const user = userEvent.setup();
        const view = renderModal({ collaboratorOptions: users });
        fireEvent.change(nameInput(), { target: { value: '我的新视图' } });
        fireEvent.click(screen.getByRole('radio', { name: /指定成员/ }));
        await user.selectOptions(screen.getAllByRole('listbox')[0], 'editor');
        await user.selectOptions(screen.getAllByRole('listbox')[1], 'viewer');
        await user.selectOptions(screen.getByRole('combobox'), 'space');
        view.rerender();

        expect(nameInput().value).toBe('我的新视图');
        expect((screen.getByRole('radio', { name: /指定成员/ }) as HTMLInputElement).checked).toBe(true);
        fireEvent.click(screen.getByRole('button', { name: '创建' }));
        expect(view.onSubmit).toHaveBeenCalledWith({
            name: '我的新视图', visibility: 'specified',
            collaborators: [
                { type: 'user', id: 'editor', name: '协作者甲', role: 'editor' },
                { type: 'user', id: 'viewer', name: '成员乙', role: 'viewer' },
            ],
            nav: { pinned: true, scope: 'space' }, spaceIds: [],
        });
    });

    it('restores the original defaults when reopened', async () => {
        const view = renderModal();
        fireEvent.change(nameInput(), { target: { value: '未保存的名称' } });
        fireEvent.click(screen.getByRole('radio', { name: /指定成员/ }));
        await userEvent.selectOptions(screen.getByRole('combobox'), 'space');
        view.rerender({ open: false });
        view.rerender({ open: true });

        expect(nameInput().value).toBe('');
        expect((screen.getByRole('radio', { name: /公开/ }) as HTMLInputElement).checked).toBe(true);
        expect((screen.getByRole('combobox') as HTMLSelectElement).value).toBe('personal');
        expect((screen.getByRole('button', { name: '创建' }) as HTMLButtonElement).disabled).toBe(true);
    });

    it('does not erase typing when the collaborator directory finishes loading', async () => {
        let resolveUsers!: (value: typeof users) => void;
        const directory = new Promise<typeof users>((resolve) => { resolveUsers = resolve; });
        renderModal({ searchCollaborators: () => directory });
        fireEvent.change(nameInput(), { target: { value: '加载期间填写' } });
        fireEvent.click(screen.getByRole('radio', { name: /指定成员/ }));
        await act(async () => { resolveUsers(users); });
        expect(await screen.findAllByRole('option', { name: '协作者甲' })).toHaveLength(2);
        expect(nameInput().value).toBe('加载期间填写');
        expect((screen.getByRole('radio', { name: /指定成员/ }) as HTMLInputElement).checked).toBe(true);
    });
});

it('defaults archive placement without exposing owner or visibility space fields', () => {
    const view = renderModal({ managementMode: true, initialName: '固定回归', requiredSpaceId: 'space-a', showSpaceSelector: true,
        initialSpaceIds: ['space-a'], spaceOptions: [{ value: 'space-a', label: '空间甲' }],
        folderOptions: [{ value: 'folder-a', label: '平台 / 回归' }], showPinToNav: false });
    expect((screen.getByRole('combobox', { name: '所属文件夹' }) as HTMLSelectElement).value).toBe('folder-a');
    expect(screen.queryByText('视图所属空间')).toBeNull();
    expect(screen.queryByText('视图可见空间')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    expect(view.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ spaceIds: ['space-a'], management: expect.objectContaining({ folderId: 'folder-a', viewType: 'condition' }) }));
});

it.each([undefined, 'personal'] as const)('hides scope and preserves its implicit value (%s)', (initialNavScope) => {
    const view = renderModal({ managementMode: true, initialNavScope, initialName: '范围兼容',
        folderOptions: [{ value: 'folder', label: '空间目录', scope: 'space' }],
        initialManagement: { ownership: initialNavScope ?? 'space', folderId: 'folder', viewType: 'condition', description: '', color: 'none', columnWidths: {}, columnNames: {}, fixedLeft: [], itemIds: [], revision: 0 } });
    expect(screen.queryByText('视图范围')).toBeNull();
    expect(screen.queryByText('添加至导航')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    expect(view.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ nav: { pinned: true, scope: initialNavScope ?? 'space' } }));
});

it('selects multiple same-type sources without changing archive ownership', async () => {
    const view = renderModal({ managementMode: true, requiredSpaceId: 'space-a', initialName: '跨空间视图',
        entity: 'requirements', entityOptions: [{ value: 'requirements', label: '需求' }, { value: 'tasks', label: '任务' }],
        initialManagement: { ...defaultViewSettings(), sourceSpaceId: 'space-a', folderId: 'folder' },
        initialSpaceIds: ['space-a'], showSpaceSelector: true,
        spaceOptions: [{ value: 'space-a', label: '空间甲' }, { value: 'space-b', label: '空间乙' }], folderOptions: [{ value: 'folder', label: '目录' }] });
    fireEvent.click(screen.getByRole('combobox', { name: '数据源' }));
    expect(screen.queryByRole('button', { name: '需求' })).toBeNull();
    fireEvent.click(await screen.findByRole('button', { name: '空间乙' }));
    expect(screen.queryByRole('button', { name: '任务' })).toBeNull();
    fireEvent.click(await screen.findByRole('button', { name: '需求' }));
    expect(screen.getByRole('button', { name: '移除数据源：空间乙 / 需求' })).toBeTruthy();
    const source = screen.getByRole('combobox', { name: '数据源' });
    expect(source.parentElement?.contains(screen.getByLabelText('已选数据源'))).toBe(true);
    expect(screen.queryByText('继续添加数据源（空间 / 工作项类型）')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    expect(view.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ spaceIds: ['space-a'], management: expect.objectContaining({ sourceSpaceIds: ['space-a', 'space-b'], folderId: 'folder' }) }));
    fireEvent.click(screen.getByRole('button', { name: '移除数据源：空间甲 / 需求' }));
    expect(screen.getByRole('combobox', { name: '数据源' }).getAttribute('aria-expanded')).toBe('false');
    fireEvent.click(screen.getByRole('button', { name: '移除数据源：空间乙 / 需求' }));
    expect(screen.getByRole('button', { name: '创建' }).hasAttribute('disabled')).toBe(true);
    expect(screen.getByText('请选择数据源（空间 / 工作项类型）')).toBeTruthy();
    fireEvent.click(screen.getByRole('combobox', { name: '数据源' }));
    fireEvent.click(await screen.findByRole('button', { name: '空间甲' }));
    expect(screen.getByRole('button', { name: '任务' })).toBeTruthy();
});

it('requires an explicit data source selection in the new management form', () => {
    renderModal({ managementMode: true, requiredSpaceId: 'space-a', initialName: '待选来源', entityOptions: [{ value: 'requirements', label: '需求' }],
        initialManagement: { folderId: 'folder', viewType: 'condition', description: '', color: 'none', columnWidths: {}, columnNames: {}, fixedLeft: [], itemIds: [], revision: 0 } });
    expect((screen.getByRole('button', { name: '创建' }) as HTMLButtonElement).disabled).toBe(true);
    expect(screen.queryByRole('textbox', { name: '视图描述' })).toBeNull();
    expect(screen.getByRole('button', { name: '所属文件夹说明' })).toBeTruthy();
});

it('space views preserve their own visibility and collaborators', () => {
    const view = renderModal({ managementMode: true, entity: 'requirements', requiredSpaceId: 'space-a', initialName: '空间视图', initialVisibility: 'specified',
        initialCollaborators: [{ type: 'user', id: 'editor', role: 'editor' }],
        initialManagement: { ...defaultViewSettings(), folderId: 'folder' }, folderOptions: [{ value: 'folder', label: '空间目录', scope: 'space' }] });
    expect(screen.getByRole('radio', { name: /指定成员/ })).toBeTruthy();
    expect(screen.getByRole('button', { name: '所属文件夹说明' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    expect(view.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ visibility: 'specified', collaborators: [expect.objectContaining({ id: 'editor', role: 'editor' })] }));
});

it.each([false, true])('locks fields and close actions during saving and restores the draft afterward (management=%s)', (managementMode) => {
    const onCancel = vi.fn();
    const view = renderModal({ managementMode, initialName: '保存中的草稿', initialVisibility: 'specified',
        submitting: true, onCancel, collaboratorOptions: users,
        initialCollaborators: [{ type: 'user', id: 'viewer', name: '成员乙', role: 'viewer' }],
        initialManagement: { folderId: 'folder', viewType: 'condition', description: '', color: 'none', columnWidths: {}, columnNames: {}, fixedLeft: [], itemIds: [], revision: 0 },
        folderOptions: [{ value: 'folder', label: '已有文件夹' }],
        initialSpaceIds: ['space-a'], showSpaceSelector: true,
        spaceOptions: [{ value: 'space-a', label: '空间甲' }],
        dataConfiguration: <button type="button">筛选配置</button>,
    });
    expect(nameInput().disabled).toBe(true);
    expect(screen.getByRole('button', { name: '筛选配置' }).matches(':disabled')).toBe(true);
    for (const field of [...screen.queryAllByRole('radio'), ...screen.queryAllByRole('listbox'), ...screen.getAllByRole('combobox')]) {
        expect((field as HTMLInputElement).disabled).toBe(true);
    }
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    fireEvent.click(screen.getByTestId('gate-modal-close'));
    expect(view.onSubmit).not.toHaveBeenCalled();
    expect(onCancel).not.toHaveBeenCalled();

    view.rerender({ submitting: false });
    expect(screen.getByRole('button', { name: '筛选配置' }).matches(':disabled')).toBe(false);
    expect(nameInput().disabled).toBe(false);
    expect(nameInput().value).toBe('保存中的草稿');
    if (!managementMode) expect((screen.getByRole('radio', { name: /指定成员/ }) as HTMLInputElement).checked).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    expect(view.onSubmit).toHaveBeenCalledTimes(1);
    expect(view.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ name: '保存中的草稿', visibility: 'specified' }));
    fireEvent.click(screen.getByTestId('gate-modal-close'));
    expect(onCancel).toHaveBeenCalledTimes(1);
});

it('editing switches source spaces while locking the work item type', async () => {
    const view = renderModal({ managementMode: true, editing: true, entityDisabled: true, requiredSpaceId: 'space-a', initialName: '切换来源',
        entity: 'requirements', entityOptions: [{ value: 'requirements', label: '需求' }, { value: 'tasks', label: '任务' }],
        initialManagement: { ...defaultViewSettings(), sourceSpaceId: 'space-a', folderId: 'folder' },
        initialSpaceIds: ['space-a'], spaceOptions: [{ value: 'space-a', label: '空间甲' }, { value: 'space-b', label: '空间乙' }],
        folderOptions: [{ value: 'folder', label: '目录' }] });
    fireEvent.click(screen.getByRole('button', { name: '移除数据源：空间甲 / 需求' }));
    fireEvent.click(screen.getByRole('combobox', { name: '数据源' }));
    fireEvent.click(await screen.findByRole('button', { name: '空间乙' }));
    expect(screen.queryByRole('button', { name: '任务' })).toBeNull();
    fireEvent.click(await screen.findByRole('button', { name: '需求' }));
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    expect(view.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ management: expect.objectContaining({ sourceSpaceIds: ['space-b'], sourceSpaceId: 'space-b' }) }));
});

it('opens the current space by default, allows switching, and then restricts other spaces', async () => {
    const changed = vi.fn();
    const view = renderModal({ managementMode: true, requiredSpaceId: 'space-a', initialName: '级联数据源',
        entityOptions: [{ value: 'requirements', label: '需求' }, { value: 'tasks', label: '任务' }],
        initialManagement: { ...defaultViewSettings(), folderId: 'folder' }, folderOptions: [{ value: 'folder', label: '目录' }],
        spaceOptions: [{ value: 'space-a', label: '空间甲' }, { value: 'space-b', label: '空间乙' }], onEntityChange: changed });
    fireEvent.click(screen.getByRole('combobox', { name: '数据源' }));
    expect(screen.getByRole('button', { name: '空间甲' }).getAttribute('data-active')).toBe('true');
    expect(screen.getByRole('button', { name: '需求' })).toBeTruthy();
    fireEvent.click(await screen.findByRole('button', { name: '空间乙' }));
    expect(screen.getByRole('button', { name: '任务' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '需求' }));
    expect(changed).toHaveBeenCalledWith('requirements');
    view.rerender({ entity: 'requirements' });
    expect(screen.getByRole('button', { name: '移除数据源：空间乙 / 需求' })).toBeTruthy();
    fireEvent.click(screen.getByRole('combobox', { name: '数据源' }));
    fireEvent.click(await screen.findByRole('button', { name: '空间甲' }));
    expect(screen.queryByRole('button', { name: '任务' })).toBeNull();
    expect(screen.getByRole('button', { name: '需求' })).toBeTruthy();
});

it('puts the current space first without selecting a source until a type is chosen', async () => {
    const changed = vi.fn();
    const view = renderModal({ managementMode: true, requiredSpaceId: 'current', initialName: '默认定位',
        entityOptions: [{ value: 'requirements', label: '需求' }, { value: 'tasks', label: '任务' }],
        initialManagement: { ...defaultViewSettings(), folderId: 'folder' }, folderOptions: [{ value: 'folder', label: '目录' }],
        spaceOptions: [{ value: 'other', label: '其他空间' }, { value: 'current', label: '本空间' }], onSourceSpacesChange: changed });
    fireEvent.click(screen.getByRole('combobox', { name: '数据源' }));
    const current = screen.getByRole('button', { name: '本空间' });
    expect(current.getAttribute('data-active')).toBe('true');
    expect(current.compareDocumentPosition(screen.getByRole('button', { name: '其他空间' })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(screen.getByRole('button', { name: '任务' })).toBeTruthy();
    expect(changed).not.toHaveBeenCalled();
    expect((screen.getByRole('button', { name: '创建' }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '需求' }));
    expect(changed).toHaveBeenCalledWith(['current']);
    view.rerender({ entity: 'requirements' });
    expect(screen.getByRole('button', { name: '移除数据源：本空间 / 需求' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    expect(view.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ management: expect.objectContaining({ sourceSpaceIds: ['current'] }) }));
});

it('leaves the space choice open when the current space is unavailable', () => {
    renderModal({ managementMode: true, requiredSpaceId: 'missing',
        entityOptions: [{ value: 'requirements', label: '需求' }], spaceOptions: [{ value: 'other', label: '其他空间' }] });
    fireEvent.click(screen.getByRole('combobox', { name: '数据源' }));
    expect(screen.getByRole('button', { name: '其他空间' }).getAttribute('data-active')).toBeNull();
    expect(screen.queryByRole('button', { name: '需求' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '其他空间' }));
    expect(screen.getByRole('button', { name: '需求' })).toBeTruthy();
});

it('shows source loading and disables selection and submission until options are ready', () => {
    const view = renderModal({ managementMode: true, requiredSpaceId: 'space-a', initialName: '加载中', entity: 'requirements',
        entityOptions: [{ value: 'requirements', label: '需求' }], sourceOptionsLoading: true,
        initialManagement: { ...defaultViewSettings(), folderId: 'folder' }, folderOptions: [{ value: 'folder', label: '目录' }],
        spaceOptions: [{ value: 'space-a', label: '空间甲' }] });
    expect(screen.getByRole('status', { name: '正在加载数据源' })).toBeTruthy();
    expect(screen.getByRole('combobox', { name: '数据源' }).hasAttribute('disabled')).toBe(true);
    expect(screen.getByRole('button', { name: '创建' }).hasAttribute('disabled')).toBe(true);
    view.rerender({ sourceOptionsLoading: false });
    expect(screen.queryByRole('status', { name: '正在加载数据源' })).toBeNull();
    expect(screen.getByRole('combobox', { name: '数据源' }).hasAttribute('disabled')).toBe(false);
    expect(screen.getByRole('button', { name: '创建' }).hasAttribute('disabled')).toBe(false);
});

it('shows form guidance only on help hover or focus and retains actionable folder warnings', () => {
    const view = renderModal({ managementMode: true, requiredSpaceId: 'space-a', entityOptions: [{ value: 'requirements', label: '需求' }] });
    expect(screen.queryByRole('tooltip')).toBeNull();
    expect(screen.queryByText(/可选择多个空间的数据源/)).toBeNull();
    expect(screen.getByText('还没有可用文件夹，请先在对应的管理页新建文件夹。')).toBeTruthy();
    const sourceHelp = screen.getByRole('button', { name: '数据源说明' });
    expect(sourceHelp.getAttribute('type')).toBe('button');
    fireEvent.focus(sourceHelp);
    expect(screen.getByRole('tooltip').textContent).toContain('同一视图的工作项类型须一致');
    fireEvent.click(sourceHelp);
    expect(view.onSubmit).not.toHaveBeenCalled();
    fireEvent.blur(sourceHelp);
    expect(screen.queryByRole('button', { name: '视图类型说明' })).toBeNull();
});

it('hides the view type when creating and submits the default condition type', () => {
    const view = renderModal({ managementMode: true, initialName: '条件视图', entity: 'requirements',
        initialManagement: { ...defaultViewSettings(), folderId: 'folder' },
        folderOptions: [{ value: 'folder', label: '目录' }] });
    expect(screen.queryByText('视图类型')).toBeNull();
    expect(screen.queryByRole('combobox', { name: '视图类型' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    expect(view.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ management: expect.objectContaining({ viewType: 'condition' }) }));
});

it('preserves the locked type when editing an existing fixed view', () => {
    const view = renderModal({ managementMode: true, editing: true, initialName: '已有视图', entity: 'requirements',
        initialManagement: { ...defaultViewSettings(), viewType: 'fixed', folderId: 'folder', itemIds: ['item-1'] },
        folderOptions: [{ value: 'folder', label: '目录' }] });
    expect(screen.queryByRole('combobox', { name: '视图类型' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    expect(view.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ management: expect.objectContaining({ viewType: 'fixed', itemIds: ['item-1'] }) }));
});


function restrictedSourceProps(): Partial<ModalProps> {
    return {
        managementMode: true, editing: true, entityDisabled: true, showSpaceSelector: true,
        requiredSpaceId: 'owner', initialName: '管理员创建的BUG视图', submitText: '保存',
        entity: 'bugs', entityOptions: [{ value: 'bugs', label: 'BUG' }],
        initialManagement: { ...defaultViewSettings(), folderId: 'folder', sourceSpaceId: 'foreign-a', sourceSpaceIds: ['foreign-a', 'foreign-b'], revision: 3 },
        initialSpaceIds: ['owner'], spaceOptions: [{ value: 'owner', label: '当前空间' }],
        folderOptions: [{ value: 'folder', label: '空间目录', scope: 'space' }],
    };
}

it('masks inaccessible source ids and allows renaming without changing their saved scope', () => {
    const view = renderModal(restrictedSourceProps());
    expect(screen.getByText('无权限的数据源 1 / BUG')).toBeTruthy();
    expect(screen.getByText('无权限的数据源 2 / BUG')).toBeTruthy();
    expect(document.body.textContent).not.toContain('foreign-a');
    expect(document.body.textContent).not.toContain('foreign-b');
    expect(screen.queryByRole('alert')).toBeNull();
    fireEvent.change(nameInput(), { target: { value: '仅修改名称' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    expect(view.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ name: '仅修改名称', spaceIds: ['owner'], management: expect.objectContaining({ sourceSpaceId: 'foreign-a', sourceSpaceIds: ['foreign-a', 'foreign-b'], revision: 3 }) }));
});

it('blocks source changes that retain an inaccessible space and can restore the original sources without losing the name', () => {
    const view = renderModal(restrictedSourceProps());
    fireEvent.change(nameInput(), { target: { value: '保留编辑草稿' } });
    fireEvent.click(screen.getByRole('button', { name: '移除数据源：无权限的数据源 1 / BUG' }));
    expect(screen.getByRole('alert').textContent).toContain('修改后的数据源包含无权限的空间');
    expect((screen.getByRole('button', { name: '保存' }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    expect(view.onSubmit).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '恢复原数据源' }));
    expect(screen.queryByRole('alert')).toBeNull();
    expect(nameInput().value).toBe('保留编辑草稿');
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    expect(view.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ name: '保留编辑草稿', management: expect.objectContaining({ sourceSpaceIds: ['foreign-a', 'foreign-b'] }) }));
});

it('allows replacing all inaccessible sources with an accessible source but disallows empty sources', async () => {
    const view = renderModal(restrictedSourceProps());
    fireEvent.click(screen.getByRole('button', { name: '移除数据源：无权限的数据源 1 / BUG' }));
    fireEvent.click(screen.getByRole('button', { name: '移除数据源：无权限的数据源 1 / BUG' }));
    expect((screen.getByRole('button', { name: '保存' }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByRole('combobox', { name: '数据源' }));
    fireEvent.click(await screen.findByRole('button', { name: 'BUG' }));
    expect(screen.queryByRole('alert')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    expect(view.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ management: expect.objectContaining({ sourceSpaceIds: ['owner'], sourceSpaceId: 'owner' }) }));
});

it('allows removing only an inaccessible source when every remaining source is accessible', () => {
    const props = restrictedSourceProps();
    const view = renderModal({ ...props, initialManagement: { ...props.initialManagement!, sourceSpaceIds: ['foreign-a', 'owner'] } });
    fireEvent.click(screen.getByRole('button', { name: '移除数据源：无权限的数据源 1 / BUG' }));
    expect(screen.queryByRole('alert')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    expect(view.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ management: expect.objectContaining({ sourceSpaceIds: ['owner'] }) }));
});

it('does not mistake pending source options for denied access', () => {
    const view = renderModal({ ...restrictedSourceProps(), sourceOptionsLoading: true });
    expect(screen.getByText('正在加载的数据源 1 / BUG')).toBeTruthy();
    expect(screen.queryByText(/无权限的数据源/)).toBeNull();
    expect((screen.getByRole('button', { name: '保存' }) as HTMLButtonElement).disabled).toBe(true);
    view.rerender({ sourceOptionsLoading: false, spaceOptions: [{ value: 'foreign-a', label: '空间甲' }, { value: 'foreign-b', label: '空间乙' }] });
    expect(screen.getByText('空间甲 / BUG')).toBeTruthy();
    expect(screen.getByText('空间乙 / BUG')).toBeTruthy();
    expect(screen.queryByRole('alert')).toBeNull();
});

it('distinguishes failed source loading and still permits saving unchanged sources', () => {
    const view = renderModal({ ...restrictedSourceProps(), sourceOptionsError: true });
    expect(screen.getByText('名称加载失败的数据源 1 / BUG')).toBeTruthy();
    expect(screen.queryByText(/无权限的数据源/)).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    expect(view.onSubmit).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole('button', { name: '移除数据源：名称加载失败的数据源 1 / BUG' }));
    expect(screen.getByRole('alert').textContent).toContain('数据源列表加载失败');
    expect((screen.getByRole('button', { name: '保存' }) as HTMLButtonElement).disabled).toBe(true);
});


it('creates a personal view in a space folder without inheriting its scope', () => {
    const view = renderModal({ managementMode: true, requiredSpaceId: 'space-a', initialName: '我的视图',
        initialManagement: { ...defaultViewSettings(), ownership: 'personal', folderId: 'space-folder' },
        folderOptions: [{ value: 'space-folder', label: '空间目录', scope: 'space' }, { value: 'other-folder', label: '另一目录', scope: 'space' }],
    });
    expect((screen.getByRole('combobox', { name: '视图归属' }) as HTMLSelectElement).value).toBe('personal');
    fireEvent.change(screen.getByRole('combobox', { name: '所属文件夹' }), { target: { value: 'other-folder' } });
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    expect(view.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ visibility: 'private', collaborators: [], nav: { pinned: true, scope: 'personal' }, management: expect.objectContaining({ ownership: 'personal', folderId: 'other-folder' }) }));
});

it('moving a shared view between differently scoped folders keeps its own members and visibility', () => {
    const members = [{ id: 'editor', type: 'user' as const, role: 'editor' as const }, { id: 'viewer', type: 'user' as const, role: 'viewer' as const }];
    const view = renderModal({ managementMode: true, editing: true, requiredSpaceId: 'space-a', initialName: '共享视图', initialVisibility: 'specified', initialCollaborators: members,
        initialManagement: { ...defaultViewSettings(), ownership: 'space', folderId: 'space-folder' },
        folderOptions: [{ value: 'space-folder', label: '空间目录', scope: 'space' }, { value: 'personal-folder', label: '个人目录', scope: 'personal' }],
    });
    fireEvent.change(screen.getByRole('combobox', { name: '所属文件夹' }), { target: { value: 'personal-folder' } });
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    expect(view.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ visibility: 'specified', collaborators: members.map(member => expect.objectContaining(member)), management: expect.objectContaining({ ownership: 'space', folderId: 'personal-folder' }) }));
});

it('switches a private view to space sharing without clearing its directory', () => {
    const view = renderModal({ managementMode: true, editing: true, requiredSpaceId: 'space-a', initialName: '发布视图', initialVisibility: 'private',
        initialManagement: { ...defaultViewSettings(), ownership: 'personal', folderId: 'folder' }, folderOptions: [{ value: 'folder', label: '空间目录', scope: 'space' }],
    });
    fireEvent.change(screen.getByRole('combobox', { name: '视图归属' }), { target: { value: 'space' } });
    expect((screen.getByRole('combobox', { name: '所属文件夹' }) as HTMLSelectElement).value).toBe('folder');
    expect((screen.getByRole('radio', { name: /公开/ }) as HTMLInputElement).checked).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    expect(view.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ visibility: 'space', management: expect.objectContaining({ ownership: 'space', folderId: 'folder' }) }));
});


it('saves explicit collaborators on a personal view without changing its ownership or directory', async () => {
    const view = renderModal({ managementMode: true, editing: true, requiredSpaceId: 'space-a', initialName: '个人协作视图', initialVisibility: 'private', collaboratorOptions: users,
        initialManagement: { ...defaultViewSettings(), ownership: 'personal', folderId: 'space-folder' }, folderOptions: [{ value: 'space-folder', label: '空间目录', scope: 'space' }],
    });
    expect(screen.getByText('协作者')).toBeTruthy();
    await userEvent.selectOptions(screen.getByRole('listbox'), 'editor');
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    expect(view.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ visibility: 'specified', collaborators: [expect.objectContaining({ id: 'editor', role: 'editor' })], management: expect.objectContaining({ ownership: 'personal', folderId: 'space-folder' }) }));
});


it.each(['space', 'personal'] as const)('selects a whole business without expanding it into a static member list (%s)', async (ownership) => {
    const view = renderModal({ managementMode: true, requiredSpaceId: 'space-a', initialName: '业务线共享视图', initialVisibility: 'specified', collaboratorOptions: users,
        initialManagement: { ...defaultViewSettings(), ownership, folderId: 'folder' }, folderOptions: [{ value: 'folder', label: '目录' }],
    });
    fireEvent.click(screen.getByRole('button', { name: '选择业务线或人员' }));
    fireEvent.click(screen.getByRole('tab', { name: '业务线' }));
    fireEvent.click(await screen.findByRole('button', { name: '展开业务线：平台' }));
    expect((screen.getByRole('button', { name: '创建' }) as HTMLButtonElement).disabled).toBe(ownership === 'space');
    fireEvent.click(screen.getByRole('checkbox', { name: '选择业务线：平台 / 研发' }));
    await waitFor(() => expect((screen.getByRole('button', { name: '创建' }) as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    expect(view.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ visibility: 'specified', collaborators: [], management: expect.objectContaining({ readBusinessIds: ['child'] }) }));
});


it('keeps mixed selections when switching between people and business tabs and filtering', async () => {
    const view = renderModal({ managementMode: true, requiredSpaceId: 'space-a', initialName: '混合范围', initialVisibility: 'specified', collaboratorOptions: users,
        initialManagement: { ...defaultViewSettings(), ownership: 'space', folderId: 'folder' }, folderOptions: [{ value: 'folder', label: '目录' }],
    });
    fireEvent.click(screen.getByRole('button', { name: '选择业务线或人员' }));
    expect(screen.getByRole('tab', { name: '人员' }).getAttribute('aria-selected')).toBe('true');
    fireEvent.click(screen.getByRole('checkbox', { name: '选择人员：成员乙' }));
    fireEvent.click(screen.getByRole('tab', { name: '业务线' }));
    fireEvent.click(await screen.findByRole('checkbox', { name: '选择业务线：平台' }));
    fireEvent.change(screen.getByLabelText('搜索可见范围'), { target: { value: '研发' } });
    expect(screen.getByRole('checkbox', { name: '选择业务线：平台 / 研发' })).toBeTruthy();
    expect(screen.queryByText(/整个业务线/)).toBeNull();
    fireEvent.change(screen.getByLabelText('搜索可见范围'), { target: { value: '' } });
    fireEvent.click(screen.getByRole('tab', { name: '人员' }));
    expect((screen.getByRole('checkbox', { name: '选择人员：成员乙' }) as HTMLInputElement).checked).toBe(true);
    fireEvent.keyDown(screen.getByLabelText('搜索可见范围'), { key: 'Escape' });
    expect(screen.queryByRole('tab', { name: '人员' })).toBeNull();
    expect(nameInput().value).toBe('混合范围');
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    expect(view.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ collaborators: [expect.objectContaining({ id: 'viewer', role: 'viewer' })], management: expect.objectContaining({ readBusinessIds: ['root'] }) }));
    fireEvent.click(screen.getByRole('button', { name: '清空已选范围' }));
    expect((screen.getByRole('button', { name: '创建' }) as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByText('请选择业务线或人员')).toBeTruthy();
});


it('opens collaborators above the field in a portal without changing the selected members', () => {
    renderModal({ managementMode: true, editing: true, initialName: '个人视图', initialVisibility: 'specified',
        initialManagement: { ...defaultViewSettings(), ownership: 'personal', folderId: 'folder' },
        initialCollaborators: [{ id: 'editor', name: '协作者甲', role: 'editor', type: 'user' }], collaboratorOptions: users,
    });
    const picker = screen.getByRole('listbox') as HTMLSelectElement;
    expect(picker.getAttribute('data-dropdown-position')).toBe('top-start');
    expect(picker.getAttribute('data-within-portal')).toBe('true');
    expect(picker.getAttribute('data-z-index')).toBe('1500');
    expect(Array.from(picker.selectedOptions, option => option.value)).toEqual(['editor']);
});


it('shows real person avatars, omits business avatars and fixes the scope panel above its trigger', async () => {
    const avatar = vi.spyOn(GateUI, 'Avatar').mockImplementation(({ src, children, name }: any) => <span role="img" aria-label={name} data-src={src} data-custom-placeholder={Boolean(children)}>{children}</span>);
    try {
        renderModal({ managementMode: true, requiredSpaceId: 'space-a', initialVisibility: 'specified',
            collaboratorOptions: [{ value: 'viewer', label: '成员乙', avatarUrl: 'https://example.com/viewer.png' }],
            initialManagement: { ...defaultViewSettings(), ownership: 'space' },
        });
        const trigger = screen.getByRole('button', { name: '选择业务线或人员' });
        fireEvent.click(trigger);
        const panel = screen.getByTestId('view-read-scope-panel');
        expect(panel.parentElement?.getAttribute('data-popover-position')).toBe('top-start');
        expect(panel.parentElement?.getAttribute('data-popover-flip')).toBe('false');
        expect(screen.getByRole('img', { name: '成员乙' }).getAttribute('data-src')).toBe('https://example.com/viewer.png');
        expect(screen.getByRole('img', { name: '成员乙' }).getAttribute('data-custom-placeholder')).toBe('false');
        fireEvent.click(screen.getByRole('tab', { name: '业务线' }));
        await screen.findByRole('checkbox', { name: '选择业务线：平台' });
        expect(screen.queryByRole('img', { name: '平台' })).toBeNull();
    } finally {
        avatar.mockRestore();
    }
});


it('opens above without scrolling the modal or reserving blank form space', () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const view = render(<QueryClientProvider client={client}><div className="mantine-Modal-body">
        <ViewReadScopeSelect people={users} memberIds={[]} businessIds={[]} loading={false} onChange={vi.fn()} />
    </div></QueryClientProvider>);
    const body = view.container.firstElementChild as HTMLElement;
    const trigger = screen.getByRole('button', { name: '选择业务线或人员' });
    vi.spyOn(body, 'getBoundingClientRect').mockImplementation(() => ({ top: 60, bottom: 600 } as DOMRect));
    const fieldRect = vi.spyOn(trigger, 'getBoundingClientRect').mockImplementation(() => ({ top: 468, bottom: 500 } as DOMRect));
    fireEvent.click(trigger);
    expect(body.scrollTop).toBe(0);
    expect(screen.getByTestId('view-read-scope-panel').style.maxHeight).toBe('380px');
    expect((body.firstElementChild as HTMLElement).style.paddingBottom).toBe('');
    fireEvent.keyDown(screen.getByLabelText('搜索可见范围'), { key: 'Escape' });
    expect(screen.queryByTestId('view-read-scope-panel')).toBeNull();
    fieldRect.mockImplementation(() => ({ top: 200, bottom: 232 } as DOMRect));
    fireEvent.click(trigger);
    expect(body.scrollTop).toBe(0);
    expect(screen.getByTestId('view-read-scope-panel').style.maxHeight).toBe('128px');
});


it('keeps scope interactions open but closes on outside pointerdown and clears the search', () => {
    renderModal({ managementMode: true, initialVisibility: 'specified', collaboratorOptions: users,
        initialManagement: { ...defaultViewSettings(), ownership: 'space' } });
    const trigger = screen.getByRole('button', { name: '选择业务线或人员' });
    fireEvent.click(trigger);
    fireEvent.change(screen.getByLabelText('搜索可见范围'), { target: { value: '成员乙' } });
    fireEvent.pointerDown(screen.getByLabelText('搜索可见范围'));
    expect(screen.getByTestId('view-read-scope-panel')).toBeTruthy();
    fireEvent.pointerDown(screen.getByRole('checkbox', { name: '选择人员：成员乙' }));
    expect(screen.getByTestId('view-read-scope-panel')).toBeTruthy();
    fireEvent.pointerDown(nameInput());
    expect(screen.queryByTestId('view-read-scope-panel')).toBeNull();
    expect(trigger.getAttribute('aria-expanded')).toBe('false');
    fireEvent.click(trigger);
    expect((screen.getByLabelText('搜索可见范围') as HTMLInputElement).value).toBe('');
    expect(screen.getByRole('checkbox', { name: '选择人员：协作者甲' })).toBeTruthy();
});

it('selects children through their parent, shows half selection, and allows childless roots', async () => {
    const view = renderModal({ managementMode: true, requiredSpaceId: 'space-a', initialName: '二级授权', initialVisibility: 'specified',
        initialManagement: { ...defaultViewSettings(), ownership: 'space', folderId: 'folder' }, folderOptions: [{ value: 'folder', label: '目录' }] });
    fireEvent.click(screen.getByRole('button', { name: '选择业务线或人员' }));
    fireEvent.click(screen.getByRole('tab', { name: '业务线' }));
    const root = await screen.findByRole('checkbox', { name: '选择业务线：平台' }) as HTMLInputElement;
    fireEvent.click(root);
    fireEvent.click(screen.getByRole('button', { name: '展开业务线：平台' }));
    const child = screen.getByRole('checkbox', { name: '选择业务线：平台 / 研发' }) as HTMLInputElement;
    const child2 = screen.getByRole('checkbox', { name: '选择业务线：平台 / 测试' }) as HTMLInputElement;
    expect(root.checked).toBe(true);
    expect(child.checked).toBe(true);
    expect(child2.checked).toBe(true);
    fireEvent.click(child);
    expect(root.checked).toBe(false);
    expect(root.getAttribute('aria-checked')).toBe('mixed');
    fireEvent.click(root);
    expect(root.checked).toBe(true);
    expect(root.getAttribute('aria-checked')).toBe('true');
    fireEvent.click(root);
    expect(child.checked).toBe(false);
    expect(child2.checked).toBe(false);
    fireEvent.click(screen.getByRole('checkbox', { name: '选择业务线：独立业务线' }));
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    expect(view.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ management: expect.objectContaining({ readBusinessIds: ['standalone'] }) }));
});

it('retains saved parent grants when editing and saving', async () => {
    const view = renderModal({ managementMode: true, requiredSpaceId: 'space-a', initialName: '历史一级授权', initialVisibility: 'specified',
        initialManagement: { ...defaultViewSettings(), ownership: 'space', folderId: 'folder', readBusinessIds: ['root'] }, folderOptions: [{ value: 'folder', label: '目录' }] });
    await waitFor(() => expect(screen.getByRole('button', { name: '选择业务线或人员' }).textContent).toContain('平台'));
    expect(screen.getByRole('button', { name: '移除 平台' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    expect(view.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ management: expect.objectContaining({ readBusinessIds: ['root'] }) }));
});

it('shows selected member avatars in the scope field and removes them when deselected', () => {
    const avatar = vi.spyOn(GateUI, 'Avatar').mockImplementation(({ src, children, name }: any) => <span role="img" aria-label={name} data-src={src} data-custom-placeholder={Boolean(children)}>{children}</span>);
    try {
        renderModal({ managementMode: true, initialVisibility: 'specified', collaboratorOptions: users,
            initialCollaborators: [{ id: 'viewer', type: 'user', role: 'viewer', name: '成员乙', avatarUrl: 'https://example.com/viewer.png' }],
            initialManagement: { ...defaultViewSettings(), ownership: 'space' } });
        const trigger = screen.getByRole('button', { name: '选择业务线或人员' });
        expect(trigger.querySelector('[role="img"]')?.getAttribute('data-src')).toBe('https://example.com/viewer.png');
        expect(trigger.querySelector('[role="img"]')?.getAttribute('data-custom-placeholder')).toBe('false');
        fireEvent.click(trigger);
        fireEvent.click(screen.getByRole('checkbox', { name: '选择人员：成员乙' }));
        expect(trigger.querySelector('[role="img"]')).toBeNull();
        fireEvent.click(screen.getByRole('checkbox', { name: '选择人员：成员乙' }));
        expect(trigger.querySelector('[role="img"]')?.getAttribute('data-src')).toBe('https://example.com/viewer.png');
        fireEvent.click(screen.getByRole('button', { name: '清空已选范围' }));
        expect(trigger.querySelector('[role="img"]')).toBeNull();
    } finally {
        avatar.mockRestore();
    }
});

it('removes one selected scope member without opening the picker or clearing business grants', async () => {
    renderModal({ managementMode: true, requiredSpaceId: 'space-a', initialVisibility: 'specified', collaboratorOptions: users,
        initialCollaborators: [{ id: 'viewer', type: 'user', role: 'viewer', name: '成员乙' }],
        initialManagement: { ...defaultViewSettings(), ownership: 'space', readBusinessIds: ['standalone'] } });
    const trigger = screen.getByRole('button', { name: '选择业务线或人员' });
    await waitFor(() => expect(trigger.textContent).toContain('独立业务线'));
    fireEvent.click(screen.getByRole('button', { name: '移除 成员乙' }));
    expect(trigger.textContent).not.toContain('成员乙');
    expect(trigger.textContent).toContain('独立业务线');
    expect(trigger.getAttribute('aria-expanded')).toBe('false');
    expect(screen.queryByTestId('view-read-scope-panel')).toBeNull();
});

it('renders business pills without avatars and removes only that business while retaining people and half selection', async () => {
    const view = renderModal({ managementMode: true, requiredSpaceId: 'space-a', initialName: '业务线标签', initialVisibility: 'specified', collaboratorOptions: users,
        initialCollaborators: [{ id: 'viewer', type: 'user', role: 'viewer', name: '成员乙' }],
        initialManagement: { ...defaultViewSettings(), ownership: 'space', folderId: 'folder', readBusinessIds: ['child', 'child-2'] }, folderOptions: [{ value: 'folder', label: '目录' }] });
    const trigger = screen.getByRole('button', { name: '选择业务线或人员' });
    const removeBusiness = await screen.findByRole('button', { name: '移除 平台 / 研发' });
    const personPill = screen.getByRole('button', { name: '移除 成员乙' }).parentElement;
    expect(removeBusiness.parentElement?.className).toBe(personPill?.className);
    expect(removeBusiness.parentElement?.getAttribute('title')).toBe('平台 / 研发');
    expect(removeBusiness.parentElement?.style.maxWidth).toBe('min(240px, 100%)');
    expect(removeBusiness.parentElement?.querySelector('.truncate')).toBeTruthy();
    expect(removeBusiness.parentElement?.querySelector('[role="img"]')).toBeNull();
    fireEvent.click(removeBusiness);
    expect(screen.queryByRole('button', { name: '移除 平台 / 研发' })).toBeNull();
    expect(screen.getByRole('button', { name: '移除 平台 / 测试' })).toBeTruthy();
    expect(screen.getByRole('button', { name: '移除 成员乙' })).toBeTruthy();
    expect(trigger.getAttribute('aria-expanded')).toBe('false');
    fireEvent.click(trigger);
    fireEvent.click(screen.getByRole('tab', { name: '业务线' }));
    expect(screen.getByRole('checkbox', { name: '选择业务线：平台' }).getAttribute('aria-checked')).toBe('mixed');
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    expect(view.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ collaborators: [expect.objectContaining({ id: 'viewer' })], management: expect.objectContaining({ readBusinessIds: ['child-2'] }) }));
});

it('keeps new children selected after the catalog refreshes a saved whole-parent grant', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const onChange = vi.fn();
    render(<QueryClientProvider client={client}><ViewReadScopeSelect spaceId="space-a" people={users}
        memberIds={[]} businessIds={['root']} loading={false} onChange={onChange} /></QueryClientProvider>);
    fireEvent.click(screen.getByRole('button', { name: '选择业务线或人员' }));
    fireEvent.click(screen.getByRole('tab', { name: '业务线' }));
    await screen.findByRole('checkbox', { name: '选择业务线：平台' });
    fireEvent.click(screen.getByRole('button', { name: '展开业务线：平台' }));
    await act(async () => {
        client.setQueriesData({}, (previous: any) => previous ? { ...previous, businesses: [...previous.businesses, { id: 'new-child', parentId: 'root', name: '新增业务线', memberIds: [] }] } : previous);
    });
    expect((await screen.findByRole('checkbox', { name: '选择业务线：平台 / 新增业务线' }) as HTMLInputElement).checked).toBe(true);
    expect(screen.getByRole('button', { name: '移除 平台' })).toBeTruthy();
    expect(onChange).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('checkbox', { name: '选择业务线：平台 / 新增业务线' }));
    expect(onChange).toHaveBeenCalledWith([], ['child', 'child-2']);
});


it('ordinary users can only create personal views and forged space selection is ignored', async () => {
    const result = renderModal({ managementMode: true, canCreateSpaceView: false, initialManagement: { ...defaultViewSettings(), ownership: 'personal' }, folderOptions: [{ value: 'space', label: '空间目录', scope: 'space' }, { value: 'personal', label: '个人目录', scope: 'personal' }] });
    const ownership = screen.getByRole('combobox', { name: '视图归属' });
    expect(screen.getByRole('option', { name: '空间视图' }).hasAttribute('disabled')).toBe(true);
    fireEvent.change(ownership, { target: { value: 'space' } });
    expect((ownership as HTMLSelectElement).value).toBe('personal');
    fireEvent.change(nameInput(), { target: { value: '个人视图' } });
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    expect(result.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ management: expect.objectContaining({ ownership: 'personal' }) }));
});

it('space view creation excludes personal folders and blocks a forged personal destination', () => {
    const result = renderModal({ managementMode: true, canCreateSpaceView: true, initialName: '空间视图', initialManagement: { ...defaultViewSettings(), ownership: 'space', folderId: 'personal' }, folderOptions: [{ value: 'space', label: '空间目录', scope: 'space' }, { value: 'personal', label: '个人目录', scope: 'personal' }] });
    expect(screen.getByRole('option', { name: '个人目录' }).hasAttribute('disabled')).toBe(true);
    const submit = screen.getByRole('button', { name: '创建' });
    expect(submit.hasAttribute('disabled')).toBe(true);
    fireEvent.click(submit);
    expect(result.onSubmit).not.toHaveBeenCalled();
    fireEvent.change(screen.getByRole('combobox', { name: '所属文件夹' }), { target: { value: 'space' } });
    fireEvent.click(submit);
    expect(result.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ management: expect.objectContaining({ ownership: 'space', folderId: 'space' }) }));
});


it('keeps existing space view information editable without a creation role', () => {
    const result = renderModal({ managementMode: true, editing: true, canCreateSpaceView: false, initialName: '历史空间视图', initialManagement: { ...defaultViewSettings(), ownership: 'space', folderId: 'legacy-personal' }, folderOptions: [{ value: 'legacy-personal', label: '原有目录', scope: 'personal' }] });
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    expect(result.onSubmit).toHaveBeenCalledWith(expect.objectContaining({ management: expect.objectContaining({ ownership: 'space', folderId: 'legacy-personal' }) }));
});
