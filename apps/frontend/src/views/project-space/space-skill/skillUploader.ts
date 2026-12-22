export function skillUploaderName(skill: { createdByName?: string; createdBy?: string } | null | undefined) {
    return skill?.createdByName?.trim() || skill?.createdBy?.trim() || '系统上传';
}
