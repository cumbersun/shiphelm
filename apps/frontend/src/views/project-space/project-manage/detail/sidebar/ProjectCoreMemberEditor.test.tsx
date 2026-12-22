import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { ProjectCoreMemberEditor } from './ProjectCoreMemberEditor';

const api = vi.hoisted(() => ({ save: vi.fn(), notify: vi.fn(), members: [{ roleKey: 'PMO', memberType: 'OWNER', users: [{ userId: 'one', username: '人员一' }] }] }));
vi.mock('@/api/requirementApi', () => ({
    useProjectMembersQuery: () => ({ data: { members: api.members } }),
    usePatchProjectMemberMutation: () => ({ mutateAsync: api.save, isPending: false }),
}));
vi.mock('../hooks/useProjectUserOptions', () => ({ useProjectUserOptions: () => ({ options: [{value:'one',label:'人员一'},{value:'two',label:'人员二'}], clearKeyword: vi.fn(), setKeyword: vi.fn() }) }));
vi.mock('@/ui/useUserPickerOrder', () => ({ useUserPickerOrder: () => ({ orderOptions: (options:unknown) => options, rememberPicks: vi.fn() }), pickAddedUserIds: () => [] }));
vi.mock('@gate/gate-ui', () => ({ Avatar: ({name}:any) => <span>{name}</span>, showNotification: api.notify }));
vi.mock('@/ui', () => {
    const Picker = ({ onChange, onDropdownClose, single }:any) => <div role="listbox">
        <button onClick={() => onChange(single ? 'two' : ['two'])}>选择人员二</button>
        <button onClick={() => onChange(single ? null : [])}>清空</button>
        <button onClick={onDropdownClose}>关闭人员菜单</button>
    </div>;
    return { InlineLoading: () => null, SidebarUserSelect: (p:any) => <Picker {...p} single />, SidebarUserMultiSelect: Picker, SidebarUserOptionCheck: () => null, SidebarUserOptionRow: () => null };
});

describe('项目核心成员属性保存边界', () => {
    it('Nexus 报错后服务端已保存时显示最新成员并清除重试提示', async () => {
        api.save.mockReset().mockRejectedValue(new Error('Nexus error'));
        const { rerender } = render(<ProjectCoreMemberEditor projectId="project" variant="participants" />);
        fireEvent.click(screen.getByRole('button', { name: '编辑PDO' }));
        fireEvent.click(screen.getByRole('button', { name: '选择人员二' }));
        fireEvent.click(screen.getByRole('button', { name: '关闭人员菜单' }));
        expect(await screen.findByRole('alert')).toBeTruthy();
        api.members = [...api.members, { roleKey: 'PDO', memberType: 'OWNER', users: [{ userId: 'two', username: '人员二' }] }];
        rerender(<ProjectCoreMemberEditor projectId="project" variant="participants" />);
        await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
        expect(screen.getByRole('button', { name: '编辑PDO' }).textContent).toContain('人员二');
        api.members = api.members.slice(0, 1);
    });
    it('项目负责人复用四个 OWNER 角色和右侧的保存规则', async () => {
        api.save.mockReset().mockResolvedValue(undefined);
        render(<ProjectCoreMemberEditor projectId="project" variant="participants" />);
        for (const role of ['PMO', 'PDO', 'TO', 'QCO']) expect(screen.getByRole('button', { name: `编辑${role}` })).toBeTruthy();
        expect(screen.getByRole('button', { name: '编辑PMO' }).textContent).toContain('人员一');
        fireEvent.click(screen.getByRole('button', { name: '编辑PDO' }));
        fireEvent.click(screen.getByRole('button', { name: '选择人员二' }));
        expect(api.save).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '关闭人员菜单' }));
        await waitFor(() => expect(api.save).toHaveBeenCalledWith({ roleKey: 'PDO', memberType: 'OWNER', users: ['two'], action: 'replace' }));
    });
    it('菜单关闭恢复焦点时不弹出预览遮挡相邻字段', async () => {
        render(<ProjectCoreMemberEditor projectId="project" />);
        fireEvent.click(screen.getByRole('button', {name:'编辑PMO'}));
        fireEvent.click(screen.getByRole('button', {name:'关闭人员菜单'}));
        await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', {name:'编辑PMO'})));
        expect(screen.queryByRole('dialog', {name:/已选人员/})).toBeNull();
        fireEvent.click(screen.getByRole('button', {name:'编辑PDO'}));
        expect(screen.getByRole('listbox')).toBeTruthy();
    });
    it('关闭菜单立即回到展示态，失败保留成员并使用原接口重试', async () => {
        let reject!: (error:Error) => void;
        api.save.mockReset().mockImplementationOnce(() => new Promise((_,fail) => { reject = fail; })).mockResolvedValueOnce(undefined);
        const track = vi.fn();
        render(<ProjectCoreMemberEditor projectId="project" onSave={track} />);
        fireEvent.click(screen.getByRole('button', {name:'编辑PDO'}));
        fireEvent.click(screen.getByRole('button', {name:'选择人员二'}));
        expect(api.save).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', {name:'关闭人员菜单'}));
        expect(screen.queryByRole('listbox')).toBeNull();
        expect(api.save).toHaveBeenCalledExactlyOnceWith({roleKey:'PDO',memberType:'OWNER',users:['two'],action:'replace'});
        expect(track).toHaveBeenCalledOnce();
        await act(async () => reject(new Error('offline')));
        expect(await screen.findByRole('alert')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', {name:'重试保存'}));
        await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
        expect(api.save).toHaveBeenNthCalledWith(2, {roleKey:'PDO',memberType:'OWNER',users:['two'],action:'replace'});
    });
    it('未修改关闭不写入；PMO 不允许清空；只读不提供编辑', () => {
        api.save.mockReset(); api.notify.mockReset();
        const {rerender} = render(<ProjectCoreMemberEditor projectId="project" />);
        fireEvent.click(screen.getByRole('button', {name:'编辑PDO'}));
        fireEvent.click(screen.getByRole('button', {name:'关闭人员菜单'}));
        expect(api.save).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', {name:'编辑PMO'}));
        fireEvent.click(screen.getByRole('button', {name:'清空'}));
        fireEvent.click(screen.getByRole('button', {name:'关闭人员菜单'}));
        expect(api.save).not.toHaveBeenCalled();
        expect(api.notify).toHaveBeenCalledWith(expect.objectContaining({message:'PMO 至少保留 1 位成员'}));
        rerender(<ProjectCoreMemberEditor projectId="project" readOnly />);
        expect(screen.queryByRole('button', {name:/编辑PDO/})).toBeNull();
    });
});
