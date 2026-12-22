import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeAll, expect, it, vi } from 'vitest';
import { ThemeProvider } from '@gate/gate-ui';
import { AdvancedFilterBuilder } from '@/components/advanced-entity/AdvancedFilterBuilder';
import type { QueryPlatformSchema } from '@/api/queryPlatformApi';
import type { FilterGroup } from '@/components/advanced-entity/advancedEntityTypes';
import { loadQueryEntityMetadata } from '../requirementManagementQueryAdapter';

// Exercise the real dropdown; stub HTTP and observer visibility at the jsdom boundary.
vi.unmock('@gate/gate-ui');
vi.mock('@/ui', () => ({ CascaderSelect: () => null, MultiCascaderSelect: () => null, PopupMenu: () => null }));

beforeAll(() => {
    Object.defineProperty(window, 'matchMedia', { configurable: true, value: () => ({
        matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {},
    }) });
    HTMLElement.prototype.scrollIntoView = () => {};
    vi.stubGlobal('IntersectionObserver', class {
        private root: Element | null;
        private onScroll: () => void;
        constructor(callback: IntersectionObserverCallback, options?: IntersectionObserverInit) {
            this.root = options?.root instanceof Element ? options.root : null;
            this.onScroll = () => callback([{ isIntersecting: true } as IntersectionObserverEntry], this as unknown as IntersectionObserver);
        }
        observe() { this.root?.addEventListener('scroll', this.onScroll); }
        unobserve() { this.disconnect(); }
        disconnect() { this.root?.removeEventListener('scroll', this.onScroll); }
    });
});

const schema: QueryPlatformSchema = {
    entity: 'bug',
    fieldGroups: [{
        dataType: 'enum', displayName: '选择', fields: [{
            key: 'requirement', label: '关联需求', dataType: 'enum',
            capability: { filterable: true, filterUIVisible: true, operators: [{ operator: 'equals' }, { operator: 'in' }] },
            valueProvider: {
                endpoint: '/api/requirements?title={title}',
                optionMapping: { listPath: '$.data.list[*]', valuePath: 'id', displayNamePath: 'title' },
            },
        }],
    }],
};

it.each(['eq', 'in'] as const)('loads the second requirement page on scroll and selects its result (%s)', async (operator) => {
    const fetchOptions = vi.fn(async (endpoint: string) => {
        const page = Number(new URL(endpoint, 'http://localhost').searchParams.get('page') || 1);
        return {
            list: Array.from({ length: 10 }, (_, index) => ({
                id: `req-${(page - 1) * 10 + index + 1}`,
                title: `关联需求 ${(page - 1) * 10 + index + 1}`,
            })),
            page, pageSize: 10, total: 20, hasMore: page < 2,
        };
    });
    const metadata = await loadQueryEntityMetadata('bug', 'space-a', {
        fetchSchema: async () => schema, fetchOptions, fetchUsers: async () => ({ list: [], total: 0 }),
    });
    const filter: FilterGroup = {
        type: 'group', logic: 'and', children: [{ type: 'condition', field: 'requirement', op: operator }],
    };
    const onChange = vi.fn();
    render(<ThemeProvider><AdvancedFilterBuilder fields={metadata.fields} value={filter} onChange={onChange} loadFieldOptions={metadata.loadFieldOptions} /></ThemeProvider>);
    fireEvent.click(screen.getByPlaceholderText('请选择目标值'));
    await screen.findByRole('option', { name: '关联需求 10' });
    fireEvent.scroll(screen.getByRole('listbox'), { target: { scrollTop: 500 } });
    await waitFor(() => expect(fetchOptions.mock.calls.some(([endpoint]) => new URL(endpoint, 'http://localhost').searchParams.get('page') === '2')).toBe(true));
    await screen.findByRole('option', { name: '关联需求 11' });
    fireEvent.scroll(screen.getByRole('listbox'), { target: { scrollTop: 900 } });
    expect(fetchOptions).toHaveBeenCalledTimes(2);
    fireEvent.click(screen.getByRole('option', { name: '关联需求 11' }));
    expect(onChange).toHaveBeenLastCalledWith({
        ...filter, children: [{ type: 'condition', field: 'requirement', op: operator, value: operator === 'eq' ? 'req-11' : ['req-11'], dicts: { 'req-11': '关联需求 11' } }],
    });
});

it.each(['eq', 'in'] as const)('starts a new search at page one, appends its next page and restores cached options on clear (%s)', async (operator) => {
    const fetchOptions = vi.fn(async (endpoint: string) => {
        const url = new URL(endpoint, 'http://localhost');
        const keyword = url.searchParams.get('title') || '默认需求';
        const page = Number(url.searchParams.get('page') || 1);
        return {
            list: Array.from({ length: 10 }, (_, index) => ({
                id: `${keyword}-${(page - 1) * 10 + index + 1}`,
                title: `${keyword} ${(page - 1) * 10 + index + 1}`,
            })),
            page, pageSize: 10, total: 20, hasMore: page < 2,
        };
    });
    const metadata = await loadQueryEntityMetadata('bug', 'space-a', {
        fetchSchema: async () => schema, fetchOptions, fetchUsers: async () => ({ list: [], total: 0 }),
    });
    const filter: FilterGroup = {
        type: 'group', logic: 'and', children: [{ type: 'condition', field: 'requirement', op: operator }],
    };
    const onChange = vi.fn();
    render(<ThemeProvider><AdvancedFilterBuilder fields={metadata.fields} value={filter} onChange={onChange} loadFieldOptions={metadata.loadFieldOptions} /></ThemeProvider>);
    fireEvent.click(screen.getByPlaceholderText('请选择目标值'));
    await screen.findByRole('option', { name: '默认需求 10' });
    fireEvent.scroll(screen.getByRole('listbox'), { target: { scrollTop: 500 } });
    await screen.findByRole('option', { name: '默认需求 11' });
    // Gate renders Web and H5 search inputs with shared state; CSS is disabled in jsdom.
    fireEvent.change(within(screen.getByRole('listbox').parentElement!).getAllByPlaceholderText('搜索目标值')[0], { target: { value: '闲钱宝' } });
    await screen.findByRole('option', { name: '闲钱宝 1' });
    expect(screen.queryByRole('option', { name: '默认需求 11' })).toBeNull();
    fireEvent.scroll(screen.getByRole('listbox'), { target: { scrollTop: 500 } });
    await screen.findByRole('option', { name: '闲钱宝 11' });
    fireEvent.change(within(screen.getByRole('listbox').parentElement!).getAllByPlaceholderText('搜索目标值')[0], { target: { value: '' } });
    await screen.findByRole('option', { name: '默认需求 11' });
    expect(screen.queryByRole('option', { name: '闲钱宝 11' })).toBeNull();
    expect(fetchOptions.mock.calls.map(([endpoint]) => {
        const url = new URL(endpoint, 'http://localhost');
        return [url.searchParams.get('title'), url.searchParams.get('page') || '1'];
    })).toEqual([['', '1'], ['', '2'], ['闲钱宝', '1'], ['闲钱宝', '2']]);
});
