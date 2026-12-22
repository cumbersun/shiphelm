export type TemplateDetailMode = 'editor' | 'preview' | 'cloneSource';

export function templateDetailVisibilityForMode(mode: TemplateDetailMode) {
    return mode === 'preview' ? 'PUBLIC' : undefined;
}
