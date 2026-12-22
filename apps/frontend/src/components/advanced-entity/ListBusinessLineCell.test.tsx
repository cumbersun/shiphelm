import { render, screen, fireEvent } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { ListBusinessLineCell } from './ListBusinessLineCell';
import { businessDisplayValues, mapListBusinessValues } from './listBusinessValues';
import { mapQueryProjectRow, mapQueryBugRow } from '@/views/project-space/legacyEntityQueryAdapter';

afterEach(() => vi.restoreAllMocks());
const columns = [{ key: 'collaborator_business', label: '协作业务线', jsonPath: '$.businessIds[*]', dictKey: 'businesses' }];
const item = { id: 'row', businessIds: ['a', 'b', 'a', 'missing'] };
const dicts = { businesses: { a: '业务、线', b: '业务、线' } };

it('project and BUG adapters retain business identities, punctuation and unavailable labels', () => {
    const expected = [{ id: 'a', label: '业务、线' }, { id: 'b', label: '业务、线' }, { id: 'missing', label: '业务线不可用' }];
    expect(mapQueryProjectRow(item, columns, dicts).queryBusinessValues.collaborator_business).toEqual(expected);
    expect(mapQueryBugRow(item, [], columns, dicts).queryBusinessValues.collaborator_business).toEqual(expected);
    expect(mapListBusinessValues({ businesses: [{ businessType: 'LEAD', businessId: 'a' }] }, [
        { key: 'lead_business', label: '主导业务线', jsonPath: '$.businesses[businessType=LEAD].businessId', dictKey: 'businesses' },
    ], dicts).lead_business).toEqual([expected[0]]);
    expect(businessDisplayValues(null)).toEqual([]);
});

it('uses the requirements neutral overflow preview and isolates it from row navigation', async () => {
    const row = vi.fn();
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(90);
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
        return { width: this.hasAttribute('data-measure-count') ? 24 : 60, height: 24, x: 0, y: 0, top: 0, left: 0, right: 60, bottom: 24, toJSON() {} };
    });
    const { container } = render(<div onClick={row}><ListBusinessLineCell label="协作业务线" values={businessDisplayValues(['a', 'b'], { a: '平台', b: '工具' })} /></div>);
    expect(container.querySelector('.requirement-business-tag')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '查看全部协作业务线，共 2 项' }));
    expect((await screen.findByRole('list', { name: '全部协作业务线' })).textContent).toBe('平台工具');
    expect(row).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '关闭协作业务线浮层' }));
    expect(row).not.toHaveBeenCalled();
});

it('deduplicates directory business identities without merging equal names', async () => {
    const values = [{ id: 'a', label: '同名业务线' }, { id: 'a', label: '同名业务线' }, { id: 'b', label: '同名业务线' }];
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(40);
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({ width: 80, height: 24, x: 0, y: 0, top: 0, left: 0, right: 80, bottom: 24, toJSON() {} });
    render(<ListBusinessLineCell values={values} label="群组业务线" />);
    fireEvent.click(screen.getByRole('button', { name: '查看全部群组业务线，共 2 项' }));
    const list = await screen.findByRole('list', { name: '全部群组业务线' });
    expect(list.children).toHaveLength(2);
    expect(list.textContent).toBe('同名业务线同名业务线');
    expect(values).toHaveLength(3);
});
