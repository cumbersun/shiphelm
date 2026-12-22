import { showNotification } from '@gate/gate-ui';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { webcrypto } from 'node:crypto';
import { FeedbackCreateForm } from './FeedbackCreatePanel';
import { buildFormDraftKey, readFormDraft, writeFormDraft } from '@/utils/formDraft';

const m = vi.hoisted(() => ({ readHtml: vi.fn(), create: vi.fn(), upload: vi.fn(), created: vi.fn(), business: vi.fn(), businessOptions: vi.fn() }));
vi.mock('@/api/feedbackApi', () => ({ createFeedback: m.create }));
vi.mock('@/api/projectMaterialsApi', () => ({ uploadActivityAttachment: m.upload }));
vi.mock('@/api/spaceApi', () => ({ useSpacesQuery: () => ({ data: { list: [] }, isPending: false }) }));
vi.mock('@/api/parentBusinessApi', async (importOriginal) => ({ ...await importOriginal<typeof import('@/api/parentBusinessApi')>(), useBusinessTreeQuery: m.business, getSelectableBusinessTreeCascaderOptions: m.businessOptions }));
vi.mock('@/api/requirementApi', () => ({ useAllUsersQuery: () => ({ data: [{ id: 'acceptor', username: '补填人员' }], isPending: false }) }));
vi.mock('@/api/tagApi', () => ({ useVisibleTagsQuery: () => ({ data: [{ id: 'tag-1', name: '原需求标签' }], isPending: false }) }));
vi.mock('@/components/rich-text-editor', async () => {
    const { forwardRef, useImperativeHandle, useRef } = await import('react');
    return { RichTextEditor: forwardRef(({ value, onChange, disabled, onBlur }: { value: string; onChange: (value: string) => void; disabled: boolean; onBlur?: () => void }, ref) => {
        const latest = useRef(value); latest.current = value;
        useImperativeHandle(ref, () => ({ getHtmlAfterUploads: () => m.readHtml() ?? Promise.resolve(latest.current) }), []);
        return <textarea aria-label="创建反馈描述" value={value} disabled={disabled} onBlur={onBlur} onChange={(event) => onChange(event.target.value)} />;
    }) };
});
vi.mock('@/ui/RightDrawer', () => ({ RightDrawer: () => null }));

function mount(userId = 'user-1', spaceId = 'space-1') { return render(<FeedbackCreateForm spaceId={spaceId} currentUserId={userId} onClose={() => undefined} onCreated={m.created} />); }
function fill() {
    fireEvent.click(screen.getByRole('button', { name: '选择所属站点' }));
    fireEvent.click(screen.getByRole('button', { name: '主站CEX' }));
    fireEvent.click(screen.getByRole('button', { name: '收起所属站点选择' }));
    fireEvent.change(screen.getByLabelText('新反馈名称'), { target: { value: '用户反馈标题' } });
    fireEvent.change(screen.getByLabelText('创建反馈描述'), { target: { value: '<p>用户反馈描述</p>' } });
    fireEvent.click(screen.getByRole('button', { name: '选择主导业务线' }));
    fireEvent.click(within(document.querySelector<HTMLElement>('[data-cascader-panel]')!).getByRole('button', { name: '原需求业务线' }));
    fireEvent.click(screen.getByRole('button', { name: '选择主导业务模块' }));
    fireEvent.change(screen.getByLabelText('主导业务模块'), { target: { value: 'module-1' } });
    fireEvent.click(screen.getByRole('button', { name: '选择所属端' }));
    fireEvent.change(screen.getByLabelText('所属端'), { target: { value: 'FE' } });
    fireEvent.click(screen.getByRole('button', { name: '选择反馈单打标' }));
    fireEvent.change(screen.getByLabelText('反馈单打标'), { target: { value: '其他' } });
}
beforeEach(() => { Object.values(m).forEach((fn) => fn.mockReset()); vi.mocked(showNotification).mockClear(); m.business.mockReturnValue({ data: { list: [{ id: 'space-1', businesses: [{ id: 'business-1', modules: [{ id: 'module-1', businessId: 'business-1', name: '账户流水', status: 'ACTIVE' }] }] }] }, isPending: false }); m.businessOptions.mockReturnValue([{ value: 'business-1', label: '原需求业务线' }]); localStorage.clear(); sessionStorage.clear(); });
Object.defineProperty(globalThis.crypto, 'subtle', { configurable: true, value: webcrypto.subtle });

describe('feedback creation uses existing candidates and stable retries', () => {
    it.each(['issue', 'suggestion'] as const)('allows editing and submitting %s again while the form is still open after a server error', async (feedbackType) => {
        m.create.mockRejectedValueOnce(Object.assign(new Error('创建反馈失败，请重试'), { status: 500 }))
            .mockResolvedValueOnce({ operationId: 'retry', detail: { id: 'feedback-retry', spaceId: 'space-1' } });
        mount(); fill();
        if (feedbackType === 'suggestion') {
            fireEvent.click(screen.getByRole('button', { name: '选择反馈类型' }));
            fireEvent.change(screen.getByLabelText('反馈类型'), { target: { value: feedbackType } });
            fireEvent.click(screen.getByRole('button', { name: '选择反馈来源' }));
            fireEvent.change(screen.getByLabelText('反馈来源'), { target: { value: '客户' } });
        }
        fireEvent.click(screen.getByRole('button', { name: '创建反馈' }));
        await waitFor(() => expect(m.create).toHaveBeenCalledOnce());
        await waitFor(() => expect((screen.getByLabelText('新反馈名称') as HTMLInputElement).disabled).toBe(false));
        expect(showNotification).toHaveBeenCalledWith(expect.objectContaining({ message: '创建反馈失败，请重试' }));
        expect(screen.queryByText('上次创建结果尚未确认')).toBeNull();
        fireEvent.change(screen.getByLabelText('新反馈名称'), { target: { value: '修正后的标题' } });
        fireEvent.change(screen.getByLabelText('创建反馈描述'), { target: { value: '<p>修正后的内容</p>' } });
        expect((screen.getByLabelText('新反馈名称') as HTMLInputElement).value).toBe('修正后的标题');
        expect((screen.getByLabelText('创建反馈描述') as HTMLTextAreaElement).value).toBe('<p>修正后的内容</p>');
        fireEvent.click(screen.getByRole('button', { name: '创建反馈' }));
        await waitFor(() => expect(m.created).toHaveBeenCalledOnce());
        expect(m.create.mock.calls[1][0]).toMatchObject({ feedbackType, title: '修正后的标题', description: '<p>修正后的内容</p>' });
        expect(m.create.mock.calls[1][1]).not.toBe(m.create.mock.calls[0][1]);
    });
    it('limits both business pickers to the feedback space when the shared API returns all spaces', async () => {
        const api = await vi.importActual<typeof import('@/api/parentBusinessApi')>('@/api/parentBusinessApi');
        const tree = [
            { id: 'space-1', name: '当前空间', status: 'ACTIVE', businesses: [{ id: 'business-1', name: '本空间业务', status: 'ACTIVE' }] },
            { id: 'foreign-space', name: '其他空间', status: 'ACTIVE', businesses: [{ id: 'foreign-business', name: '其他业务', status: 'ACTIVE' }] },
        ];
        m.businessOptions.mockImplementation(api.getSelectableBusinessTreeCascaderOptions);
        m.business.mockReturnValue({ data: { list: tree }, isPending: false });
        for (const label of ['主导业务线', '协作业务线']) {
            const view = mount();
            fireEvent.click(screen.getByRole('button', { name: `选择${label}` }));
            const menu = within(document.querySelector<HTMLElement>('[data-cascader-panel]')!);
            expect(menu.getByRole('button', { name: '当前空间' })).toBeTruthy();
            expect(menu.queryByRole('button', { name: '其他空间' })).toBeNull();
            expect(menu.queryByRole('button', { name: '其他业务' })).toBeNull();
            view.unmount();
        }
    });
    it('defaults to an issue and accepts 300 characters while rejecting longer input', async () => {
        m.create.mockResolvedValue({ operationId: 'op', detail: { id: 'feedback-1', spaceId: 'space-1' } });
        mount(); fill();
        expect(screen.getByRole('button', { name: '选择反馈类型' }).textContent).toContain('问题单');
        const title = screen.getByLabelText('新反馈名称');
        expect(title.getAttribute('maxlength')).toBe('300');
        fireEvent.change(title, { target: { value: '名'.repeat(301) } });
        fireEvent.click(screen.getByRole('button', { name: '创建反馈' }));
        expect(m.create).not.toHaveBeenCalled();
        expect(showNotification).toHaveBeenCalledWith(expect.objectContaining({ position: 'top-center', message: '名称最多 300 字' }));
        fireEvent.change(title, { target: { value: '名'.repeat(300) } });
        fireEvent.click(screen.getByRole('button', { name: '创建反馈' }));
        await waitFor(() => expect(m.create).toHaveBeenCalledOnce());
        expect(m.create.mock.calls[0][0]).toMatchObject({ title: '名'.repeat(300), feedbackType: 'issue' });
    });
    it('uses the business tree for lead and multiple collaborators without selecting the lead as a collaborator', () => {
        m.businessOptions.mockReturnValue([{ value: 'root', label: '业务空间', nonSelectable: true, children: [{ value: 'business-1', label: '主业务', children: [{ value: 'child', label: '子业务' }] }, { value: 'business-2', label: '协作业务' }] }]);
        mount();
        fireEvent.click(screen.getByRole('button', { name: '选择主导业务线' }));
        const menu = () => within(document.querySelector<HTMLElement>('[data-cascader-panel]')!);
        expect(menu().queryByRole('button', { name: '子业务' })).toBeNull();
        fireEvent.click(menu().getByRole('button', { name: '业务空间' }));
        fireEvent.click(menu().getByRole('button', { name: '主业务' }));
        fireEvent.click(menu().getByRole('button', { name: '子业务' }));
        expect(screen.getByRole('button', { name: '选择主导业务线' }).textContent).toContain('业务空间 / 主业务 / 子业务');
        fireEvent.click(screen.getByRole('button', { name: '选择协作业务线' }));
        fireEvent.click(menu().getByRole('button', { name: '业务空间' }));
        fireEvent.click(menu().getByRole('button', { name: '协作业务' }));
        fireEvent.click(menu().getByRole('button', { name: '主业务' }));
        // 主导业务不可重复选为协作；验证点击结果，而非依赖旧 aria-disabled。
        fireEvent.click(menu().getByRole('button', { name: '子业务' }));
        expect(menu().getByRole('button', { name: '子业务' }).getAttribute('data-selected')).not.toBe('true');
        fireEvent.click(screen.getByRole('button', { name: '收起协作业务线选择' }));
        expect(screen.getByRole('button', { name: '选择协作业务线' }).textContent).toContain('业务空间 / 协作业务');
        expect(screen.getByRole('button', { name: '选择协作业务线' }).textContent).not.toContain('子业务');
        expect(screen.getByRole('button', { name: '选择主导业务线' }).textContent).toContain('业务空间 / 主业务 / 子业务');
    });
    it('clears new feedback values when closing and opening the form again', () => {
        const first = mount();
        expect(screen.queryByLabelText('所属站点')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '选择所属站点' }));
        fireEvent.click(screen.getByRole('button', { name: '分站' }));
        fireEvent.click(screen.getByRole('button', { name: '日本站' }));
        fireEvent.click(screen.getByRole('button', { name: '收起所属站点选择' }));
        expect(screen.getByRole('button', { name: '选择所属站点' }).textContent).toContain('日本站');
        fireEvent.click(screen.getByRole('button', { name: '编辑新反馈 时区' }));
        fireEvent.change(screen.getByLabelText('新反馈 时区'), { target: { value: 'UTC+8' } });
        fireEvent.blur(screen.getByLabelText('新反馈 时区'));
        fireEvent.click(screen.getByRole('button', { name: '选择所属端' }));
        fireEvent.change(screen.getByLabelText('所属端'), { target: { value: 'FE' } });
        fireEvent.keyDown(screen.getByRole('button', { name: '选择所属端' }), { key: 'Escape' });
        expect(screen.queryByLabelText('所属端')).toBeNull();
        expect(screen.getByRole('button', { name: '选择所属端' }).textContent).toContain('FE');
        fireEvent.click(screen.getByRole('button', { name: '选择反馈类型' }));
        fireEvent.change(screen.getByLabelText('反馈类型'), { target: { value: 'suggestion' } });
        fireEvent.click(screen.getByRole('button', { name: '选择反馈来源' }));
        fireEvent.change(screen.getByLabelText('反馈来源'), { target: { value: '客户' } });
        expect(screen.getByRole('button', { name: '选择反馈类型' }).textContent).toContain('建议单');
        first.unmount(); mount();
        expect(screen.getByRole('button', { name: '选择所属站点' }).textContent).not.toContain('日本站');
        expect(screen.getByRole('button', { name: '编辑新反馈 时区' }).textContent).not.toContain('UTC+8');
        expect(screen.getByRole('button', { name: '选择反馈类型' }).textContent).toContain('问题单');
        expect(screen.queryByRole('button', { name: '选择反馈来源' })).toBeNull();
        expect(localStorage.length).toBe(0);
        expect(m.create).not.toHaveBeenCalled();
    });
    it('includes a confirmed date and time when creating while retaining other user information', async () => {
        m.create.mockResolvedValue({ operationId: 'op', detail: { id: 'feedback-1', spaceId: 'space-1' } });
        mount(); fill();
        fireEvent.click(screen.getByRole('button', { name: '编辑新反馈 用户 UID' }));
        fireEvent.change(screen.getByLabelText('新反馈 用户 UID'), { target: { value: '123' } });
        fireEvent.blur(screen.getByLabelText('新反馈 用户 UID'));
        fireEvent.click(screen.getByRole('button', { name: '选择新反馈 日期时间' }));
        fireEvent.click(screen.getByRole('gridcell', { name: '16' }));
        fireEvent.click(screen.getAllByRole('option', { name: '10' })[0]);
        fireEvent.click(screen.getAllByRole('option', { name: '40' })[0]);
        fireEvent.click(screen.getAllByRole('option', { name: '50' })[1]);
        expect(m.create).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '确定' }));
        fireEvent.click(screen.getByRole('button', { name: '创建反馈' }));
        await waitFor(() => expect(m.create).toHaveBeenCalledOnce());
        expect(m.create.mock.calls[0][0].userInfo).toEqual({ uid: '123', occurredAt: expect.stringMatching(/^\d{4}-\d{2}-16 10:40:50$/) });
    });
    it('requires the core creation fields including required sites and resource-pool module', async () => {
        m.create.mockResolvedValue({ operationId: 'op', detail: { id: 'feedback-1', spaceId: 'space-1', feedbackType: 'issue' } });
        mount();
        fireEvent.click(screen.getByRole('button', { name: '创建反馈' }));
        expect(m.create).not.toHaveBeenCalled();
        expect(showNotification).toHaveBeenCalledWith(expect.objectContaining({ type: 'error', position: 'top-center', message: '请补充：名称、描述、所属站点、主导业务线、所属端、反馈单打标' }));
        fill(); fireEvent.click(screen.getByRole('button', { name: '创建反馈' }));
        await waitFor(() => expect(m.create).toHaveBeenCalledTimes(1));
        expect(m.create.mock.calls[0][0]).toEqual({ spaceId: 'space-1', feedbackType: 'issue', title: '用户反馈标题', description: '<p>用户反馈描述</p>', businessId: 'business-1', attributes: { site: ['主站CEX'], businessModule: '账户流水', businessModuleId: 'module-1', collaborationBusinessIds: [], clientTypes: ['FE'], tagIds: ['其他'] }, userInfo: {}, attachmentIds: [] });
        expect(m.business).toHaveBeenCalledWith('space-1', { enabled: true });
        await waitFor(() => expect(m.created).toHaveBeenCalledTimes(1));
    });
    it('opens blank after an uncertain submit but reuses the key if the same payload is reentered', async () => {
        m.create.mockRejectedValueOnce(new Error('网络中断')).mockResolvedValueOnce({ operationId: 'op', detail: { id: 'feedback-1', spaceId: 'space-1' } });
        const first = mount(); fill();
        fireEvent.click(screen.getByRole('button', { name: '选择反馈类型' }));
        fireEvent.change(screen.getByLabelText('反馈类型'), { target: { value: 'suggestion' } });
        fireEvent.click(screen.getByRole('button', { name: '选择反馈来源' }));
        fireEvent.change(screen.getByLabelText('反馈来源'), { target: { value: '客户' } });
        fireEvent.click(screen.getByRole('button', { name: '创建反馈' }));
        await waitFor(() => expect(showNotification).toHaveBeenCalledWith(expect.objectContaining({ message: '网络中断' })));
        const request = m.create.mock.calls[0];
        expect(request[0].feedbackType).toBe('suggestion');
        expect(screen.getByRole('button', { name: '创建反馈' }).hasAttribute('disabled')).toBe(false);
        const stored = sessionStorage.getItem('feedback-create-pending:user-1:space-1')!;
        expect(JSON.parse(stored)).toEqual({ key: request[1], fingerprint: expect.stringMatching(/^[a-f0-9]{64}$/) });
        first.unmount(); mount();
        expect((screen.getByLabelText('新反馈名称') as HTMLInputElement).value).toBe('');
        expect((screen.getByLabelText('创建反馈描述') as HTMLTextAreaElement).value).toBe('');
        fill();
        fireEvent.click(screen.getByRole('button', { name: '选择反馈类型' }));
        fireEvent.change(screen.getByLabelText('反馈类型'), { target: { value: 'suggestion' } });
        fireEvent.click(screen.getByRole('button', { name: '选择反馈来源' }));
        fireEvent.change(screen.getByLabelText('反馈来源'), { target: { value: '客户' } });
        fireEvent.click(screen.getByRole('button', { name: '创建反馈' }));
        await waitFor(() => expect(m.create).toHaveBeenCalledTimes(2));
        expect(m.create.mock.calls[1]).toEqual(request);
        await waitFor(() => expect(m.created).toHaveBeenCalledTimes(1));
        expect(sessionStorage.length).toBe(0);
        expect(readFormDraft(buildFormDraftKey('feedback-create', ['user-1', 'space-1']))).toBeNull();
    });
    it('discards a previously cached feedback draft without deleting other forms', () => {
        const key = buildFormDraftKey('feedback-create', ['user-1', 'space-1']);
        const other = buildFormDraftKey('bug-create', ['user-1', 'space-1']);
        const input = { spaceId: 'space-1', feedbackType: 'issue', title: '旧标题', description: '<p>旧描述</p>', businessId: 'business-1', attributes: { tagIds: [], clientTypes: [], collaborationBusinessIds: [] }, userInfo: {} };
        writeFormDraft(key, { input, files: [] });
        writeFormDraft(other, { title: '保留 Bug 草稿' });
        sessionStorage.setItem('feedback-create-pending:user-1:space-1', JSON.stringify({ key: 'old-attempt', input }));
        mount();
        expect((screen.getByLabelText('新反馈名称') as HTMLInputElement).value).toBe('');
        expect(readFormDraft(key)).toBeNull();
        expect(sessionStorage.length).toBe(0);
        expect(readFormDraft(other)).toEqual({ title: '保留 Bug 草稿' });
    });
    it('switches between main-site categories, then submits multiple branch sites and the selected business module', async () => {
        m.business.mockReturnValue({ data: { list: [{ id: 'space-1', businesses: [{ id: 'business-1', modules: [{ id: 'module-1', businessId: 'business-1', name: '账户流水', status: 'ACTIVE' }] }] }] }, isPending: false });
        m.create.mockResolvedValue({ operationId: 'op', detail: { id: 'feedback-1', spaceId: 'space-1', feedbackType: 'issue' } });
        mount(); fill();
        fireEvent.click(screen.getByRole('button', { name: '选择所属站点' }));
        fireEvent.click(screen.getByRole('button', { name: '主站DEX（Web3）' }));
        expect((screen.getByRole('checkbox', { name: '主站DEX（Web3）' }) as HTMLInputElement).checked).toBe(true);
        expect((screen.getByRole('checkbox', { name: '主站CEX' }) as HTMLInputElement).checked).toBe(false);
        fireEvent.click(screen.getByRole('button', { name: '分站' }));
        expect((screen.getByRole('checkbox', { name: '主站DEX（Web3）' }) as HTMLInputElement).checked).toBe(true);
        fireEvent.click(screen.getByRole('button', { name: '日本站' }));
        expect((screen.getByRole('checkbox', { name: '主站DEX（Web3）' }) as HTMLInputElement).checked).toBe(false);
        fireEvent.click(screen.getByRole('button', { name: '欧洲站' }));
        fireEvent.click(screen.getByRole('button', { name: '收起所属站点选择' }));
        fireEvent.click(screen.getByRole('button', { name: '选择主导业务模块' }));
        fireEvent.change(screen.getByLabelText('主导业务模块'), { target: { value: 'module-1' } });
        fireEvent.click(screen.getByRole('button', { name: '创建反馈' }));
        await waitFor(() => expect(m.create).toHaveBeenCalledOnce());
        expect(m.create.mock.calls[0][0].attributes).toMatchObject({ site: ['日本站', '欧洲站'], businessModule: '账户流水', businessModuleId: 'module-1' });
    });
    it('replaces a branch selection when a main site is picked from search', async () => {
        m.create.mockResolvedValue({ operationId: 'op', detail: { id: 'feedback-1', spaceId: 'space-1', feedbackType: 'issue' } });
        mount(); fill();
        fireEvent.click(screen.getByRole('button', { name: '选择所属站点' }));
        fireEvent.click(screen.getByRole('checkbox', { name: '全选分站' }));
        expect((screen.getByRole('checkbox', { name: '主站CEX' }) as HTMLInputElement).checked).toBe(false);
        expect((screen.getByRole('checkbox', { name: '日本站' }) as HTMLInputElement).checked).toBe(true);
        fireEvent.change(screen.getByPlaceholderText('搜索站点'), { target: { value: 'CEX' } });
        fireEvent.click(screen.getByRole('button', { name: '主站CEX' }));
        fireEvent.click(screen.getByRole('button', { name: '收起所属站点选择' }));
        fireEvent.click(screen.getByRole('button', { name: '创建反馈' }));
        await waitFor(() => expect(m.create).toHaveBeenCalledOnce());
        expect(m.create.mock.calls[0][0].attributes.site).toEqual(['主站CEX']);
    });
    it('clears a selected module when the leading business changes', () => {
        m.business.mockReturnValue({ data: { list: [{ id: 'space-1', businesses: [{ id: 'business-1', modules: [{ id: 'module-1', businessId: 'business-1', name: '账户流水', status: 'ACTIVE' }] }] }] }, isPending: false });
        m.businessOptions.mockReturnValue([{ value: 'business-1', label: '原需求业务线' }, { value: 'business-2', label: '新业务线' }]);
        mount(); fill();
        fireEvent.click(screen.getByRole('button', { name: '选择主导业务模块' }));
        fireEvent.change(screen.getByLabelText('主导业务模块'), { target: { value: 'module-1' } });
        expect(screen.getByRole('button', { name: '选择主导业务模块' }).textContent).toContain('账户流水');
        fireEvent.click(screen.getByRole('button', { name: '选择主导业务线' }));
        fireEvent.click(within(document.querySelector<HTMLElement>('[data-cascader-panel]')!).getByRole('button', { name: '新业务线' }));
        expect(screen.getByRole('button', { name: '选择主导业务模块' }).textContent).not.toContain('账户流水');
    });
    it('passes pre-uploaded storage object IDs to the atomic create endpoint', async () => {
        m.upload.mockResolvedValue({ storage_object_id: 'storage-1', file_name: '反馈.txt' });
        m.create.mockRejectedValue(new Error('网络中断'));
        const result = mount(); fill();
        const input = result.container.querySelector('input[type="file"]')!;
        fireEvent.change(input, { target: { files: [new File(['content'], '反馈.txt', { type: 'text/plain' })] } });
        await screen.findByText('反馈.txt');
        fireEvent.click(screen.getByRole('button', { name: '创建反馈' }));
        await waitFor(() => expect(m.create).toHaveBeenCalledTimes(1));
        expect(m.create.mock.calls[0][0].attachmentIds).toEqual(['storage-1']);
        expect(m.upload.mock.calls[0][1]).toEqual({ category: 'requirement-attachment' });
    });
});

it('creates only after pasted description images have uploaded using fresh editor HTML', async () => {
    let finish!: (html: string) => void;
    m.readHtml.mockReturnValue(new Promise<string>((resolve) => { finish = resolve; }));
    m.create.mockResolvedValue({ operationId: 'images', detail: { id: 'feedback-1', spaceId: 'space-1' } });
    mount();fill();fireEvent.change(screen.getByLabelText('创建反馈描述'), { target: { value: '<p><img src="blob:pending"></p>' } });
    fireEvent.click(screen.getByRole('button', { name: '创建反馈' }));expect(m.create).not.toHaveBeenCalled();
    const final = '<p><img src="https://images.example.test/created.png"></p>';
    await act(async () => { finish(final); });
    await waitFor(() => expect(m.create).toHaveBeenCalledOnce());expect(m.create.mock.calls[0][0].description).toBe(final);
});
it('keeps creation input editable after a pasted image upload fails', async () => {
    m.readHtml.mockRejectedValueOnce(new Error('图片上传失败，请重试或移除失败图片后保存'));
    mount();fill();fireEvent.click(screen.getByRole('button', { name: '创建反馈' }));
    await screen.findByText(/图片上传失败，请重试或移除失败图片后保存/);
    expect(m.create).not.toHaveBeenCalled();expect((screen.getByLabelText('创建反馈描述') as HTMLTextAreaElement).disabled).toBe(false);
});

it('does not warn about an uncertain creation while the initial request is still running', async () => {
    let finish!: (value: unknown) => void;
    m.create.mockImplementation(() => new Promise((resolve) => { finish = resolve; }));
    mount(); fill();
    fireEvent.click(screen.getByRole('button', { name: '创建反馈' }));
    await waitFor(() => expect(m.create).toHaveBeenCalledTimes(1));
    expect(screen.queryByText('上次创建结果尚未确认')).toBeNull();
    expect(screen.queryByRole('button', { name: '重试上次创建' })).toBeNull();
    finish({ operationId: 'op', detail: { id: 'feedback-1', spaceId: 'space-1' } });
    await waitFor(() => expect(m.created).toHaveBeenCalledTimes(1));
});

it('creates without an acceptor prompt or dialog when no default PD/QC exists', async () => {
    m.create.mockResolvedValue({ detail: { id: 'created', stage: 'pending_acceptance', participants: [] } });
    mount(); fill();
    fireEvent.click(screen.getByRole('button', { name: '创建反馈' }));
    await waitFor(() => expect(m.created).toHaveBeenCalledOnce());
    expect(m.create).toHaveBeenCalledOnce();
    expect(m.create.mock.calls[0][0].participants).toBeUndefined();
    expect(screen.queryByText('受理人为空，请填写PD/QC人员')).toBeNull();
    expect(screen.queryByLabelText('补填受理人')).toBeNull();
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(showNotification).not.toHaveBeenCalled();
});


it('requires a new suggestion source without preselecting and omits it for issue creation', async () => {
    mount(); fill();
    fireEvent.click(screen.getByRole('button', { name: '选择反馈类型' }));
    fireEvent.change(screen.getByLabelText('反馈类型'), { target: { value: 'suggestion' } });
    expect(screen.getByRole('button', { name: '选择反馈来源' }).textContent).toContain('选择反馈来源');
    fireEvent.click(screen.getByRole('button', { name: '创建反馈' }));
    expect(m.create).not.toHaveBeenCalled();
    expect(showNotification).toHaveBeenCalledWith(expect.objectContaining({ message: '请补充：反馈来源' }));
    fireEvent.click(screen.getByRole('button', { name: '选择反馈来源' }));
    fireEvent.change(screen.getByLabelText('反馈来源'), { target: { value: '咨询转建议' } });
    fireEvent.click(screen.getByRole('button', { name: '选择反馈类型' }));
    fireEvent.change(screen.getByLabelText('反馈类型'), { target: { value: 'issue' } });
    m.create.mockResolvedValue({ operationId: 'created', detail: { id: 'id', spaceId: 'space-1' } });
    fireEvent.click(screen.getByRole('button', { name: '创建反馈' }));
    await waitFor(() => expect(m.create).toHaveBeenCalledOnce());
    expect(JSON.parse(JSON.stringify(m.create.mock.calls[0][0]))).not.toHaveProperty('feedbackSource');
});
