/**
 * @file src/components/advanced-entity/viewGroupFieldModel.ts
 * @module query-views
 * @description 视图分组字段分类与展示名，供字段选择和详情组头复用。
 * @owner hankin
 */
export function getViewGroupScope(key: string, source: string) {
    const scope = /^view_(task|bug|project)__/.exec(key)?.[1];
    return scope === 'task' ? '任务' : scope === 'bug' ? 'BUG' : scope === 'project' ? '项目' : source;
}
export function getViewGroupFieldLabel(key: string, label: string, source: string) {
    const scope = getViewGroupScope(key, source);
    return scope === source ? label : `${label}/${scope}`;
}
