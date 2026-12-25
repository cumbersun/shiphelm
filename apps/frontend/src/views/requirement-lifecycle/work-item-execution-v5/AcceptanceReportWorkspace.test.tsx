import { useEffect } from 'react';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AcceptanceReport, AcceptanceReportContent, EnvironmentAcceptanceContent, SaveAcceptanceReportInput } from '@/api/acceptanceReportApi';
import type { BugListItem } from '@/types/bug';
import type { Requirement, WorkItem } from '@/types/requirementWorkflow';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { AcceptanceReportWorkspace } from './AcceptanceReportWorkspace';
import { AcceptanceReportView } from '../acceptance-report/AcceptanceReportView';

vi.mock('@/views/navigation', () => ({ useDocumentTitle: vi.fn() }));

const mocks = vi.hoisted(() => ({
    query: { data: undefined as AcceptanceReport | undefined, isLoading: false, isError: false },
    save: vi.fn(), context: vi.fn(), snapshot: vi.fn(), queryCall: vi.fn(),
    bugs: [{ id: 'bug-a', title: '问题 A', status: 'new' }, { id: 'bug-b', title: '问题 B', status: 'new' }] as BugListItem[],
}));
vi.mock('@/api/acceptanceReportApi', () => ({
    useAcceptanceReportQuery: (...args: unknown[]) => { mocks.queryCall(...args); return mocks.query; },
    useSaveAcceptanceReportMutation: () => ({ mutateAsync: mocks.save, isPending: false }),
}));
vi.mock('@/api/acceptanceSnapshotApi', () => ({
    getAcceptanceReviewContext: mocks.context, getAcceptanceSnapshot: mocks.snapshot,
    getAcceptanceSnapshotAttachment: vi.fn(),
}));
const previousUser = useCurrentUserStore.getState().user;
afterEach(() => useCurrentUserStore.setState({ user: previousUser }));
vi.mock('@/ui/DatePicker', () => ({ DatePickerDesktop: () => <input aria-label="验收时间" /> }));
vi.mock('@/components/RichTextEditor', () => ({ RichTextEditor: () => <div /> }));
vi.mock('@/components/RichTextHtmlPreview', () => ({ RichTextHtmlPreview: () => <div /> }));
// The child panel's contract: undefined selects all candidates; [] selects none.
vi.mock('../RequirementBugPanelV5', () => ({
    RequirementBugPanelV5: ({ selectedBugIds, onRemoveSelectedBug, onCreatedBug, onBugsChange, allowDelete, readOnly }: {
        selectedBugIds?: string[];
        onRemoveSelectedBug?: (id: string) => void;
        onCreatedBug?: (id: string) => void;
        onBugsChange?: (bugs: BugListItem[]) => void;
        allowDelete?: boolean;
        readOnly?: boolean;
    }) => {
        const bugs = mocks.bugs.filter((bug) => !selectedBugIds || selectedBugIds.includes(bug.id));
        const identity = bugs.map((bug) => bug.id).join(',');
        useEffect(() => { onBugsChange?.(bugs); }, [identity]);
        return <div data-testid="bug-table">{allowDelete && !readOnly ? <span>删除列</span> : null}{bugs.map((bug) => <div key={bug.id}>{bug.title}{allowDelete && !readOnly ? <button onClick={() => onRemoveSelectedBug?.(bug.id)}>移除{bug.title}</button> : null}</div>)}{!readOnly ? <button onClick={() => { mocks.bugs = [...mocks.bugs, { id: 'bug-c', title: '问题 C', status: 'new' } as BugListItem]; onCreatedBug?.('bug-c'); }}>新增问题 C</button> : null}</div>;
    },
}));

function testContent(): AcceptanceReportContent {
    const table = (id: string) => ({ columns: [{ id: 'text', title: '内容' }, { id: 'legacy', title: '历史列' }], rows: [{ id, cells: { text: { value: '验收内容', type: 'text' as const }, legacy: { value: '历史内容', type: 'text' as const } } }] });
    return {
        schemaVersion: 1, environment: 'test',
        basicInfo: { acceptor: 'PD', acceptanceEnvironment: 'v1', acceptanceChannel: 'Web', deviceModel: 'Mac', acceptanceDate: '2026-10-27', testAccount: 'tester' },
        scope: { coreFlow: table('core'), keyMetrics: table('metric') },
        checklist: { groups: [] }, checklistResults: {}, resultHtml: '<p>通过</p>', conclusion: 'passed', remainingIssues: '',
    };
}

function report(environment: AcceptanceReport['environment'], bugIds: string[] = [], version = 0): AcceptanceReport {
    const content: EnvironmentAcceptanceContent = {
        schemaVersion: 1, environment: environment === 'production' ? 'production' : 'pre_release',
        versionLabel: 'v1', diffFromTest: false,
        scopeResults: { core: { passed: true, remark: '' }, metric: { passed: true, remark: '' } },
        conclusion: 'conditional_passed', bugIds,
    };
    return {
        id: version ? 'report-1' : '', requirementId: 'req-1', workItemId: 'work-1', environment,
        content: environment === 'test' ? testContent() : content as unknown as AcceptanceReportContent,
        testContent: testContent(), version, submissionCount: version ? 1 : 0,
        checklistTemplateVersion: 1, bugIds, canEdit: true, hasDraftChanges: false,
    };
}

const requirement = { id: 'req-1', title: '验收报告' } as Requirement;
const workItem = { id: 'work-1', status: 'in_progress' } as WorkItem;
function workspace(item = workItem) {
    return <AcceptanceReportWorkspace requirement={requirement} workItem={item} />;
}

beforeEach(() => {
    vi.clearAllMocks();
    mocks.context.mockResolvedValue({ snapshots: [] });
    mocks.bugs = [{ id: 'bug-a', title: '问题 A', status: 'new' }, { id: 'bug-b', title: '问题 B', status: 'new' }] as BugListItem[];
    mocks.save.mockImplementation(async (input: SaveAcceptanceReportInput) => ({
        ...mocks.query.data!, content: input.content, bugIds: input.bugIds ?? ('bugIds' in input.content ? input.content.bugIds : []), version: 1, submissionCount: 1,
    }));
});

it.each(['test', 'pre_release', 'production'] as const)('shows a conditional final conclusion for %s and each BUG only once', (conditionalEnvironment) => {
    const production = report('production', ['bug-b'], 1);
    production.testContent = { ...testContent(), conclusion: conditionalEnvironment === 'test' ? 'conditional_passed' : 'passed' };
    production.testBugIds = ['bug-a'];
    production.preReleaseContent = { ...(production.content as unknown as EnvironmentAcceptanceContent), environment: 'pre_release', bugIds: ['bug-a', 'bug-b'], conclusion: conditionalEnvironment === 'pre_release' ? 'conditional_passed' : 'passed' };
    production.productionContent = { ...(production.content as unknown as EnvironmentAcceptanceContent), bugIds: ['bug-b'], conclusion: conditionalEnvironment === 'production' ? 'conditional_passed' : 'passed' };
    mocks.query.data = production;
    const view = render(<AcceptanceReportWorkspace requirement={requirement} workItem={workItem} documentView />);
    const conclusion = Array.from(view.container.querySelectorAll('section')).find((section) => section.querySelector(':scope > h3')?.textContent === '5. 验收结论');
    expect(conclusion?.textContent).toContain('条件通过');
    expect(conclusion?.textContent).toContain('问题 A');
    expect(conclusion?.textContent).toContain('问题 B');
    expect(screen.getAllByText('问题 A')).toHaveLength(1);
    expect(screen.getAllByText('问题 B')).toHaveLength(1);
    expect(screen.getAllByTestId('bug-table')).toHaveLength(1);
});

it('hides blank scope rows and difference details in the final document while keeping difference status', () => {
    const production = report('production', [], 1);
    const test = testContent();
    for (const table of [test.scope.coreFlow, test.scope.keyMetrics]) {
        table.rows.push({ id: `blank-${table.rows[0].id}`, cells: { text: { value: '   ', type: 'text' }, legacy: { value: '', type: 'text' } } });
    }
    production.testContent = test;
    production.preReleaseContent = { ...(production.content as unknown as EnvironmentAcceptanceContent), environment: 'pre_release', diffFromTest: true, differenceHtml: '<p>预发配置差异</p>', bugIds: [] };
    production.productionContent = { ...(production.content as unknown as EnvironmentAcceptanceContent), bugIds: [] };
    mocks.query.data = production;
    const view = render(<AcceptanceReportWorkspace requirement={requirement} workItem={workItem} documentView />);
    expect(view.container.querySelectorAll('.acceptance-scope-table tbody tr')).toHaveLength(2);
    expect(screen.getByRole('heading', { name: '2.2 关键数据指标' })).toBeTruthy();
    expect(screen.queryByText('预发与测试环境差异')).toBeNull();
    expect(screen.getByRole('row', { name: /预发/ }).textContent).toContain('有差异');
    expect(screen.getByRole('row', { name: /生产/ }).textContent).toContain('无差异');
});

it('omits empty key metrics from the final document while keeping the core flow', () => {
    const production = report('production', [], 1);
    const test = testContent();
    test.scope.keyMetrics.rows[0].cells.text.value = '   ';
    test.scope.keyMetrics.rows[0].cells.legacy.value = '';
    production.testContent = test;
    mocks.query.data = production;

    const view = render(<AcceptanceReportWorkspace requirement={requirement} workItem={workItem} documentView />);
    expect(screen.getByRole('heading', { name: '2.1 核心流程' })).toBeTruthy();
    expect(screen.queryByRole('heading', { name: '2.2 关键数据指标' })).toBeNull();
    expect(view.container.querySelectorAll('.acceptance-scope-table tbody tr')).toHaveLength(1);
});

it('shows a passed final conclusion only when test, pre-release and production all pass', () => {
    const production = report('production', [], 1);
    production.testBugIds = [];
    production.preReleaseContent = { ...(production.content as unknown as EnvironmentAcceptanceContent), environment: 'pre_release', conclusion: 'passed', bugIds: [] };
    production.productionContent = { ...(production.content as unknown as EnvironmentAcceptanceContent), conclusion: 'passed', bugIds: [] };
    mocks.query.data = production;
    const view = render(<AcceptanceReportWorkspace requirement={requirement} workItem={workItem} documentView />);
    const conclusion = Array.from(view.container.querySelectorAll('section')).find((section) => section.querySelector(':scope > h3')?.textContent === '5. 验收结论');
    expect(conclusion?.textContent).toContain('通过');
    expect(conclusion?.textContent).not.toContain('条件通过');
});

it('summarizes test and production without a pre-release report', () => {
    const production = report('production', ['bug-b'], 1);
    production.testContent = { ...testContent(), conclusion: 'passed' };
    production.testBugIds = ['bug-a'];
    production.productionContent = { ...(production.content as unknown as EnvironmentAcceptanceContent), conclusion: 'passed', bugIds: ['bug-b'] };
    mocks.query.data = production;
    const view = render(<AcceptanceReportWorkspace requirement={requirement} workItem={workItem} documentView />);
    const conclusion = Array.from(view.container.querySelectorAll('section')).find((section) => section.querySelector(':scope > h3')?.textContent === '5. 验收结论');
    expect(conclusion?.textContent).toContain('通过');
    expect(conclusion?.textContent).not.toContain('条件通过');
    expect(conclusion?.textContent).toContain('问题 A');
    expect(conclusion?.textContent).toContain('问题 B');
    const environmentRecords = Array.from(view.container.querySelectorAll('section')).find((section) => section.querySelector(':scope > h3')?.textContent === '6. 环境确认记录');
    const rows = Array.from(environmentRecords?.querySelectorAll('tbody tr') ?? []).map((row) => row.textContent ?? '');
    expect(rows).toHaveLength(2);
    expect(rows[0]).toContain('测试');
    expect(rows[1]).toContain('生产');
});

it.each(['test', 'production'] as const)('keeps a conditional conclusion when %s is conditional and pre-release is absent', (conditionalEnvironment) => {
    const production = report('production', [], 1);
    production.testContent = { ...testContent(), conclusion: conditionalEnvironment === 'test' ? 'conditional_passed' : 'passed' };
    production.productionContent = { ...(production.content as unknown as EnvironmentAcceptanceContent), conclusion: conditionalEnvironment === 'production' ? 'conditional_passed' : 'passed' };
    mocks.query.data = production;
    const view = render(<AcceptanceReportWorkspace requirement={requirement} workItem={workItem} documentView />);
    const conclusion = Array.from(view.container.querySelectorAll('section')).find((section) => section.querySelector(':scope > h3')?.textContent === '5. 验收结论');
    expect(conclusion?.textContent).toContain('条件通过');
    const environmentRecords = Array.from(view.container.querySelectorAll('section')).find((section) => section.querySelector(':scope > h3')?.textContent === '6. 环境确认记录');
    expect(environmentRecords?.querySelectorAll('tbody tr')).toHaveLength(2);
});

it('BUG-18858 hides insert-column controls but preserves existing columns, row insertion and editing', async () => {
    mocks.query.data = report('test');
    const view = render(workspace());
    expect(view.container.querySelectorAll('button[title="插入列"]')).toHaveLength(0);
    expect(screen.getAllByDisplayValue('历史列')).toHaveLength(2);
    fireEvent.click(view.container.querySelector('button[title="插入行"]')!);
    expect(view.container.querySelectorAll('.acceptance-scope-table tbody tr')).toHaveLength(5);
    const addedCell = view.container.querySelectorAll<HTMLElement>('.acceptance-scope-table')[0].querySelectorAll('tbody tr')[1].querySelector<HTMLElement>('[contenteditable]')!;
    addedCell.innerText = '补充流程';
    fireEvent.input(addedCell);
    fireEvent.change(screen.getAllByDisplayValue('内容')[0], { target: { value: '核心内容' } });
    fireEvent.click(screen.getByRole('button', { name: '保存草稿' }));
    await waitFor(() => expect(mocks.save).toHaveBeenCalledTimes(1));
    const saved = mocks.save.mock.calls[0][0].content as AcceptanceReportContent;
    expect(saved.scope.coreFlow.columns.map((column) => column.title)).toEqual(['核心内容', '历史列']);
    expect(saved.scope.coreFlow.rows).toHaveLength(2);
    expect(saved.scope.coreFlow.rows[0].cells.legacy.value).toBe('历史内容');
});

it('removes the column handle when each scope table reaches one editable column', async () => {
    mocks.query.data = report('test');
    const view = render(workspace());
    for (const table of view.container.querySelectorAll<HTMLElement>('.acceptance-scope-table')) {
        const scope = within(table);
        fireEvent.click(scope.getByRole('button', { name: /选择历史/ }));
        fireEvent.click(await screen.findByRole('button', { name: '删除选中列' }));
        expect(scope.queryByRole('button', { name: '选择内容列' })).toBeNull();
        expect(scope.queryByDisplayValue('历史列')).toBeNull();
        fireEvent.change(scope.getByDisplayValue('内容'), { target: { value: '核对内容' } });
    }
    fireEvent.click(screen.getByRole('button', { name: '保存草稿' }));
    await waitFor(() => expect(mocks.save).toHaveBeenCalledTimes(1));
    const saved = mocks.save.mock.calls[0][0].content as AcceptanceReportContent;
    for (const table of Object.values(saved.scope)) {
        expect(table.columns).toEqual([{ id: 'text', title: '核对内容' }]);
    }
});

it.each([0, 1, 3])('opens empty tables with %i stored rows as three input rows and persists only entered rows', async (storedRowCount) => {
    const value = report('test');
    for (const table of Object.values(value.content.scope)) {
        table.rows = Array.from({ length: storedRowCount }, (_, index) => ({ id: String(index), cells: { text: { type: 'text', value: '' } } }));
    }
    mocks.query.data = value;
    const view = render(workspace());
    const tables = view.container.querySelectorAll('.acceptance-scope-table');
    for (const table of tables) {
        expect(table.querySelectorAll('tbody tr')).toHaveLength(3);
        const cell = table.querySelector<HTMLElement>('tbody [contenteditable]')!;
        cell.innerText = '已核对';
        fireEvent.input(cell);
        expect(table.querySelectorAll('tbody tr')).toHaveLength(3);
        expect(table.querySelector('tbody [contenteditable]')).toBe(cell);
        const lastCell = table.querySelectorAll<HTMLElement>('tbody tr')[2].querySelector<HTMLElement>('[contenteditable]')!;
        lastCell.innerText = '补充核对';
        fireEvent.input(lastCell);
        expect(table.querySelectorAll('tbody tr')).toHaveLength(4);
    }
    fireEvent.click(screen.getByRole('button', { name: '保存草稿' }));
    await waitFor(() => expect(mocks.save).toHaveBeenCalledTimes(1));
    const saved = mocks.save.mock.calls[0][0].content as AcceptanceReportContent;
    for (const table of Object.values(saved.scope)) {
        expect(table.rows).toHaveLength(2);
        expect(table.rows[0].cells.text.value).toBe('已核对');
        expect(table.rows[1].cells.text.value).toBe('补充核对');
    }
});

it('focuses the first missing field and clears individual errors as the form is corrected', async () => {
    const value = report('test');
    value.content.basicInfo.acceptanceEnvironment = '';
    value.content.conclusion = '';
    mocks.query.data = value;
    render(workspace());
    fireEvent.click(screen.getByRole('button', { name: '确认提交' }));
    const environment = screen.getByRole('textbox', { name: '验收环境' });
    await waitFor(() => expect(document.activeElement).toBe(environment));
    expect(screen.getByText('请选择验收结论')).toBeTruthy();
    expect(mocks.save).not.toHaveBeenCalled();
    fireEvent.change(environment, { target: { value: 'test-1' } });
    expect(screen.queryByText('请填写验收环境')).toBeNull();
    expect(screen.getByText('请选择验收结论')).toBeTruthy();
    const toggle = screen.getByRole('button', { name: '遗留问题（2）' });
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
    fireEvent.click(screen.getByRole('radio', { name: '条件通过' }));
    expect(toggle.getAttribute('aria-expanded')).toBe('true');
    expect(screen.queryByText('请选择验收结论')).toBeNull();
    fireEvent.click(toggle);
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
    fireEvent.click(screen.getByRole('button', { name: '确认提交' }));
    await waitFor(() => expect(mocks.save).toHaveBeenCalledTimes(1));
    expect(mocks.save.mock.calls[0][0]).toMatchObject({ submit: true, bugIds: ['bug-a', 'bug-b'] });
});

it('shows a newly created issue in the test report without reopening it', async () => {
    mocks.query.data = report('test');
    render(workspace());
    expect(await screen.findByText('问题 A')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: /遗留问题/ }));
    fireEvent.click(screen.getByRole('button', { name: '新增问题 C' }));
    expect(await screen.findByText('问题 C')).toBeTruthy();
});

it('hides BUG creation and removal in read-only test reports', () => {
    mocks.query.data = { ...report('test'), canEdit: false };
    render(workspace());
    expect(screen.queryByRole('button', { name: '新增问题 C' })).toBeNull();
    expect(screen.queryByText('删除列')).toBeNull();
});

for (const environment of ['pre_release', 'production'] as const) {
    describe(environment, () => {
        it('labels the environment and prompts for its App version', () => {
            mocks.query.data = report(environment);
            render(workspace());
            expect(screen.getByRole('textbox', { name: '验收环境' })).toBeTruthy();
            expect(screen.getByPlaceholderText('请填写验收环境和App版本号')).toBeTruthy();
        });

        it('locates missing fields and counts a failed item as checked only after its reason is filled', async () => {
            const value = report(environment);
            const form = value.content as unknown as EnvironmentAcceptanceContent;
            form.versionLabel = '';
            delete form.scopeResults.core;
            mocks.query.data = value;
            render(workspace());
            const progress = screen.getByRole('button', { name: '已核对 1/2 项' });
            const choices = within(screen.getByRole('radiogroup', { name: '核心流程第1项结果' }));
            fireEvent.click(progress);
            expect(document.activeElement).toBe(choices.getByRole('radio', { name: '通过' }));
            fireEvent.click(choices.getByRole('radio', { name: '未通过' }));
            fireEvent.click(screen.getByRole('button', { name: '确认提交' }));
            const version = screen.getByRole('textbox', { name: '验收环境' });
            await waitFor(() => expect(document.activeElement).toBe(version));
            expect(screen.getByText('请填写未通过原因')).toBeTruthy();
            fireEvent.change(version, { target: { value: 'v2' } });
            fireEvent.click(progress);
            const remark = screen.getByRole('textbox', { name: '未通过原因' });
            expect(document.activeElement).toBe(remark);
            remark.innerText = '跳转失败，已记录';
            fireEvent.input(remark);
            expect(screen.queryByText('请填写未通过原因')).toBeNull();
            expect(screen.getByRole('button', { name: '已核对 2/2 项' }).hasAttribute('disabled')).toBe(true);
            fireEvent.click(screen.getByRole('button', { name: '确认提交' }));
            await waitFor(() => expect(mocks.save).toHaveBeenCalledTimes(1));
            expect(mocks.save.mock.calls[0][0].content.scopeResults.core).toEqual({ passed: false, remark: '跳转失败，已记录' });
        });

        it('restores a deliberately empty issue selection when reopening a draft', async () => {
            mocks.query.data = report(environment);
            const view = render(workspace());
            const conclusion = within(screen.getByRole('radiogroup', { name: '验收结论' }));
            fireEvent.click(conclusion.getByRole('radio', { name: '通过' }));
            fireEvent.click(conclusion.getByRole('radio', { name: '条件通过' }));
            fireEvent.click(screen.getByRole('button', { name: '移除问题 A' }));
            fireEvent.click(screen.getByRole('button', { name: '移除问题 B' }));
            fireEvent.click(screen.getByRole('button', { name: '保存草稿' }));
            await waitFor(() => expect(mocks.save).toHaveBeenCalledTimes(1));
            expect(mocks.save.mock.calls[0][0]).toMatchObject({ submit: false, content: { bugIds: [] } });
            mocks.query.data = { ...await mocks.save.mock.results[0].value, submissionCount: 0 };
            view.unmount();
            render(workspace());
            expect(screen.getByRole('button', { name: '遗留问题（0）' }).getAttribute('aria-expanded')).toBe('true');
        });

        it('does not show the re-association action', async () => {
            mocks.query.data = report(environment);
            render(workspace());
            expect(await screen.findByText('问题 A')).toBeTruthy();
            expect(screen.queryByRole('button', { name: '关联当前问题' })).toBeNull();
        });

        it('defaults a missing difference selection to no difference when filling and submitting', async () => {
            const value = report(environment);
            delete (value.content as unknown as EnvironmentAcceptanceContent).diffFromTest;
            mocks.query.data = value;
            render(workspace());
            if (environment === 'pre_release') {
                expect((screen.getByRole('radio', { name: '无差异' }) as HTMLInputElement).checked).toBe(true);
            }
            fireEvent.click(screen.getByRole('button', { name: '确认提交' }));
            await waitFor(() => expect(mocks.save).toHaveBeenCalledTimes(1));
            expect(mocks.save.mock.calls[0][0].content.diffFromTest).toBe(false);
        });
        it('BUG-18865 removes an initially displayed issue and submits exactly the remaining IDs', async () => {
            mocks.query.data = report(environment);
            render(workspace());
            fireEvent.click(await screen.findByRole('button', { name: '移除问题 A' }));
            expect(screen.queryByText('问题 A')).toBeNull();
            expect(screen.getByText('问题 B')).toBeTruthy();
            fireEvent.click(screen.getByRole('button', { name: '确认提交' }));
            await waitFor(() => expect(mocks.save).toHaveBeenCalledTimes(1));
            expect(mocks.save.mock.calls[0][0]).toMatchObject({ content: { bugIds: ['bug-b'] }, expectedVersion: 0, submit: true });
        });

        it('shows all matching issues before the first submission even when a draft has saved BUG IDs', async () => {
            mocks.query.data = { ...report(environment, ['bug-a'], 2), submissionCount: 0 };
            render(workspace());
            expect(await screen.findByText('问题 A')).toBeTruthy();
            expect(screen.getByText('问题 B')).toBeTruthy();
            fireEvent.click(screen.getByRole('button', { name: '移除问题 A' }));
            fireEvent.click(screen.getByRole('button', { name: '确认提交' }));
            await waitFor(() => expect(mocks.save).toHaveBeenCalledTimes(1));
            expect(mocks.save.mock.calls[0][0]).toMatchObject({ content: { bugIds: ['bug-b'] }, expectedVersion: 2, submit: true });
        });

        it('shows and submits a newly created issue alongside saved associations', async () => {
            mocks.query.data = report(environment, ['bug-a'], 1);
            render(workspace());
            expect(screen.queryByText('问题 B')).toBeNull();
            fireEvent.click(screen.getByRole('button', { name: '新增问题 C' }));
            expect(await screen.findByText('问题 C')).toBeTruthy();
            fireEvent.click(screen.getByRole('button', { name: '确认提交' }));
            await waitFor(() => expect(mocks.save).toHaveBeenCalledTimes(1));
            expect(mocks.save.mock.calls[0][0].content.bugIds).toEqual(['bug-a', 'bug-c']);
        });

        it('BUG-18865 keeps an empty selection after removing the last issue, submitting and reopening', async () => {
            mocks.query.data = report(environment, ['bug-a'], 1);
            const view = render(workspace());
            fireEvent.click(await screen.findByRole('button', { name: '移除问题 A' }));
            expect(screen.queryByText('问题 A')).toBeNull();
            expect(screen.queryByText('问题 B')).toBeNull();
            expect(screen.queryByRole('button', { name: '关联当前问题' })).toBeNull();
            fireEvent.click(screen.getByRole('button', { name: '确认提交' }));
            await waitFor(() => expect(mocks.save).toHaveBeenCalledTimes(1));
            expect(mocks.save.mock.calls[0][0].content.bugIds).toEqual([]);
            mocks.query.data = await mocks.save.mock.results[0].value;
            view.unmount();
            render(workspace({ ...workItem, status: 'completed' }));
            expect(screen.queryByText('问题 A')).toBeNull();
            expect(screen.queryByText('问题 B')).toBeNull();
        });

        it('preserves a saved empty selection and respects read-only permissions', () => {
            mocks.query.data = { ...report(environment, [], 1), canEdit: false };
            render(workspace());
            expect(screen.queryByText('问题 A')).toBeNull();
            expect(screen.queryByText('问题 B')).toBeNull();
            expect(screen.queryByRole('button', { name: '确认提交' })).toBeNull();
            expect(screen.queryByRole('button', { name: '新增问题 C' })).toBeNull();
            expect(screen.queryByText('删除列')).toBeNull();
        });

        it('retains the removal when saving fails and resubmits it on retry', async () => {
            mocks.query.data = report(environment, ['bug-a', 'bug-b'], 2);
            mocks.save.mockRejectedValueOnce(new Error('network error'));
            render(workspace());
            fireEvent.click(await screen.findByRole('button', { name: '移除问题 A' }));
            fireEvent.click(screen.getByRole('button', { name: '确认提交' }));
            await waitFor(() => expect(mocks.save).toHaveBeenCalledTimes(1));
            expect(screen.queryByText('问题 A')).toBeNull();
            fireEvent.click(screen.getByRole('button', { name: '确认提交' }));
            await waitFor(() => expect(mocks.save).toHaveBeenCalledTimes(2));
            expect(mocks.save.mock.calls[1][0].content.bugIds).toEqual(['bug-b']);
        });
    });
}

it('returns to the requirement only after the server accepts the submission, retaining selected issues across conclusion changes', async () => {
    mocks.query.data = report('test');
    const back = vi.fn();
    render(<AcceptanceReportWorkspace requirement={requirement} workItem={workItem} onSubmitted={back} />);
    const conditional = screen.getByRole('radio', { name: '条件通过' });
    fireEvent.click(conditional);
    fireEvent.click(screen.getByRole('button', { name: '移除问题 A' }));
    fireEvent.click(screen.getByRole('radio', { name: '通过' }));
    expect(screen.getByRole('button', { name: '遗留问题（1）' }).getAttribute('aria-expanded')).toBe('false');
    fireEvent.click(conditional);
    expect(screen.getByRole('button', { name: '移除问题 B' })).toBeTruthy();
    mocks.save.mockRejectedValueOnce(new Error('network'));
    const submit = screen.getByRole('button', { name: '确认提交' });
    fireEvent.click(submit);
    await waitFor(() => expect((submit as HTMLButtonElement).disabled).toBe(false));
    expect(back).not.toHaveBeenCalled();
    expect(screen.getByText('有未保存修改')).toBeTruthy();
    fireEvent.click(submit);
    await waitFor(() => expect(back).toHaveBeenCalledOnce());
    expect(mocks.save.mock.calls[1][0]).toMatchObject({ bugIds: ['bug-b'], submit: true });
});

it.each(['通过', '不涉及'])('toggles %s off while retaining remarks and requiring the item to be checked again', async (label) => {
    const value = report('test');
    value.content.checklist.groups = [{ id: 'group', title: '流程', items: [{ id: 'one', text: '入口正确', sortOrder: 1 }] }];
    value.content.checklistResults = { one: { passed: null, notApplicable: false, remark: '保留的备注' } };
    mocks.query.data = value;
    render(workspace());
    const choices = within(screen.getByRole('radiogroup', { name: '入口正确是否通过' }));
    const selected = choices.getByRole('radio', { name: label }) as HTMLInputElement;
    const other = choices.getByRole('radio', { name: label === '通过' ? '不涉及' : '通过' }) as HTMLInputElement;
    expect(screen.getByRole('button', { name: '已核对 0/1 项' })).toBeTruthy();
    fireEvent.click(selected);
    expect(selected.checked).toBe(true);
    expect(screen.getByRole('button', { name: '已核对 1/1 项' })).toBeTruthy();
    fireEvent.click(other);
    expect(selected.checked).toBe(false);
    expect(other.checked).toBe(true);
    fireEvent.click(selected);
    fireEvent.click(selected);
    expect(selected.checked).toBe(false);
    expect(other.checked).toBe(false);
    expect(screen.getByRole('button', { name: '已核对 0/1 项' })).toBeTruthy();
    expect(screen.getByRole('textbox', { name: '备注' }).innerText).toBe('保留的备注');
    fireEvent.click(screen.getByRole('button', { name: '确认提交' }));
    expect(await screen.findByText('请选择通过或不涉及，或填写未通过原因')).toBeTruthy();
    expect(mocks.save).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '保存草稿' }));
    await waitFor(() => expect(mocks.save).toHaveBeenCalledTimes(1));
    await screen.findByText('草稿已保存');
    expect(mocks.save.mock.calls[0][0].content.checklistResults.one).toEqual({ passed: null, notApplicable: false, remark: '保留的备注' });
    expect(selected.checked).toBe(false);
    expect(other.checked).toBe(false);
    fireEvent.click(selected);
    expect(screen.queryByText('请选择通过或不涉及，或填写未通过原因')).toBeNull();
});

it('opens submitted results as a document and retains editing access for the assignee', () => {
    const saved = report('test', [], 1);
    saved.content.checklist.groups = [{ id: 'group', title: '流程', items: [{ id: 'one', text: '入口正确', sortOrder: 1 }] }];
    saved.content.checklistResults = { one: { passed: null, notApplicable: true, remark: '只涉及移动端\nWeb 已独立验收' } };
    mocks.query.data = saved;
    render(workspace());
    expect(screen.queryByRole('radio')).toBeNull();
    expect(screen.getByText('不涉及')).toBeTruthy();
    expect(screen.getByRole('textbox', { name: '备注' }).innerText).toBe(saved.content.checklistResults.one.remark);
    fireEvent.click(screen.getByRole('button', { name: '编辑报告' }));
    expect((screen.getByRole('radio', { name: '不涉及' }) as HTMLInputElement).checked).toBe(true);
});

it('keeps an unsaved report open on draft-save failure and closes after a successful retry', async () => {
    mocks.query.data = report('test');
    const back = vi.fn();
    render(<AcceptanceReportView requirement={requirement} workItem={workItem} onBack={back} />);
    const field = screen.getByRole('textbox', { name: '验收环境' }) as HTMLInputElement;
    fireEvent.change(field, { target: { value: 'v2' } });
    const close = screen.getByRole('button', { name: '关闭验收文档' });
    fireEvent.click(close);
    mocks.save.mockRejectedValueOnce(new Error('network'));
    fireEvent.click(screen.getByRole('button', { name: '保存草稿并关闭' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(back).not.toHaveBeenCalled();
    expect(field.value).toBe('v2');
    fireEvent.click(close);
    fireEvent.click(screen.getByRole('button', { name: '保存草稿并关闭' }));
    await waitFor(() => expect(back).toHaveBeenCalledOnce());
    expect(mocks.save.mock.calls[1][0]).toMatchObject({ content: { basicInfo: { acceptanceEnvironment: 'v2' } }, submit: false });
});


it('原PD验收文档只读取当前报告，不请求冻结历史或显示版本及冻结查看入口', async () => {
    useCurrentUserStore.setState({ user: { userId: 'reviewer', username: '复核人', user_key: 'reviewer', roles: [], is_super_admin: false } });
    mocks.query.data = report('test', ['bug-a'], 9);
    mocks.context.mockResolvedValue({ snapshots: [{ id: 'old-version' }] });
    const item = { ...workItem, assigneeUserId: 'new-pd', assigneeName: '当前PD', status: 'in_progress' } as WorkItem;
    const view = render(workspace(item));
    await screen.findByText('当前PD');
    expect(screen.queryByRole('combobox', { name: '报告版本' })).toBeNull();
    expect(screen.queryByRole('button', { name: /冻结报告/ })).toBeNull();
    expect(mocks.context).not.toHaveBeenCalled();
    expect(mocks.snapshot).not.toHaveBeenCalled();
    expect(mocks.queryCall).toHaveBeenLastCalledWith('work-1', true);
    expect(view.container.querySelector('.acceptance-basic-info-table')).toBeTruthy();
    // 已提交报告先以文档只读打开，经办人点「编辑报告」后才可保存草稿。
    fireEvent.click(screen.getByRole('button', { name: '编辑报告' }));
    fireEvent.click(screen.getByRole('button', { name: '保存草稿' }));
    await waitFor(() => expect(mocks.save).toHaveBeenCalledOnce());
    expect(mocks.save.mock.calls[0][0].expectedVersion).toBe(9);
});

it('已完成PD任务保留当前提交报告的只读状态，不加载或提供冻结报告入口', async () => {
    mocks.query.data = report('test', [], 3);
    render(workspace({ ...workItem, status: 'completed' } as WorkItem));
    await screen.findByText('当前任务已完成，验收报告仅可查看。');
    expect(screen.queryByRole('button', { name: '保存草稿' })).toBeNull();
    expect(screen.queryByRole('button', { name: '确认提交' })).toBeNull();
    expect(screen.queryByRole('combobox', { name: '报告版本' })).toBeNull();
    expect(mocks.context).not.toHaveBeenCalled();
    expect(mocks.snapshot).not.toHaveBeenCalled();
});
