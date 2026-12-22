export interface GroupBusinessNode {
    id: string;
    name: string;
    status: string;
    children?: Array<{ id: string; name: string; status: string }>;
}

export interface GroupBusinessCascaderOption {
    value: string;
    label: string;
    title?: string;
    nonSelectable?: boolean;
    children?: GroupBusinessCascaderOption[];
}

export interface GroupBusinessBindingLabel {
    businessId: string;
    businessName?: string;
    parentBusinessName?: string;
}

function activeChildren(node: GroupBusinessNode | undefined) {
    return (node?.children ?? []).filter((child) => child.status === 'ACTIVE');
}

export function groupBusinessCascaderOptions(lines: GroupBusinessNode[]): GroupBusinessCascaderOption[] {
    return lines
        .filter((parent) => parent.status === 'ACTIVE')
        .map((parent) => {
            const children = activeChildren(parent);
            if (children.length === 0) {
                return { value: parent.id, label: parent.name, title: parent.name };
            }
            return {
                value: parent.id,
                label: parent.name,
                title: parent.name,
                nonSelectable: true,
                children: children.map((child) => ({
                    value: child.id,
                    label: child.name,
                    title: `${parent.name} / ${child.name}`,
                })),
            };
        });
}

export function expandGroupBusinessBindingIds(storedIds: string[], lines: GroupBusinessNode[]): string[] {
    const options = groupBusinessCascaderOptions(lines);
    const byId = new Map(options.map((option) => [option.value, option]));
    const leafIds = new Set(options.flatMap((option) => (
        option.children?.map((child) => child.value) ?? [option.value]
    )));
    const seen = new Set<string>();
    const expanded: string[] = [];
    const push = (id: string) => {
        const normalized = id.trim();
        if (!normalized || seen.has(normalized)) return;
        seen.add(normalized);
        expanded.push(normalized);
    };
    for (const id of storedIds) {
        const normalized = id.trim();
        const children = byId.get(normalized)?.children;
        if (children?.length) {
            children.forEach((child) => push(child.value));
            continue;
        }
        if (leafIds.has(normalized)) push(normalized);
    }
    return expanded;
}

export function formatGroupBusinessBindingLabel(binding: GroupBusinessBindingLabel): string {
    const name = binding.businessName?.trim() || binding.businessId;
    const parentName = binding.parentBusinessName?.trim();
    return parentName ? `${parentName} / ${name}` : name;
}
