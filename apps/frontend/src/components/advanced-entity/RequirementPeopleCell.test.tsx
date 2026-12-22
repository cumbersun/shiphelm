import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { ThemeProvider } from '@gate/gate-ui';
import { render as testingRender } from '@testing-library/react';
import type { ReactNode } from 'react';
import { ListPeopleCell, ListPersonCell } from './ListPeopleCell';
import { readListPeople } from './listPeopleValues';
import { RequirementPeopleCell } from './RequirementPeopleCell';
import { RequirementDetailV5Layout, RequirementPropertiesToggle } from '@/views/requirement-lifecycle/RequirementDetailV5Layout';
import { RequirementRoleFocusTarget } from './RequirementRoleFocusTarget';

vi.mock('@gate/gate-ui', async (importOriginal) => ({ ...await importOriginal<object>() }));
const render = (ui: ReactNode) => testingRender(ui, { wrapper: ThemeProvider });
beforeEach(() => vi.stubGlobal('matchMedia', (media: string) => ({ matches: false, media, addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn() })));
afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });
const members = ['Alice-Long-Department-Name', 'Bob', 'Carol'].map((name, index) => ({ id: String(index), name }));

it('other entity lists keep host navigation without claiming requirement role focus', async () => {
    const user = userEvent.setup(); const openDetail = vi.fn();
    render(<div onClick={openDetail}><RequirementPeopleCell items={members} roleKey="经办人" detailLabel="查看 BUG 详情" /></div>);
    await user.click(screen.getByRole('button', { name: /查看 BUG 详情：/ }));
    expect(openDetail).toHaveBeenCalledTimes(1);
    openDetail.mockClear();
    await user.click(screen.getByRole('button', { name: '查看全部 经办人 成员，共 3 人' }));
    expect(screen.getAllByRole('listitem')).toHaveLength(3);
    expect(openDetail).not.toHaveBeenCalled();
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).toBeNull();
});

it('name enters detail with its role; +N only opens the complete read-only list with keyboard and Escape', async () => {
    const user = userEvent.setup(); const openDetail = vi.fn(); const parentEsc = vi.fn();
    render(<div onClick={event => openDetail((event.target as Element).closest('[data-requirement-person-role]')?.getAttribute('data-requirement-person-role'))} onKeyDown={event => { if (event.key === 'Escape') parentEsc(); }}>
        <RequirementPeopleCell items={members} roleKey="PD" />
    </div>);
    const name = screen.getByRole('button', { name: /查看需求详情并定位 PD/ });
    await user.tab(); expect(document.activeElement).toBe(name);
    await user.keyboard('{Enter}'); expect(openDetail).toHaveBeenLastCalledWith('PD');
    openDetail.mockClear();
    const more = screen.getByRole('button', { name: '查看全部 PD 成员，共 3 人' });
    expect(more.textContent).toBe('+2');
    await user.tab(); await user.keyboard(' ');
    expect(screen.getAllByRole('listitem').map(item => item.querySelector('span:last-child')?.textContent)).toEqual(members.map(item => item.name));
    expect(screen.queryByRole('checkbox')).toBeNull();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(document.activeElement).toBe(more);
    expect(parentEsc).not.toHaveBeenCalled(); expect(openDetail).not.toHaveBeenCalled();
    await user.click(more); await user.click(screen.getByRole('button', { name: '关闭成员名单' }));
    expect(openDetail).not.toHaveBeenCalled();
});

it('handles zero, one, two and duplicate identities without hiding distinct same-name users', () => {
    const { rerender } = render(<RequirementPeopleCell items={[]} roleKey="PM" />);
    const empty = screen.getByRole('button', { name: /PMO：未分配/ });
    expect(empty.textContent).toBe('');
    expect(empty.querySelector('svg[aria-hidden]')?.getAttribute('width')).toBe('16');
    rerender(<RequirementPeopleCell items={members.slice(0, 1)} roleKey="DEV" />);
    expect(screen.queryByText(/^\+/)).toBeNull();
    rerender(<RequirementPeopleCell items={[members[0], members[0], { id: 'other', name: members[0].name }]} roleKey="QC" />);
    expect(screen.getByRole('button', { name: '查看全部 QC 成员，共 2 人' }).textContent).toBe('+1');
});

it('long names can be viewed on keyboard focus and dismissed without navigating', async () => {
    vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockReturnValue(500);
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(90);
    const user = userEvent.setup();
    render(<RequirementPeopleCell items={members.slice(0, 1)} roleKey="PD" />);
    await user.tab();
    expect((await screen.findByRole('tooltip')).textContent).toBe(members[0].name);
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
});

it('list navigation waits for role rows and focuses the role without editing', async () => {
    const scroll = vi.fn(); Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', { configurable: true, value: scroll });
    const edit = vi.fn();
    const { rerender } = render(<RequirementRoleFocusTarget roleKey="PM" requirementId="r"><div /></RequirementRoleFocusTarget>);
    rerender(<RequirementRoleFocusTarget roleKey="PM" requirementId="r"><div data-participant-role="PMO"><button onClick={edit}>编辑</button></div></RequirementRoleFocusTarget>);
    await waitFor(() => expect(document.activeElement?.getAttribute('data-participant-role')).toBe('PMO'));
    expect(scroll).toHaveBeenCalled(); expect(edit).not.toHaveBeenCalled();
    rerender(<RequirementRoleFocusTarget requirementId="r"><div data-participant-role="PMO"><button onClick={edit}>编辑</button></div></RequirementRoleFocusTarget>);
    expect(document.querySelector('[data-list-role-highlight]')).toBeNull();
});


it('reveals collapsed properties only for explicit list role navigation and keeps Escape layered', async () => {
    Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', { configurable: true, value: vi.fn() });
    const user = userEvent.setup(); const outerEscape = vi.fn();
    render(<div onKeyDown={outerEscape}><RequirementDetailV5Layout        header={<RequirementPropertiesToggle />} flow={<p>需求内容</p>}
        sidebar={<RequirementRoleFocusTarget roleKey="QC" requirementId="r"><div data-participant-role="QC">QC 人员</div></RequirementRoleFocusTarget>}
 /></div>);
    await waitFor(() => expect(document.activeElement?.getAttribute('data-participant-role')).toBe('QC'));
    expect(screen.getByRole('button', { name: '隐藏属性' }).getAttribute('aria-expanded')).toBe('true');
    await user.keyboard('{Escape}');
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '显示属性' }));
    expect(outerEscape).not.toHaveBeenCalled();
});

it('maps UI identities, creator profile and literal proposer text through the list query and columns', async () => {
    const { createRequirementManagementQueryAdapter } = await import('@/views/project-space/requirementManagementQueryAdapter');
    const { createRequirementManagementConfig } = await import('@/views/project-space/requirementManagementConfig');
    const columns = [
        { key: 'ui', label: 'UI', jsonPath: '$.members[roleKey=UI].users[*].userId', dictKey: 'ui' },
        { key: 'actual_proposer', label: '实际提出人', jsonPath: '$.actualProposer' },
        { key: 'requirement_creator', label: '创建人', jsonPath: '$.creatorId', dictKey: 'requirement_creator' },
    ];
    const search = vi.fn(async () => ({ entity: 'requirement', items: [{ id: 'r', creatorId: 'creator', creatorName: '创建人完整姓名', creatorAvatarUrl: 'https://example.com/avatar.png', actualProposer: '张三、李四 / 外部提出人', members: [{ roleKey: 'UI', users: [
        { userId: 'u1', username: '同名', avatarUrl: 'https://example.com/u1.png' }, { userId: 'u1', username: '同名' }, { userId: 'u2', username: '同名' },
    ] }] }], dicts: {}, pagination: { page: 1, pageSize: 20, total: 1, hasMore: false } }));
    const query = createRequirementManagementQueryAdapter([], { search }, columns);
    const result = await query({ page: 1, pageSize: 20, config: {} });
    expect(result.list[0].queryPeopleValues?.ui.map(person => person.id)).toEqual(['u1', 'u2']);
    expect(result.list[0].queryPeopleValues?.actual_proposer).toEqual([{ id: 'actual-proposer-text', name: '张三、李四 / 外部提出人' }]);
    expect(result.list[0].queryPeopleValues?.requirement_creator[0]).toEqual({ id: 'creator', name: '创建人完整姓名', avatarUrl: 'https://example.com/avatar.png' });
    const config = createRequirementManagementConfig({ fields: [], collaboratorOptions: [], loadFieldOptions: async () => [],
        schema: { entity: 'requirement', fieldGroups: [{ dataType: 'user', displayName: '人员', fields: columns.map(column => ({ key: column.key, label: column.label, dataType: 'user', capability: { columnable: true }, columnDisplay: column })) }] },
    });
    render(<>{config.columns.map(column => <div key={column.key}>{column.render?.(result.list[0])}</div>)}</>);
    expect(screen.getByRole('button', { name: '查看全部 UI 成员，共 2 人' }).textContent).toBe('+1');
    expect(screen.getByRole('button', { name: '查看需求详情并定位 实际提出人：张三、李四 / 外部提出人' }).getAttribute('data-requirement-person-role')).toBe('actual_proposer');
    expect(screen.getByRole('button', { name: '查看需求详情并定位 创建人：创建人完整姓名' })).toBeTruthy();
    expect(search).toHaveBeenCalledTimes(1);
});

it('uses dictionary names but never exposes missing UI/creator IDs, or invents proposer accounts', async () => {
    const { createRequirementManagementQueryAdapter } = await import('@/views/project-space/requirementManagementQueryAdapter');
    const query = createRequirementManagementQueryAdapter([], { search: async () => ({ entity: 'requirement', items: [
        { id: 'r', creatorId: 'private-id', members: [{ roleKey: 'UI', users: [{ userId: 'missing' }, { userId: 'known' }] }] },
        { id: 'empty' },
    ], dicts: { ui: { known: '字典姓名' } }, pagination: { page: 1, pageSize: 20, total: 2, hasMore: false } }) });
    const result = await query({ page: 1, pageSize: 20, config: {} });
    expect(result.list[0].queryPeopleValues?.ui.map(person => person.name)).toEqual(['成员名称未能加载', '字典姓名']);
    expect(result.list[0].queryPeopleValues?.requirement_creator[0].name).toBe('创建人名称未能加载');
    expect(result.list[1].queryPeopleValues).toEqual({ ui: [], actual_proposer: [], requirement_creator: [] });
});

it('locates source attributes without editing, and handles UI roles not configured in detail', async () => {
    const scroll = vi.fn(); Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', { configurable: true, value: scroll });
    const { rerender } = render(<RequirementRoleFocusTarget roleKey="actual_proposer" requirementId="r"><div data-requirement-person-field="actual_proposer">实际提出人</div></RequirementRoleFocusTarget>);
    await waitFor(() => expect(document.activeElement?.getAttribute('data-requirement-person-field')).toBe('actual_proposer'));
    rerender(<RequirementRoleFocusTarget roleKey="UI" requirementId="r"><div data-requirement-participants data-participants-ready="false">参与人员</div></RequirementRoleFocusTarget>);
    expect(document.querySelector('[data-list-role-highlight]')).toBeNull();
    rerender(<RequirementRoleFocusTarget roleKey="UI" requirementId="r"><div data-requirement-participants data-participants-ready="true">参与人员</div></RequirementRoleFocusTarget>);
    await waitFor(() => expect(document.activeElement?.hasAttribute('data-requirement-participants')).toBe(true));
});

it('two or more people open on hover without stealing focus; the pointer can enter the list', async () => {
    const user = userEvent.setup(); const navigate = vi.fn();
    const { rerender } = render(<div onClick={navigate}><RequirementPeopleCell items={members.slice(0, 1)} roleKey="UI" /></div>);
    const name = screen.getByRole('button', { name: /查看需求详情并定位 UI/ });
    await user.hover(name);
    await new Promise(resolve => setTimeout(resolve, 220));
    expect(screen.queryByRole('dialog')).toBeNull();
    await user.unhover(name);
    rerender(<div onClick={navigate}><RequirementPeopleCell items={members.slice(0, 2)} roleKey="UI" /></div>);
    await user.tab(); const previousFocus = document.activeElement;
    await user.hover(name);
    const popup = await screen.findByRole('dialog');
    expect(document.activeElement).toBe(previousFocus);
    await user.hover(popup);
    await new Promise(resolve => setTimeout(resolve, 200));
    expect(screen.getAllByRole('listitem')).toHaveLength(2);
    await user.unhover(popup);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(document.activeElement).toBe(previousFocus);
    expect(navigate).not.toHaveBeenCalled();
    await user.hover(name); await screen.findByRole('dialog');
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(document.activeElement).toBe(previousFocus);
});

it('count clicks pin a hover preview and name clicks still navigate', async () => {
    const user = userEvent.setup(); const navigate = vi.fn();
    render(<div onClick={navigate}><RequirementPeopleCell items={members} roleKey="PD" /></div>);
    const name = screen.getByRole('button', { name: /查看需求详情并定位 PD/ });
    await user.hover(name); await screen.findByRole('dialog');
    await user.click(screen.getByRole('button', { name: '查看全部 PD 成员，共 3 人' }));
    await user.unhover(name);
    await new Promise(resolve => setTimeout(resolve, 200));
    expect(screen.getByRole('dialog')).toBeTruthy();
    expect(navigate).not.toHaveBeenCalled();
    await user.keyboard('{Escape}');
    await user.hover(name); await screen.findByRole('dialog');
    await user.click(name);
    expect(navigate).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
});

it('read-only creator names do not add an edit button and preserve the existing row click', async () => {
    const user = userEvent.setup(); const openDetail = vi.fn();
    render(<div onClick={openDetail}><ListPersonCell name="Alice" /></div>);
    expect(screen.queryByRole('button')).toBeNull();
    await user.click(screen.getByText('Alice'));
    expect(openDetail).toHaveBeenCalledTimes(1);
});

it('read-only multiple people still expose the full member list and restore focus on Escape', async () => {
    const user = userEvent.setup(); const openDetail = vi.fn();
    render(<div onClick={openDetail}><ListPeopleCell items={members} roleKey="成员" /></div>);
    const more = screen.getByRole('button', { name: '查看全部 成员 成员，共 3 人' });
    await user.click(more);
    expect(screen.getAllByRole('listitem')).toHaveLength(3);
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(document.activeElement).toBe(more);
    expect(openDetail).not.toHaveBeenCalled();
});

it('maps schema identities without splitting names and uses metadata only for the matching person', () => {
    const column = { key: 'created_by', label: '创建人', jsonPath: '$.createdById', dictKey: 'created_by' };
    expect(readListPeople({ createdById: 'u1', creator: { userId: 'u2', username: 'Wrong', avatarUrl: 'wrong.png' } }, column, { created_by: { u1: 'Alice、Team' } })).toEqual([{ id: 'u1', name: 'Alice、Team', avatarUrl: undefined }]);
    expect(readListPeople({ createdById: 'u1', createdByName: 'Alice', createdByAvatarUrl: 'a.png' }, column)).toEqual([{ id: 'u1', name: 'Alice', avatarUrl: 'a.png' }]);
    expect(readListPeople({}, column)).toEqual([]);
    expect(readListPeople({ createdById: 'missing' }, column)[0].name).toBe('未知用户');
});

it('keeps multiple assignee IDs separate, deduplicates IDs and uses their own avatars', () => {
    const column = { key: 'assignee_user', label: '经办人', jsonPath: '$.assigneeUserIds[*]', dictKey: 'assignee_user' };
    expect(readListPeople({ assigneeUserIds: ['u1', 'u2', 'u1'], assignees: [{ userId: 'u2', userName: 'Bob', avatarUrl: 'b.png' }] }, column, { assignee_user: { u1: 'Alice、Team' } })).toEqual([
        { id: 'u1', name: 'Alice、Team', avatarUrl: undefined }, { id: 'u2', name: 'Bob', avatarUrl: 'b.png' },
    ]);
});
