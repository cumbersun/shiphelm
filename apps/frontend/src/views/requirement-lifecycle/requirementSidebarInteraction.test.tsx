import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { readFileSync } from 'node:fs';
import { describe, expect, it, vi } from 'vitest';
import { ActualProposerField } from './ActualProposerField';
import { SidebarFieldEditor, SidebarFieldTrigger } from './requirementDetailSidebarRowLayout';
import { notifyRequirementDetailEditStart } from './requirementDetailEditSession';
import { IterationEditableField, PrioritySidebarField } from '../requirement-create/CreateRequirementSidebar';
import { RequirementDetailSidebarV5, RequirementSecurityAcceptanceSidebarSection } from './RequirementDetailSidebarV5';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router-dom';
import type { Requirement } from '@/types/requirementWorkflow';

vi.mock('@/ui', () => ({ PopupMenu: () => null }));
vi.mock('@/api/requirementApi', () => ({
    useProjectsQuery: () => ({ data: { list: [] } }),
    useUsersQuery: () => ({ data: { list: [] } }),
    useSearchRequirementsForRelatedQuery: () => ({ data: [] }),
    useRequirementTypeSwitchPreview: () => ({ data: undefined, isLoading: false, isFetching: false, isError: false }),
}));
vi.mock('@/api/tagApi', () => ({ useRequirementInteractionPolicyQuery: () => ({ data: {}, refetch: vi.fn() }) }));
vi.mock('@/api/activityApi', () => ({ scheduleActivityTimelineRefresh: vi.fn() }));
vi.mock('@/api/iterationApi', () => ({ useIterationsQuery: () => ({ data: { list: [] } }), formatIterationOptionLabel: () => '' }));
vi.mock('@/components/work-item-tags/WorkItemTagField', () => ({ WorkItemTagField: () => null }));
vi.mock('@/ui/DatePicker', () => ({
    DatePickerDesktop: ({ onChange }: { onChange: (value: Date | null) => void }) => <button type="button" onClick={() => onChange(new Date(2026, 8, 20))}>选择测试日期</button>,
}));

function renderSidebar(status: 'in_progress' | 'terminated', onPatch = vi.fn(), fields: Partial<Requirement> = {}) {
    const requirement = { id: 'test', priority: 'P2', status, cards: {}, participants: {}, leadBusinessId: 'biz', relatedRequirements: [], ...fields } as unknown as Requirement;
    return render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><MemoryRouter>
        <RequirementDetailSidebarV5 requirement={requirement} onPatch={onPatch} businessOptions={[{ value: 'biz', label: '业务线', iterationType: 'week' }]} />
    </MemoryRouter></QueryClientProvider>);
}

describe('安全验收保留原有保存规则', () => {
    function renderAcceptance(onPatch: ReturnType<typeof vi.fn>) {
        const requirement = {
            id: 'acceptance-test', status: 'in_progress', securityAcceptanceInfo: '已有验收信息',
            tags: [{ code: 'security_acceptance', name: '安全验收' }],
        } as unknown as Requirement;
        return render(<RequirementSecurityAcceptanceSidebarSection requirement={requirement} onPatch={onPatch} />);
    }

    it.each(['', '   \n  '])('空草稿 %j 不提交，关闭后保留原值', async draft => {
        const onPatch = vi.fn();
        renderAcceptance(onPatch);
        fireEvent.click(screen.getByRole('button', { name: '编辑验收信息' }));
        fireEvent.change(screen.getByRole('textbox', { name: '验收信息' }), { target: { value: draft } });
        fireEvent.click(screen.getByRole('button', { name: '保存' }));
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        expect(onPatch).not.toHaveBeenCalled();
        expect(screen.getByRole('button', { name: '编辑验收信息' }).textContent).toContain('已有验收信息');
        fireEvent.click(screen.getByRole('button', { name: '编辑验收信息' }));
        expect((screen.getByRole('textbox', { name: '验收信息' }) as HTMLTextAreaElement).value).toBe('已有验收信息');
    });

    it('非空内容正常提交，失败保留草稿并允许重试', async () => {
        const onPatch = vi.fn().mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(undefined);
        renderAcceptance(onPatch);
        fireEvent.click(screen.getByRole('button', { name: '编辑验收信息' }));
        fireEvent.change(screen.getByRole('textbox', { name: '验收信息' }), { target: { value: '  新验收信息  ' } });
        fireEvent.click(screen.getByRole('button', { name: '保存' }));
        expect(await screen.findByRole('alert')).toBeTruthy();
        expect(onPatch).toHaveBeenCalledExactlyOnceWith({ securityAcceptanceInfo: '新验收信息' });
        expect((screen.getByRole('textbox', { name: '验收信息' }) as HTMLTextAreaElement).value).toBe('  新验收信息  ');
        fireEvent.click(screen.getByRole('button', { name: '重试保存' }));
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        expect(onPatch).toHaveBeenCalledTimes(2);
    });
});

describe('需求审查属性展示', () => {
    it('按属性顺序展示分类、复杂度、所属端、所属站点与评审结果', () => {
        const onPatch = vi.fn();
        renderSidebar('in_progress', onPatch, {
            reviewResult: 'passed',
            infoReviewRequirementType: '平台配置/研发基建/统一化',
            infoReviewComplexity: 'L2',
            infoReviewClientTypes: ['web', 'APP', 'H5', 'BE'],
            infoReviewSites: ['MAIN', 'AU'],
        });
        const rows = ['状态', '类型', '优先级', '分类', '复杂度', '所属端', '所属站点', '评审结果', '翻译']
            .map(label => ['分类', '复杂度', '所属端', '所属站点'].includes(label) ? screen.getByRole('button', { name: `编辑${label}` }) : screen.getByText(label).parentElement!);
        for (let index = 1; index < rows.length; index++) {
            expect(rows[index - 1].compareDocumentPosition(rows[index]) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
        }
        expect(screen.getByRole('button', { name: '编辑分类' }).textContent).toContain('平台配置 / 研发基建 / 统一化');
        expect(screen.getByRole('button', { name: '编辑复杂度' }).textContent).toContain('L2 功能/规则级');
        // Closed multi-values are individual tags with overflow, not comma-separated text.
        expect(screen.getAllByText('Web').length).toBeGreaterThan(0);
        expect(screen.getAllByText('主站').length).toBeGreaterThan(0);
        expect(within(screen.getByText('评审结果').parentElement!).getByText('评审通过')).toBeTruthy();
        expect(screen.getByRole('button', { name: '编辑评审结果' })).toBeTruthy();
        expect(onPatch).not.toHaveBeenCalled();
    });

    it('侧栏可编辑评审结果并回写 requirement.reviewResult', () => {
        const onPatch = vi.fn();
        renderSidebar('in_progress', onPatch, { reviewResult: 'unreviewed' });
        fireEvent.click(screen.getByRole('button', { name: '编辑评审结果' }));
        fireEvent.change(screen.getByRole('combobox'), { target: { value: 'passed' } });
        expect(onPatch).toHaveBeenCalledExactlyOnceWith({ reviewResult: 'passed' });
        expect(screen.queryByRole('combobox')).toBeNull();
    });

    it('终止需求的评审结果不可编辑', () => {
        const onPatch = vi.fn();
        renderSidebar('terminated', onPatch, { reviewResult: 'passed' });
        const trigger = screen.getByRole('button', { name: '编辑评审结果' });
        expect((trigger as HTMLButtonElement).disabled).toBe(true);
        fireEvent.click(trigger);
        expect(screen.queryByRole('combobox')).toBeNull();
        expect(onPatch).not.toHaveBeenCalled();
    });

    it.each(['completed', 'terminated'] as const)('需求整体%s时三个基本信息字段与站点不可编辑', (status) => {
        const requirement = { id: 'test', priority: 'P2', status, cards: {}, participants: {}, relatedRequirements: [] } as unknown as Requirement;
        const onPatch = vi.fn();
        render(<QueryClientProvider client={new QueryClient()}><MemoryRouter><RequirementDetailSidebarV5 requirement={requirement} onPatch={onPatch} /></MemoryRouter></QueryClientProvider>);
        for (const label of ['分类', '复杂度', '所属端', '所属站点']) {
            const button = screen.getByRole('button', { name: `编辑${label}` });
            expect((button as HTMLButtonElement).disabled).toBe(true);
            fireEvent.click(button);
        }
        expect(onPatch).not.toHaveBeenCalled();
    });

    it('三个基本信息字段与站点可独立编辑，不等待基本信息审查任务', () => {
        const onPatch = vi.fn();
        renderSidebar('in_progress', onPatch, { infoReviewRequirementType: '其它' });
        for (const label of ['分类', '复杂度', '所属端']) {
            expect((screen.getByRole('button', { name: `编辑${label}` }) as HTMLButtonElement).disabled).toBe(false);
        }
        fireEvent.click(screen.getByRole('button', { name: '编辑所属站点' }));
        expect(screen.getByRole('listbox')).toBeTruthy();
        expect(onPatch).not.toHaveBeenCalled();
    });

    it('分类与复杂度立即单字段PATCH，所属端关闭后才单字段保存', async () => {
        const onPatch = vi.fn().mockResolvedValue(undefined);
        renderSidebar('in_progress', onPatch, { infoReviewRequirementType: '其它', infoReviewComplexity: 'L2', infoReviewClientTypes: ['web'] });
        fireEvent.click(screen.getByRole('button', { name: '编辑分类' }));
        fireEvent.click(screen.getByRole('option', { name: '交易产品 / 订单 / 策略' }));
        await waitFor(() => expect(onPatch).toHaveBeenCalledExactlyOnceWith({ infoReviewRequirementType: '交易产品/订单/策略' }));
        fireEvent.click(screen.getByRole('button', { name: '编辑复杂度' }));
        fireEvent.click(screen.getByRole('option', { name: 'L3 跨端/跨系统级' }));
        await waitFor(() => expect(onPatch).toHaveBeenLastCalledWith({ infoReviewComplexity: 'L3' }));
        fireEvent.click(screen.getByRole('button', { name: '编辑所属端' }));
        const select = screen.getByRole('listbox') as HTMLSelectElement;
        Array.from(select.options).forEach((option) => { option.selected = ['web', 'APP'].includes(option.value); });
        fireEvent.change(select);
        expect(onPatch).toHaveBeenCalledTimes(2);
        fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
        await waitFor(() => expect(onPatch).toHaveBeenLastCalledWith({ infoReviewClientTypes: ['web', 'APP'] }));
        expect(onPatch).toHaveBeenCalledTimes(3);
    });

    it('切换需求丢弃上一条未保存的所属端草稿', () => {
        const onPatch = vi.fn(); const client = new QueryClient();
        const sidebar = (id: string, clientTypes: string[]) => <QueryClientProvider client={client}><MemoryRouter>
            <RequirementDetailSidebarV5 requirement={{ id, priority: 'P2', status: 'in_progress', cards: {}, participants: {}, relatedRequirements: [], infoReviewClientTypes: clientTypes } as unknown as Requirement} onPatch={onPatch} />
        </MemoryRouter></QueryClientProvider>;
        const view = render(sidebar('first', ['web']));
        fireEvent.click(screen.getByRole('button', { name: '编辑所属端' }));
        const select = screen.getByRole('listbox') as HTMLSelectElement;
        Array.from(select.options).forEach((option) => { option.selected = option.value === 'APP'; });
        fireEvent.change(select);
        view.rerender(sidebar('second', ['H5']));
        act(() => notifyRequirementDetailEditStart());
        expect(screen.getByRole('button', { name: '编辑所属端' }).textContent).toContain('H5');
        expect(onPatch).not.toHaveBeenCalled();
    });

    it('切换需求丢弃上一条未保存的站点草稿', () => {
        const onPatch = vi.fn();
        const client = new QueryClient();
        const sidebar = (id: string, sites: string[]) => <QueryClientProvider client={client}><MemoryRouter>
            <RequirementDetailSidebarV5 requirement={{ id, priority: 'P2', status: 'in_progress', cards: {}, participants: {}, relatedRequirements: [], infoReviewSites: sites } as unknown as Requirement} onPatch={onPatch} />
        </MemoryRouter></QueryClientProvider>;
        const view = render(sidebar('first', ['MAIN']));
        fireEvent.click(screen.getByRole('button', { name: '编辑所属站点' }));
        const select = screen.getByRole('listbox') as HTMLSelectElement;
        Array.from(select.options).forEach((option) => { option.selected = option.value === 'AU'; });
        fireEvent.change(select);
        view.rerender(sidebar('second', ['VN']));
        act(() => notifyRequirementDetailEditStart());
        expect(screen.getByRole('button', { name: '编辑所属站点' }).textContent).toContain('VN');
        expect(onPatch).not.toHaveBeenCalled();
    });

    it.each([
        ['unreviewed', '未评审'],
        ['passed', '评审通过'],
        ['failed', '评审不通过'],
    ] as const)('服务端评审结果 %s 显示 %s，不根据需求生命周期改写', (reviewResult, label) => {
        renderSidebar('terminated', vi.fn(), { reviewResult });
        expect(within(screen.getByText('评审结果').parentElement!).getByText(label)).toBeTruthy();
    });

    it.each([
        {},
        { infoReviewRequirementType: null, infoReviewComplexity: null, infoReviewClientTypes: [] },
        { infoReviewRequirementType: ' ', infoReviewComplexity: '', infoReviewClientTypes: [' '] },
    ])('旧服务端缺失字段或没有已确认信息时展示占位，不伪造默认结果', (fields) => {
        renderSidebar('in_progress', vi.fn(), fields);
        for (const label of ['评审结果', '分类', '复杂度', '所属端', '所属站点']) {
            const row = ['分类', '复杂度', '所属端', '所属站点'].includes(label) ? screen.getByRole('button', { name: `编辑${label}` }) : screen.getByText(label).parentElement!;
            expect(within(row).getByText(`选择${label}`)).toBeTruthy();
        }
        expect(screen.queryByText('未评审')).toBeNull();
    });

    it('保留未知历史分类、复杂度和端值，不把 APP 映射为 Flutter', () => {
        renderSidebar('in_progress', vi.fn(), {
            infoReviewRequirementType: '历史/自定义分类',
            infoReviewComplexity: 'L5',
            infoReviewClientTypes: ['APP', 'legacy-client'],
        });
        expect(screen.getByText('历史 / 自定义分类')).toBeTruthy();
        expect(screen.getByText('L5')).toBeTruthy();
        expect(screen.getAllByText('APP').length).toBeGreaterThan(0);
        expect(screen.getAllByText('legacy-client').length).toBeGreaterThan(0);
        expect(screen.queryByText('Flutter')).toBeNull();
    });
});

describe('需求属性编辑交互', () => {
    it('选择器处理 Esc 后，不继续冒泡关闭详情抽屉', () => {
        const closeDetail = vi.fn();
        const closeDropdown = vi.fn();
        render(<div onKeyDown={closeDetail}><SidebarFieldEditor><input aria-label="选择字段" onKeyDown={closeDropdown} /></SidebarFieldEditor></div>);
        fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Escape' });
        expect(closeDropdown).toHaveBeenCalledOnce();
        expect(closeDetail).not.toHaveBeenCalled();
    });
    it('终止需求的实际提出人和迭代均不可编辑', () => {
        const onPatch = vi.fn();
        renderSidebar('terminated', onPatch);
        const proposer = screen.getByRole('button', { name: /实际提出人/ });
        const iteration = screen.getByRole('button', { name: '选择迭代' });
        expect((proposer as HTMLButtonElement).disabled).toBe(true);
        expect((iteration as HTMLButtonElement).disabled).toBe(true);
        fireEvent.click(proposer);
        fireEvent.click(iteration);
        expect(screen.queryByRole('textbox')).toBeNull();
        expect(onPatch).not.toHaveBeenCalled();
    });

    it('提出日期选择后即提交并关闭编辑器', async () => {
        const onPatch = vi.fn();
        renderSidebar('in_progress', onPatch);
        fireEvent.click(screen.getByRole('button', { name: /提出日期/ }));
        fireEvent.click(screen.getByRole('button', { name: '选择测试日期' }));
        await waitFor(() => expect(onPatch).toHaveBeenCalledTimes(1));
        expect(onPatch).toHaveBeenCalledWith({ proposedAt: Math.floor(new Date(2026, 8, 20).getTime() / 1000) });
        expect(screen.queryByRole('button', { name: '选择测试日期' })).toBeNull();
    });
    it('分站计划完成时间通过侧栏日期选择器保存和清空日期字符串', async () => {
        const onPatch = vi.fn();
        renderSidebar('in_progress', onPatch, { regionalInfo: { plannedCompletionDate: '2026-09-18', publicity: '是' } });
        fireEvent.click(screen.getByRole('button', { name: '编辑计划完成时间' }));
        fireEvent.click(screen.getByRole('button', { name: '选择测试日期' }));
        await waitFor(() => expect(onPatch).toHaveBeenCalledExactlyOnceWith({ regionalInfo: { plannedCompletionDate: '2026-09-20' } }));

        await waitFor(() => expect((screen.getByRole('button', { name: '编辑计划完成时间' }) as HTMLButtonElement).disabled).toBe(false));
        fireEvent.click(screen.getByRole('button', { name: '编辑计划完成时间' }));
        fireEvent.click(screen.getByRole('button', { name: '清除计划完成时间' }));
        await waitFor(() => expect(onPatch).toHaveBeenNthCalledWith(2, { regionalInfo: { plannedCompletionDate: '' } }));
    });
    it('分站枚举和协作团队通过属性值进入编辑，并只保存当前字段', async () => {
        const onPatch = vi.fn();
        renderSidebar('in_progress', onPatch, { regionalInfo: {} });
        expect(screen.queryByRole('combobox', { name: '是否宣发' })).toBeNull();
        expect(screen.queryByRole('textbox', { name: '协作团队' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '编辑是否宣发' }));
        fireEvent.click(within(screen.getByRole('listbox')).getByRole('option', { name: '暂定' }));
        await waitFor(() => expect(onPatch).toHaveBeenCalledExactlyOnceWith({ regionalInfo: { publicity: '暂定' } }));

        fireEvent.click(screen.getByRole('button', { name: '编辑协作团队' }));
        const options = within(screen.getByRole('listbox'));
        expect(options.getAllByRole('option').map(option => option.textContent)).toEqual(['分站团队', '主站（外部团队）']);
        fireEvent.click(options.getByRole('option', { name: '主站（外部团队）' }));
        await waitFor(() => expect(onPatch).toHaveBeenNthCalledWith(2, { regionalInfo: { collaborationTeam: '主站（外部团队）' } }));
    });
    it('预计上线时间只读展示后端按端聚合日期，不使用旧的人工日期', () => {
        const onPatch = vi.fn();
        renderSidebar('in_progress', onPatch, {
            expectedGoLive: '2026-01-01',
            feExpectedReleaseDate: '2026-09-23',
            appExpectedReleaseDate: '2026-09-22',
            serverExpectedReleaseDate: '2026-09-25',
        });
        for (const text of ['APP', 'WEB', '2026-09-23', '2026-09-22']) {
            fireEvent.click(screen.getByText(text));
        }
        expect(screen.queryByText('服务端')).toBeNull();
        expect(screen.queryByText('2026-09-25')).toBeNull();
        expect(screen.queryByText('2026-01-01')).toBeNull();
        expect(screen.queryByRole('button', { name: /预计上线时间/ })).toBeNull();
        expect(screen.queryByRole('button', { name: '选择测试日期' })).toBeNull();
        expect(onPatch).not.toHaveBeenCalled();
    });
    it('没有发布任务日期时隐藏分区，不回退人工日期', () => {
        renderSidebar('in_progress', vi.fn(), { expectedGoLive: '2026-01-01' });
        expect(screen.queryByText('发布日期')).toBeNull();
        expect(screen.queryByText('2026-01-01')).toBeNull();
    });

    it('只展示非空端，按 APP、WEB、服务端顺序排列', () => {
        renderSidebar('in_progress', vi.fn(), {
            feExpectedReleaseDate: null, appExpectedReleaseDate: null,
            serverExpectedReleaseDate: '2026-09-21',
        });
        expect(screen.getByText('发布日期')).toBeTruthy();
        expect(screen.getByText('服务端')).toBeTruthy();
        expect(screen.getByText('2026-09-21')).toBeTruthy();
        expect(screen.queryByText('APP')).toBeNull();
        expect(screen.queryByText('WEB')).toBeNull();
    });

    it('只读触发器不响应鼠标或键盘编辑', () => {
        const onClick = vi.fn();
        render(<SidebarFieldTrigger readOnly onClick={onClick}>只读字段</SidebarFieldTrigger>);
        const button = screen.getByRole('button', { name: '只读字段' });
        expect((button as HTMLButtonElement).disabled).toBe(true);
        fireEvent.click(button);
        expect(onClick).not.toHaveBeenCalled();
    });

    it('实际提出人 Esc 取消，不提交也不冒泡关闭详情', () => {
        const onChange = vi.fn();
        const onKeyDown = vi.fn();
        render(<div onKeyDown={onKeyDown}><ActualProposerField value="原提出人" onChange={onChange} /></div>);
        fireEvent.click(screen.getByRole('button', { name: '原提出人' }));
        fireEvent.change(screen.getByRole('textbox'), { target: { value: '新提出人' } });
        fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Escape' });
        expect(screen.queryByRole('textbox')).toBeNull();
        expect(onChange).not.toHaveBeenCalled();
        expect(onKeyDown).not.toHaveBeenCalled();
        expect(screen.getByRole('button', { name: '原提出人' })).toBeTruthy();
    });

    it('输入法确认候选词不提交，普通 Enter 只提交一次', async () => {
        const onChange = vi.fn();
        render(<ActualProposerField value="原提出人" onChange={onChange} />);
        fireEvent.click(screen.getByRole('button', { name: '原提出人' }));
        const input = screen.getByRole('textbox');
        fireEvent.change(input, { target: { value: ' 新提出人 ' } });
        fireEvent.keyDown(input, { key: 'Enter', isComposing: true });
        expect(onChange).not.toHaveBeenCalled();
        expect(screen.getByRole('textbox')).toBeTruthy();
        fireEvent.keyDown(input, { key: 'Enter' });
        await waitFor(() => expect(onChange).toHaveBeenCalledExactlyOnceWith('新提出人'));
    });

    it('保存失败保留草稿，用户可以重试', async () => {
        const onChange = vi.fn().mockRejectedValueOnce(new Error('网络失败')).mockResolvedValue(undefined);
        render(<ActualProposerField value="原提出人" onChange={onChange} />);
        fireEvent.click(screen.getByRole('button', { name: '原提出人' }));
        fireEvent.change(screen.getByRole('textbox'), { target: { value: '待保存的人' } });
        fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Enter' });
        await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('保存失败'));
        expect((screen.getByRole('textbox') as HTMLInputElement).value).toBe('待保存的人');
        fireEvent.click(screen.getByRole('button', { name: '重试保存' }));
        await waitFor(() => expect(onChange).toHaveBeenCalledTimes(2));
        await waitFor(() => expect(screen.queryByRole('textbox')).toBeNull());
    });

    it('切换编辑字段时先保存提出人草稿', async () => {
        const onChange = vi.fn();
        render(<ActualProposerField value="原提出人" onChange={onChange} />);
        fireEvent.click(screen.getByRole('button', { name: '原提出人' }));
        fireEvent.change(screen.getByRole('textbox'), { target: { value: '新提出人' } });
        act(() => notifyRequirementDetailEditStart());
        await waitFor(() => expect(onChange).toHaveBeenCalledExactlyOnceWith('新提出人'));
        expect(screen.queryByRole('textbox')).toBeNull();
    });

    it('禁用迭代不能打开编辑器；可用时支持选择并退出', () => {
        const onChange = vi.fn();
        const props = { value: 'one', displayValue: '第一迭代', emptyDisplay: '选择迭代', options: [{ value: 'one', label: '第一迭代' }, { value: 'two', label: '第二迭代' }], placeholder: '选择迭代', editable: true, iterationEnabled: true, onChange };
        const view = render(<IterationEditableField {...props} disabled />);
        fireEvent.click(screen.getByRole('button', { name: '选择迭代' }));
        expect(screen.queryByRole('combobox')).toBeNull();
        view.rerender(<IterationEditableField {...props} />);
        fireEvent.click(screen.getByRole('button', { name: '选择迭代' }));
        fireEvent.change(screen.getByRole('combobox'), { target: { value: 'two' } });
        expect(onChange).toHaveBeenCalledExactlyOnceWith('two');
        expect(screen.queryByRole('combobox')).toBeNull();
    });

    it('迭代编辑跟随字段切换关闭', () => {
        render(<IterationEditableField value="one" displayValue="第一迭代" emptyDisplay="选择迭代" options={[{ value: 'one', label: '第一迭代' }]} placeholder="选择迭代" editable />);
        fireEvent.click(screen.getByRole('button', { name: '选择迭代' }));
        expect(screen.getByRole('combobox')).toBeTruthy();
        act(() => notifyRequirementDetailEditStart());
        expect(screen.queryByRole('combobox')).toBeNull();
    });

    it('迭代下拉提供足够宽度展示完整选项', () => {
        const source = readFileSync('src/components/properties/IterationEditableField.tsx', 'utf8');
        expect(source).toMatch(/<PropertySelect[\s\S]*?menuKind="iteration"[\s\S]*?dropdownPosition="bottom-end"[\s\S]*?placeholder: "搜索迭代"/);
    });
});

it('任务创建显示优先级标签和选中图标，需求创建保持原样', () => {
    const view = render(<PrioritySidebarField value="P2" fieldLabel="优先级" />);
    const trigger = screen.getByRole('button', { name: '选择优先级' });
    expect(trigger.textContent).toBe('优先级中 P2');
    expect(trigger.querySelector('svg')).not.toBeNull();
    fireEvent.click(trigger);
    expect(screen.getByText('优先级')).toBeTruthy();
    view.unmount();
    render(<PrioritySidebarField value="P2" />);
    expect(screen.getByRole('button', { name: '选择优先级' }).textContent).toBe('中 P2');
    expect(screen.getByRole('button', { name: '选择优先级' }).querySelector('svg')).not.toBeNull();
});

it.each(['feExpectedReleaseDate', 'appExpectedReleaseDate'] as const)('仅 %s 有日期时也隐藏服务端', (field) => {
    renderSidebar('in_progress', vi.fn(), { [field]: '2026-09-22', serverExpectedReleaseDate: '2026-09-25' });
    expect(screen.getByText('2026-09-22')).toBeTruthy();
    expect(screen.queryByText('服务端')).toBeNull();
    expect(screen.queryByText('2026-09-25')).toBeNull();
});
