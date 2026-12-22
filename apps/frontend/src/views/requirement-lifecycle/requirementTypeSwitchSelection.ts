const typeSwitchSelectionFallbacks: Record<string, string> = {
    需求设计: '新建',
    需求外审: '新建',
    评估排期: '新建',
    预发验证: '测试验证',
};

export function typeSwitchSelectionTitle(previousTitle: string | null | undefined): string {
    const title = previousTitle?.trim() ?? '';
    if (!title) return '';
    return typeSwitchSelectionFallbacks[title] ?? title;
}

export function findTypeSwitchSelectionCard<T extends { title?: string | null; isReview?: boolean }>(
    cards: readonly T[],
    previousTitle: string | null | undefined,
): T | undefined {
    const wanted = typeSwitchSelectionTitle(previousTitle);
    if (!wanted) return undefined;
    return cards.find((card) => !card.isReview && card.title?.trim() === wanted);
}
