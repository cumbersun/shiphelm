import type { ReactNode } from 'react';
import type { CascaderOption } from './CascaderSelect';

function getOptionSearchText(label: ReactNode): string {
    if (typeof label === 'string' || typeof label === 'number') return String(label);
    return '';
}

/** Match every word against the whole path; a matching parent keeps its subtree. */
export function filterCascaderPaths(options: CascaderOption[], keyword: string, parents = ''): CascaderOption[] {
    const words = keyword.trim().toLocaleLowerCase().split(/\s+/).filter(Boolean);
    if (!words.length) return options;
    return options.flatMap(option => {
        const pathText = `${parents} / ${getOptionSearchText(option.label)}`.toLocaleLowerCase();
        if (words.every(word => pathText.includes(word))) return [option];
        const children = filterCascaderPaths(option.children ?? [], keyword, pathText);
        return children.length ? [{ ...option, children }] : [];
    });
}

/** Rebind navigation to the filtered tree so hidden siblings cannot leak into later columns. */
export function resolveCascaderNavigation(options: CascaderOption[], values: string[], expandUnique = false): CascaderOption[] {
    const path: CascaderOption[] = [];
    let siblings = options;
    for (const value of values) {
        const option = siblings.find(item => item.value === value && !item.disabled);
        if (!option) break;
        path.push(option);
        siblings = option.children ?? [];
    }
    while (expandUnique && siblings.length === 1 && siblings[0].children?.length && !siblings[0].disabled) {
        const option = siblings[0];
        path.push(option);
        siblings = option.children ?? [];
    }
    return path;
}

export function filterCascaderOptions(
    options: CascaderOption[],
    keyword: string,
): CascaderOption[] {
    const normalizedKeyword = keyword.trim().toLocaleLowerCase();
    if (!normalizedKeyword) return options;

    return options.flatMap((option) => {
        if (getOptionSearchText(option.label).toLocaleLowerCase().includes(normalizedKeyword)) {
            return [option];
        }
        const children = filterCascaderOptions(option.children ?? [], normalizedKeyword);
        return children.length > 0 ? [{ ...option, children }] : [];
    });
}
