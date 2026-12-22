/**
 * @file src/views/project-space/project-manage/detail/tabs/projectRelatedProjectsModel.ts
 * @module project-space/project-manage/detail
 * @description 关联项目弹窗的前端标题筛选模型。
 * @owner miquel-fe
 */
export function filterProjectsByTitle<T extends { name: string }>(projects: T[], keyword: string): T[] {
    const normalizedKeyword = keyword.trim().toLocaleLowerCase();
    if (!normalizedKeyword) return projects;
    return projects.filter((project) => project.name.toLocaleLowerCase().includes(normalizedKeyword));
}
