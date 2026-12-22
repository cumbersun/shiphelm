import type { BusinessLineCascaderOption } from '@/api/parentBusinessApi';

export interface BusinessDropdownPlacement {
    position: 'bottom-start' | 'bottom-end';
    maxWidth?: number;
}

interface HorizontalBox {
    left: number;
    right: number;
}

const FIRST_COLUMN_WIDTH = 182;
const COLUMN_WIDTH = 240;
const PANEL_CHROME = 10;
const EDGE_GAP = 8;

function optionDepth(options: readonly BusinessLineCascaderOption[]): number {
    return options.reduce((depth, option) => Math.max(depth, option.children?.length ? optionDepth(option.children) + 1 : 1), 0);
}

/** 展开到最深层级时业务线级联面板的宽度（与 BusinessLineCascader 的列宽保持一致）。 */
export function businessPanelWidth(options: readonly BusinessLineCascaderOption[]): number {
    const depth = Math.max(optionDepth(options), 1);
    return FIRST_COLUMN_WIDTH + (depth - 1) * (COLUMN_WIDTH + 1) + PANEL_CHROME;
}

function findOption(options: readonly BusinessLineCascaderOption[], value: string): BusinessLineCascaderOption | undefined {
    for (const option of options) {
        if (option.value === value) return option;
        const found = option.children?.length ? findOption(option.children, value) : undefined;
        if (found) return found;
    }
    return undefined;
}

function descendantValues(option: BusinessLineCascaderOption): string[] {
    return (option.children ?? []).flatMap((child) => [child.value, ...descendantValues(child)]);
}

/** 取消选中某个业务线时，它的下级业务线一并取消。 */
export function syncBusinessSelection(options: readonly BusinessLineCascaderOption[], previous: readonly string[], next: readonly string[]): string[] {
    const removed = new Set(previous.filter((value) => !next.includes(value))
        .flatMap((value) => {
            const option = findOption(options, value);
            return option ? descendantValues(option) : [];
        }));
    return next.filter((value) => !removed.has(value));
}

/** 左侧放得下最深面板时右对齐向左展开，否则朝空间更大的一侧展开；面板宽度不越过页面内容区。 */
export function businessDropdownPlacement(trigger: HorizontalBox, bounds: HorizontalBox, panelWidth: number): BusinessDropdownPlacement {
    const triggerWidth = trigger.right - trigger.left;
    const leftSpace = trigger.right - bounds.left - EDGE_GAP;
    const rightSpace = bounds.right - trigger.left - EDGE_GAP;
    if (leftSpace >= panelWidth || leftSpace >= rightSpace) return { position: 'bottom-end', maxWidth: Math.max(triggerWidth, leftSpace) };
    return { position: 'bottom-start', maxWidth: Math.max(triggerWidth, rightSpace) };
}
