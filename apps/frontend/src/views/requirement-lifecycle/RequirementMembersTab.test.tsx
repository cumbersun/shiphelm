import { fireEvent, render, screen, waitFor, act } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it, vi, beforeAll } from 'vitest';
import { RequirementMembersTab } from './BoardPageV5';
import { notifyRequirementDetailEditStart } from './requirementDetailEditSession';
import { buildArtifactProtectedRequirementParticipantRoleKeys } from './participantMembers';
import { getRequirementFlowCardRoleKeys } from './flowVisibility';
const api = vi.hoisted(() => ({ users: [{ id: 'one', username: '甲', userKey: 'one' }, { id: 'two', username: '乙', userKey: 'two' }], roles: [{ roleKey: 'PD', roleName: 'PD' }], schedule: vi.fn() }));
vi.mock('@/api/requirementApi', async original => ({ ...await original<typeof import('@/api/requirementApi')>(), useRequirementTemplateOptionsQuery: () => ({ data: { regularTemplateId: 'regular-template' } }), useUsersQuery: () => ({ data: { list: api.users } }), usePatchCardScheduleMutation: () => ({ mutateAsync: api.schedule }) }));
vi.mock('@gate/popover', async original => ({ ...await original<typeof import('@gate/popover')>() }));
vi.mock('@/api/rolesApi', () => ({ useRolesQuery: () => ({ data: api.roles }) }));
vi.mock('./RequirementDetailSidebarV5', () => ({ RequirementDetailSidebarV5: () => null, RequirementSecurityAcceptanceSidebarSection: () => null, RequirementWatcherSidebarSection: () => null, SidebarGroup: ({ children }: any) => <section>{children}</section> }));
vi.mock('@/ui/SidebarUserSelect', () => ({
    SidebarUserOptionRow: ({ label }: any) => <span>{label}</span>,
    SidebarUserSelect: (p: any) => <div role="listbox"><input aria-label="搜索成员" />{p.data.map((o: any) => <button key={o.value} onClick={() => { p.onChange(o.value); p.onDropdownClose(); }}>{o.label}</button>)}<button onClick={p.onDropdownClose}>外部关闭</button>{p.footerSection}</div>,
}));
beforeAll(() => { window.matchMedia = vi.fn().mockReturnValue({ matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }); });
function mount(save = vi.fn().mockResolvedValue({}), onParticipantSave?: (saving: Promise<boolean>) => void) {
    const req = { id: 'test', status: 'in_progress', cards: {}, enabledRoleKeys: ['PD'], members: [{ roleKey: 'PD', memberType: 'PARTICIPANT', users: [{ userId: 'one', username: '甲' }] }] };
    render(<MemoryRouter><QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><RequirementMembersTab req={req as any} patchReq={{ mutateAsync: save } as any} onParticipantSave={onParticipantSave} /></QueryClientProvider></MemoryRouter>);
    fireEvent.click(screen.getByRole('button', { name: '编辑PD参与人' }));
    fireEvent.click(screen.getByRole('button', { name: /乙/ }));
    return save;
}
describe('人员关闭保存', () => {
    it.each(['PD', 'UI'])('共享节点只保护产物所属的 %s 角色，其他角色可正常删除', async artifactRole => {
        const save = vi.fn().mockResolvedValue({});
        const req = {
            id: 'shared-design', status: 'in_progress', cards: {}, enabledRoleKeys: ['PD', 'UI'],
            members: [
                { roleKey: 'PD', memberType: 'PARTICIPANT', users: [{ userId: 'one', username: '甲' }] },
                { roleKey: 'UI', memberType: 'PARTICIPANT', users: [] },
            ],
        };
        const protectedRoles = buildArtifactProtectedRequirementParticipantRoleKeys({
            cards: [{ id: 'design', requirementNodeId: 'design', roleKey: 'PD', roles: [{ roleKey: 'PD' }, { roleKey: 'UI' }] }],
            workItems: [{ requirementNodeId: 'design', roleKey: artifactRole, finalArtifacts: [{ id: 'artifact-1' }] }],
            resolveRoleKeys: getRequirementFlowCardRoleKeys,
        });
        render(<MemoryRouter><QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
            <RequirementMembersTab req={req as any} patchReq={{ mutateAsync: save } as any} artifactProtectedRoleKeys={protectedRoles} />
        </QueryClientProvider></MemoryRouter>);
        fireEvent.click(screen.getByRole('button', { name: '删除 UI 角色' }));
        if (artifactRole === 'UI') {
            expect(screen.queryByText('确认删除角色')).toBeNull();
            expect(save).not.toHaveBeenCalled();
        } else {
            expect(await screen.findByText('确认删除角色')).toBeTruthy();
            fireEvent.click(screen.getByRole('button', { name: '继续删除' }));
            await waitFor(() => expect(save).toHaveBeenCalledTimes(1));
            expect(save.mock.calls[0][0].members).toEqual([{ roleKey: 'PD', users: ['one'] }]);
            expect(screen.queryByRole('button', { name: '删除 UI 角色' })).toBeNull();
        }
    });
    it.each([false, true])('详情删除保留确认及产物保护（protected=%s）', async protectedRole => {
        const save = vi.fn();
        const req = { id: 'test', status: 'in_progress', cards: {}, enabledRoleKeys: ['PD', 'QC'], members: [] };
        render(<MemoryRouter><QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
            <RequirementMembersTab req={req as any} patchReq={{ mutateAsync: save } as any}
                artifactProtectedRoleKeys={protectedRole ? ['QC'] : []} roleLinkedNodeCounts={{ QC: 2 }} />
        </QueryClientProvider></MemoryRouter>);
        const button = screen.getByRole('button', { name: '删除 QC 角色' });
        expect(button.querySelector('svg')?.getAttribute('width')).toBe('14');
        expect(screen.queryByRole('button', { name: '删除 PD 角色' })).toBeNull();
        fireEvent.click(button);
        expect(screen.queryByRole('listbox')).toBeNull();
        expect(save).not.toHaveBeenCalled();
        if (protectedRole) {
            expect(screen.queryByText('确认删除角色')).toBeNull();
        } else {
            expect(await screen.findByText('确认删除角色')).toBeTruthy();
            expect(screen.getByText(/移除 2 个关联流程节点/)).toBeTruthy();
            fireEvent.click(screen.getByRole('button', { name: '取消' }));
            expect(save).not.toHaveBeenCalled();
        }
    });
    it('服务端拒绝删除角色时保留原角色和成员', async () => {
        const save = vi.fn().mockRejectedValue(new Error('该任务已有终稿产出物'));
        const req = {
            id: 'shared-design', status: 'in_progress', cards: {}, enabledRoleKeys: ['PD', 'UI'],
            members: [
                { roleKey: 'PD', memberType: 'PARTICIPANT', users: [{ userId: 'one', username: '甲' }] },
                { roleKey: 'UI', memberType: 'PARTICIPANT', users: [] },
            ],
        };
        render(<MemoryRouter><QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
            <RequirementMembersTab req={req as any} patchReq={{ mutateAsync: save } as any} />
        </QueryClientProvider></MemoryRouter>);
        fireEvent.click(screen.getByRole('button', { name: '删除 UI 角色' }));
        fireEvent.click(await screen.findByRole('button', { name: '继续删除' }));
        await waitFor(() => expect(save).toHaveBeenCalledTimes(1));
        await waitFor(() => expect(screen.queryByText('确认删除角色')).toBeNull());
        expect(screen.getByRole('button', { name: '删除 UI 角色' })).toBeTruthy();
        expect(screen.getByRole('button', { name: '编辑PD参与人' }).textContent).toContain('甲');
    });
    it.each(['外部关闭', 'Escape', 'switch'])('%s提交人员草稿', async action => {
        const save = mount();
        expect(save).not.toHaveBeenCalled();
        expect(screen.queryByRole('button', { name: '保存' })).toBeNull();
        if (action === 'switch') act(() => notifyRequirementDetailEditStart());
        else if (action === 'Escape') fireEvent.keyDown(screen.getByLabelText('搜索成员'), { key: 'Escape' });
        else fireEvent.click(screen.getByRole('button', { name: action }));
        await waitFor(() => expect(screen.queryByRole('listbox')).toBeNull());
        expect(save).toHaveBeenCalledTimes(1);
        expect(JSON.stringify(save.mock.calls[0])).toContain('two');
    });
    it('保存成功更新完整角色，失败可重试且不会重新打开', async () => {
        const save = mount(vi.fn().mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({}));
        fireEvent.click(screen.getByRole('button', { name: '外部关闭' })); await screen.findByRole('alert');
        expect(screen.queryByRole('listbox')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '重试保存' }));
        await waitFor(() => expect(screen.queryByRole('listbox')).toBeNull());
        expect(save).toHaveBeenCalledTimes(2);
        expect(JSON.stringify(save.mock.calls[1])).toContain('two');
    });
});


it.each([true, false])('向协作群登记实际人员保存 Promise，结果为 %s', async success => {
    let finish!: () => void;
    const save = vi.fn(() => new Promise((resolve, reject) => {
        finish = () => success ? resolve({}) : reject(new Error('offline'));
    }));
    const track = vi.fn();
    mount(save, track);
    fireEvent.click(screen.getByRole('button', { name: '外部关闭' }));
    expect(track).toHaveBeenCalledTimes(1);
    expect(save).toHaveBeenCalledTimes(1);
    const waiting = track.mock.calls[0][0] as Promise<boolean>;
    let settled = false;
    void waiting.then(() => { settled = true; });
    await act(async () => {});
    expect(settled).toBe(false);
    await act(async () => finish());
    await expect(waiting).resolves.toBe(success);
});

it('人员慢请求立即收起，不显示保存中，保存完成不重新打开', async () => {
    let resolve!: (value: object) => void;
    const pending = new Promise<object>(done => { resolve = done; });
    const save = mount(vi.fn(() => pending));
    fireEvent.click(screen.getByRole('button', { name: '外部关闭' }));
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(screen.queryByText('保存中…')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '编辑PD参与人' }));
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(save).toHaveBeenCalledTimes(1);
    await act(async () => { resolve({}); await pending; });
    expect(screen.queryByRole('listbox')).toBeNull();
});

it.each([true, false])('常规需求 PMO 保护且历史空值允许编辑其他人员（已有PMO=%s）', async hasPmo => {
    const save = vi.fn().mockResolvedValue({});
    const req = { id: 'regular', templateId: 'regular-template', templateName: '新产品需求', status: 'in_progress', cards: {}, enabledRoleKeys: ['PD', 'PMO'], members: [
        { roleKey: 'PD', memberType: 'PARTICIPANT', users: [{ userId: 'one', username: '甲' }] },
        { roleKey: 'PMO', memberType: 'PARTICIPANT', users: hasPmo ? [{ userId: 'one', username: '甲' }] : [] },
    ] };
    render(<MemoryRouter><QueryClientProvider client={new QueryClient()}><RequirementMembersTab req={req as any} patchReq={{ mutateAsync: save } as any} /></QueryClientProvider></MemoryRouter>);
    expect(screen.queryByRole('button', { name: '删除 PMO 角色' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: hasPmo ? '编辑PMO参与人' : '编辑PD参与人' }));
    fireEvent.click(screen.getByRole('button', { name: hasPmo ? /甲/ : /乙/ }));
    fireEvent.click(screen.getByRole('button', { name: '外部关闭' }));
    if (hasPmo) {
        await act(async () => {});
        expect(save).not.toHaveBeenCalled();
    } else {
        await waitFor(() => expect(save).toHaveBeenCalledOnce());
    }
});
