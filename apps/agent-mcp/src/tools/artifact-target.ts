import { z } from 'zod';
export const artifactTarget = z.object({ type: z.enum(['work_item', 'mission', 'bug', 'project']), id: z.string().trim() }).strict();
export const boundArtifactTarget = artifactTarget.extend({ id: z.string() });
export function artifactTargetCollection(type: z.infer<typeof artifactTarget>['type']): string {
    return { work_item: 'work-items', mission: 'missions', bug: 'bugs', project: 'projects' }[type];
}
