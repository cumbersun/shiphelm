export interface SkillOverviewPreparationItem {
    title: string;
    description: string;
}

export function parseSkillOverviewPreparationItem(value: string, fallbackTitle: string): SkillOverviewPreparationItem {
    const text = value.trim();
    const separatorIndex = text.indexOf('｜');
    if (separatorIndex <= 0) {
        return { title: text || fallbackTitle, description: '' };
    }
    const title = text.slice(0, separatorIndex).trim();
    const description = text.slice(separatorIndex + 1).trim();
    return title && description ? { title, description } : { title: text || fallbackTitle, description: '' };
}
