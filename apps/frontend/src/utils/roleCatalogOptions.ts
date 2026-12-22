export interface RoleCatalogOptionSource {
    roleKey?: string;
    roleName?: string;
}

export function buildRoleCatalogOptions(roles: readonly RoleCatalogOptionSource[]) {
    const options = new Map<string, { value: string; label: string }>();
    for (const role of roles) {
        const roleKey = String(role.roleKey ?? '').trim();
        if (!roleKey || options.has(roleKey)) continue;
        const roleName = String(role.roleName ?? '').trim();
        options.set(roleKey, {
            value: roleKey,
            label: roleName && roleName !== roleKey ? `${roleName} (${roleKey})` : roleKey,
        });
    }
    return Array.from(options.values());
}
