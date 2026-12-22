import { render } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { findSidebarItemByKey } from '@/views/navigation';
import { SidebarMenuItemIcon } from './SidebarMenuItemIcon';

function renderMenuIcon(key: string) {
    const item = findSidebarItemByKey(key)!;
    return render(<SidebarMenuItemIcon itemKey={key} fallback={item.icon} />).container;
}

describe('SidebarMenuItemIcon', () => {
    it('gives task metrics its own icon instead of the data metrics one', () => {
        const taskMetrics = renderMenuIcon('/metrics/tasks');
        const dataMetrics = renderMenuIcon('/metrics');
        expect(taskMetrics.querySelector('.tabler-icon-clipboard-data')).toBeTruthy();
        expect(taskMetrics.innerHTML).not.toBe(dataMetrics.innerHTML);
    });
});
