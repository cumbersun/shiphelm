export interface AcceptorOption {
    value: string;
    label: string;
    avatarUrl?: string;
}

export function rememberAcceptorOption(
    users: AcceptorOption[],
    selected: { label?: string; userId?: string; avatarUrl?: string },
    previous: AcceptorOption | null,
    fallback?: AcceptorOption | null,
): AcceptorOption | null {
    const label = selected.label?.trim() ?? '';
    const userId = selected.userId?.trim() ?? '';
    const storedAvatar = selected.avatarUrl?.trim() || undefined;
    if (!label && !userId) return null;
    const matches = (option: AcceptorOption | null | undefined) => Boolean(
        option && ((userId && option.value === userId) || (!userId && label && option.label === label)),
    );
    const live = (userId ? users.find((option) => option.value === userId) : users.find((option) => option.label === label))
        ?? (matches(fallback) ? fallback : null);
    const base = matches(previous) ? previous : null;
    return {
        value: live?.value || base?.value || userId || label,
        label: live?.label || label || base?.label || userId,
        avatarUrl: live?.avatarUrl || base?.avatarUrl || storedAvatar,
    };
}

export function buildAcceptorOptions(
    users: AcceptorOption[],
    selectedLabel: string,
    searching: boolean,
    selectedFallback?: AcceptorOption | null,
): AcceptorOption[] {
    if (searching) return users;
    const selected = selectedLabel.trim();
    if (!selected) return users;
    const index = users.findIndex((option) => option.label === selected);
    if (index === 0) return users;
    if (index > 0) {
        const next = users.slice();
        const [match] = next.splice(index, 1);
        next.unshift(match);
        return next;
    }
    const fallback = selectedFallback?.label === selected
        ? selectedFallback
        : { value: selected, label: selected };
    return [fallback, ...users];
}
