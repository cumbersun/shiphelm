import { act, renderHook } from '@testing-library/react';
import { beforeEach, expect, it } from 'vitest';
import { useLocalListColumns } from './useLocalListColumns';
import { SCHEDULE_VIEW_COLUMNS, SCHEDULE_VIEW_DEFAULT_COLUMNS } from '@/views/project-space/resource-calendar/viewListColumnConfig';

beforeEach(() => localStorage.clear());
it('restores calendar column preferences and isolates them by space and user', () => {
    const useColumns = ({ spaceId = 'a', currentUserId = 'u' }) => useLocalListColumns({
        entity: 'resource-calendar', spaceId, currentUserId, viewId: 'view-list',
    }, SCHEDULE_VIEW_COLUMNS, SCHEDULE_VIEW_DEFAULT_COLUMNS);
    const first = renderHook(useColumns, { initialProps: { spaceId: 'a', currentUserId: 'u' } });
    act(() => first.result.current[1]({ ...first.result.current[0], visible: ['name', 'createdAt'], order: ['name', 'createdAt', 'creator', 'visibility'] }));
    first.unmount();
    const second = renderHook(useColumns, { initialProps: { spaceId: 'a', currentUserId: 'u' } });
    expect(second.result.current[0].visible).toEqual(['name', 'createdAt']);
    expect(second.result.current[0].order).toEqual(['name', 'createdAt', 'creator', 'visibility']);
    second.rerender({ spaceId: 'b', currentUserId: 'u' });
    expect(second.result.current[0].visible).toEqual(SCHEDULE_VIEW_DEFAULT_COLUMNS.visible);
    second.rerender({ spaceId: 'a', currentUserId: 'another' });
    expect(second.result.current[0].visible).toEqual(SCHEDULE_VIEW_DEFAULT_COLUMNS.visible);
    second.rerender({ spaceId: 'a', currentUserId: 'u' });
    expect(second.result.current[0].visible).toEqual(['name', 'createdAt']);
});
