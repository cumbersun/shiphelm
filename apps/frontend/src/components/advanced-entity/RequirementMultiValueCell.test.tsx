import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it, vi } from 'vitest';
import { RequirementMultiValueCell } from './RequirementMultiValueCell';
import { fitRequirementTags, mapRequirementMultiValues } from './requirementMultiValueModel';
import { requirementBusinessLabel } from '@/views/requirement-lifecycle/requirementBusinessDisplay';

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });

it('retains identity, punctuation and same-name values; missing dictionaries never expose IDs', () => {
    const result = mapRequirementMultiValues({ businessIds: ['a', 'b', 'a', 'missing'], tags: [{ id: 't', name: '名称、含顿号' }], sites: ['JP', 'BS'], relatedRequirementIds: ['r', 'r', 'private'] }, [
        { key: 'collaborator_business', label: '协作业务线', jsonPath: '$.businessIds[*]', dictKey: 'collaborator_business' },
        { key: 'tags', label: '标签', jsonPath: '$.tags[*].id', dictKey: 'tags' },
        { key: 'info_review_sites', label: '所属站点', jsonPath: '$.sites', dictKey: 'info_review_sites' },
        { key: 'related_requirements', label: '关联需求', jsonPath: '$.relatedRequirementIds', dictKey: 'related_requirements' },
    ], { collaborator_business: { a: '同名', b: '同名' }, info_review_sites: { JP: 'JP', BS: 'BS' }, related_requirements: { r: '关联、需求' } });
    expect(result.collaborator_business).toEqual([{ id: 'a', label: '同名' }, { id: 'b', label: '同名' }, { id: 'missing', label: '业务线不可用' }]);
    expect(result.tags).toEqual([{ id: 't', label: '名称、含顿号' }]);
    expect(result.info_review_sites.map(value => value.label)).toEqual(['JP', 'BS']);
    expect(result.related_requirements).toEqual([{ id: 'r', label: '关联、需求' }, { id: 'private', label: '需求不可用' }]);
});

it('fits complete tags after reserving +N and shows all when they fit exactly', () => {
    expect(fitRequirementTags([40, 40, 40], 128, () => 24)).toBe(3);
    expect(fitRequirementTags([40, 40, 40], 112, () => 24)).toBe(2);
    expect(fitRequirementTags([40, 40, 40], 100, () => 24)).toBe(1);
    expect(fitRequirementTags([200, 20], 100, () => 24)).toBe(1);
});

it('all-row mode keeps every selected tag visible even in a narrow field', () => {
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(80);
    const values = Array.from({ length: 12 }, (_, index) => ({ id: String(index), label: `标签 ${index}` }));
    const { container } = render(<RequirementMultiValueCell compact preview rows="all" label="标签" values={values} />);
    expect(container.querySelectorAll('.requirement-multi-inline > .property-tag')).toHaveLength(12);
    expect(container.querySelector('.requirement-multi-inline .requirement-multi-count')).toBeNull();
    expect(screen.queryByRole('dialog')).toBeNull();
});

it('keyboard opens a read-only list, Escape restores focus, and clicks never enter detail', async () => {
    const user = userEvent.setup(); const rowClick = vi.fn(); const parentEscape = vi.fn();
    let width = 112; const callbacks: (() => void)[] = [];
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockImplementation(() => width);
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
        return { width: this.hasAttribute('data-measure-count') ? 24 : 40, height: 24, x: 0, y: 0, top: 0, left: 0, right: 40, bottom: 24, toJSON() {} };
    });
    vi.stubGlobal('ResizeObserver', class { constructor(private cb: () => void) {} observe(target: Element) { if (target.classList.contains('requirement-multi-cell')) callbacks.push(this.cb); } unobserve() {} disconnect() {} });
    render(<div onClick={rowClick} onKeyDown={event => { if (event.key === 'Escape') parentEscape(); }}><RequirementMultiValueCell label="协作业务线" values={['SEC', 'SEO', 'TS'].map(id => ({ id, label: id }))} /></div>);
    const trigger = screen.getByRole('button', { name: '查看全部协作业务线，共 3 项' });
    expect(trigger.textContent).toBe('SECSEO+1');
    await user.tab(); await user.keyboard('{Enter}');
    expect(screen.getByRole('list', { name: '全部协作业务线' }).textContent).toBe('SECSEOTS');
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '关闭协作业务线浮层' }));
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(document.activeElement).toBe(trigger);
    expect(parentEscape).not.toHaveBeenCalled(); expect(rowClick).not.toHaveBeenCalled();
    await user.click(trigger); await user.click(screen.getByRole('button', { name: '关闭协作业务线浮层' }));
    expect(rowClick).not.toHaveBeenCalled();
    act(() => { width = 200; callbacks.forEach(cb => cb()); });
    expect(screen.queryByRole('button')).toBeNull();
    await user.click(screen.getByText('SEC', { selector: '.requirement-multi-inline span' }));
    expect(rowClick).not.toHaveBeenCalled();
});

it('resolves detail names independently of selectable options without exposing IDs', () => {
    expect(requirementBusinessLabel('cross-space', [], { 'cross-space': 'SEC' })).toBe('SEC');
    expect(requirementBusinessLabel('child', [{ value: 'space', label: '空间', nonSelectable: true, children: [{ value: 'child', label: 'SEO' }] }])).toBe('SEO');
    expect(requirementBusinessLabel('missing-id', [])).toBe('业务线不可用');
    expect(requirementBusinessLabel('missing-id', [], undefined, true)).toBe('名称加载中…');
});

it('the real query adapter carries structured values to all three column renderers', async () => {
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(500);
    const { createRequirementManagementQueryAdapter } = await import('@/views/project-space/requirementManagementQueryAdapter');
    const { createRequirementManagementConfig } = await import('@/views/project-space/requirementManagementConfig');
    const columns = [
        { key: 'collaborator_business', label: '协作业务线', jsonPath: '$.businessIds[*]', dictKey: 'collaborator_business' },
        { key: 'tags', label: '标签', jsonPath: '$.tags[*].id', dictKey: 'tags' },
        { key: 'info_review_sites', label: '所属站点', jsonPath: '$.infoReviewSites', dictKey: 'info_review_sites' },
    ];
    const query = createRequirementManagementQueryAdapter([], { search: async () => ({
        entity: 'requirement', items: [{ id: 'r', businessIds: ['b'], tags: [{ id: 't' }], infoReviewSites: ['JP', 'BS'] }],
        dicts: { collaborator_business: { b: '业务、线' }, tags: { t: '安全验收' }, info_review_sites: { JP: 'JP', BS: 'BS' } },
        pagination: { page: 1, pageSize: 20, total: 1, hasMore: false },
    }) }, columns);
    const result = await query({ page: 1, pageSize: 20, config: {} });
    expect(result.list[0].queryMultiValues?.collaborator_business).toEqual([{ id: 'b', label: '业务、线' }]);
    const config = createRequirementManagementConfig({ fields: [], collaboratorOptions: [], loadFieldOptions: async () => [],
        schema: { entity: 'requirement', fieldGroups: [{ dataType: 'enum', displayName: '归属', fields: columns.map(column => ({
            key: column.key, label: column.label, dataType: 'enum', capability: { columnable: true }, columnDisplay: column,
        })) }] },
    });
    const { container } = render(<>{config.columns.map(column => <div key={column.key}>{column.render?.(result.list[0])}</div>)}</>);
    expect([...container.querySelectorAll('.requirement-multi-inline')].map(el => el.textContent)).toEqual(['业务、线', '安全验收', 'JPBS']);
});

it('two-row tags use both rows and reserve the remaining count on the second row', () => {
    expect(fitRequirementTags([60, 60, 60, 60], 124, () => 24, 4, 2)).toBe(4);
    expect(fitRequirementTags([60, 60, 60, 60, 60], 124, () => 24, 4, 2)).toBe(3);
    expect(fitRequirementTags([200, 200, 20], 100, () => 24, 4, 2)).toBe(1);
    expect(fitRequirementTags([200, 20], 100, () => 24, 4, 2)).toBe(2);
});

it('多选属性悬停首个 Tag 即显示全部明细，点击仍进入编辑', async () => {
    const user = userEvent.setup(); const edit = vi.fn();
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(100);
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
        return { width: this.hasAttribute('data-measure-count') ? 24 : 60, height: 20, x: 0, y: 0, top: 0, left: 0, right: 60, bottom: 20, toJSON() {} };
    });
    render(<RequirementMultiValueCell compact label="所属端" onEdit={edit} values={['WEB', 'APP', 'H5'].map(id => ({ id, label: id }))} />);
    const value = screen.getByRole('button', { name: '编辑所属端' });
    await user.hover(value);
    expect((await screen.findByRole('list', { name: '全部所属端' })).textContent).toBe('WEBAPPH5');
    expect(edit).not.toHaveBeenCalled();
    await user.click(value);
    expect(edit).toHaveBeenCalledOnce();
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
});

it('removes by identity without opening the editor or propagating to the row; disabled actions cannot remove', async () => {
    const user = userEvent.setup(); const remove = vi.fn(); const edit = vi.fn(); const row = vi.fn();
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(1);
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({ width: 40 } as DOMRect);
    const values = [{ id: 'a', label: '同名' }, { id: 'b', label: '同名' }];
    const { rerender } = render(<div onClick={row}><RequirementMultiValueCell label="协作业务线" values={values} onEdit={edit} onRemove={remove} /></div>);
    await user.click(screen.getByRole('button', { name: '查看全部协作业务线，共 2 项' }));
    await user.click(screen.getAllByRole('button', { name: '移除协作业务线：同名' })[1]);
    expect(remove).toHaveBeenCalledExactlyOnceWith('b');
    expect(edit).not.toHaveBeenCalled(); expect(row).not.toHaveBeenCalled();
    expect(screen.getByRole('list', { name: '全部协作业务线' })).toBeTruthy();
    rerender(<div onClick={row}><RequirementMultiValueCell label="协作业务线" values={values} onEdit={edit} onRemove={remove} removeDisabled /></div>);
    await user.click(screen.getAllByRole('button', { name: '移除协作业务线：同名' })[0]);
    expect(remove).toHaveBeenCalledTimes(1);
    rerender(<div onClick={row}><RequirementMultiValueCell label="协作业务线" values={values} /></div>);
    expect(screen.queryByRole('button', { name: /移除协作业务线/ })).toBeNull();
});

it('property values delegate clicks to their existing field trigger without a nested editor', async () => {
    const { PropertyValueTags } = await import('@/components/properties/PropertyValueTags');
    const user = userEvent.setup(); const edit = vi.fn();
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(400);
    render(<button type="button" aria-label="编辑所属端" onClick={edit}><PropertyValueTags label="所属端" values={['WEB', 'APP']} /></button>);
    await user.click(screen.getByText('WEB', { selector: '.requirement-multi-inline span' }));
    expect(edit).toHaveBeenCalledOnce();
    expect(screen.getAllByRole('button')).toHaveLength(1);
});

it('previews a single truncated value, supports readonly focus, and suppresses preview during editing', async () => {
    const { PropertyValueTags } = await import('@/components/properties/PropertyValueTags');
    const user = userEvent.setup();
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(80);
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({ width: 240 } as DOMRect);
    const { rerender } = render(<PropertyValueTags label="协作业务线" values={['完整业务线名称']} readOnly />);
    await user.tab();
    expect((await screen.findByRole('list', { name: '全部协作业务线' })).textContent).toBe('完整业务线名称');
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await user.hover(screen.getByLabelText('查看全部协作业务线，共 1 项'));
    expect(await screen.findByRole('dialog')).toBeTruthy();
    rerender(<PropertyValueTags label="协作业务线" values={['完整业务线名称']} readOnly editing />);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
});

it('a separate preview action never edits and never displays a misleading +0', async () => {
    const { PropertyValueTags } = await import('@/components/properties/PropertyValueTags');
    const user = userEvent.setup(); const edit = vi.fn();
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(80);
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({ width: 240 } as DOMRect);
    render(<PropertyValueTags label="协作业务线" values={['完整业务线名称']} onEdit={edit} />);
    const preview = screen.getByRole('button', { name: '查看全部协作业务线，共 1 项' });
    expect(preview.textContent).toBe('…');
    expect(document.querySelector('button button')).toBeNull();
    await user.click(preview);
    expect(await screen.findByRole('list', { name: '全部协作业务线' })).toBeTruthy();
    expect(edit).not.toHaveBeenCalled();
});
