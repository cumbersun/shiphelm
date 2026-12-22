/** Terminal project states, including legacy completed/done aliases. */
export function canAssignRequirementToProject(project: { status: string; deletedAt?: unknown }): boolean {
    return !project.deletedAt && !['closed', 'cancelled', 'terminated', 'completed', 'done']
        .includes(project.status.trim().toLowerCase());
}
