let entry: { badge_id?: string; entry: string; at: number } | undefined;
export function markNoticeEntry(badge_id?: string) {
    entry = { badge_id, entry: 'sidebar', at: Date.now() };
}
export function consumeNoticeEntry() {
    const current = entry;
    entry = undefined;
    return current && Date.now() - current.at < 30_000 ? { entry: current.entry, badge_id: current.badge_id } : { entry: 'direct' };
}
