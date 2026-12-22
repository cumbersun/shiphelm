import { describe, expect, it } from 'vitest';
import { businessDropdownPlacement, businessPanelWidth, syncBusinessSelection } from './taskDeliveryBusinessFilter';

const tree = [{ value: 's', label: '空间', children: [{ value: 'a', label: 'A', children: [{ value: 'b', label: 'B' }] }] }];

describe('business selection', () => {
    const businesses = [{ value: 'space', label: '空间', nonSelectable: true, children: [
        { value: 'rdj', label: 'RDJ', children: [{ value: 'earn', label: '理财', children: [{ value: 'fixed', label: '定期' }] }] },
        { value: 'sec', label: 'SEC' },
    ] }];

    it('clears every descendant when a parent business is deselected', () => {
        expect(syncBusinessSelection(businesses, ['earn', 'rdj', 'fixed', 'sec'], ['earn', 'fixed', 'sec'])).toEqual(['sec']);
    });

    it('keeps children when only a child or an unrelated business changes', () => {
        expect(syncBusinessSelection(businesses, ['rdj', 'earn'], ['rdj'])).toEqual(['rdj']);
        expect(syncBusinessSelection(businesses, ['rdj', 'earn'], ['rdj', 'earn', 'sec'])).toEqual(['rdj', 'earn', 'sec']);
    });
});

describe('business dropdown placement', () => {
    it('measures the panel at its deepest level', () => {
        expect(businessPanelWidth(tree)).toBe(674);
        expect(businessPanelWidth([])).toBe(192);
    });

    it('grows leftward when the page has room on the left', () => {
        expect(businessDropdownPlacement({ left: 705, right: 905 }, { left: 200, right: 1280 }, 674)).toEqual({ position: 'bottom-end', maxWidth: 697 });
    });

    it('caps the panel inside the page instead of covering the menu', () => {
        expect(businessDropdownPlacement({ left: 664, right: 864 }, { left: 304, right: 1024 }, 674)).toEqual({ position: 'bottom-end', maxWidth: 552 });
    });

    it('grows rightward when the control sits near the left edge', () => {
        expect(businessDropdownPlacement({ left: 224, right: 424 }, { left: 200, right: 774 }, 674)).toEqual({ position: 'bottom-start', maxWidth: 542 });
    });
});
