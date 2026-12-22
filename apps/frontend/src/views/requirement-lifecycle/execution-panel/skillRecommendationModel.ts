export interface SkillRecommendationPage<T> {
  skills: T[];
}

export function collectLoadedRecommendationSkillIDs<T extends { id: string }>(
  pages: SkillRecommendationPage<T>[] = [],
) {
  return flattenRecommendedSkillPages(pages).map((skill) => skill.id);
}

export function flattenRecommendedSkillPages<T extends { id: string }>(pages: SkillRecommendationPage<T>[] = []) {
  const seen = new Set<string>();
  const skills: T[] = [];
  for (const page of pages) {
    for (const skill of page.skills) {
      if (seen.has(skill.id)) continue;
      seen.add(skill.id);
      skills.push(skill);
    }
  }
  return skills;
}

export function selectionAfterWorkItemChange(
  previousWorkItemId: string | null | undefined,
  nextWorkItemId: string | null | undefined,
  currentSelection: string[],
) {
  return previousWorkItemId === nextWorkItemId ? currentSelection : [];
}

export interface SelectedSkillState<T extends { id: string }> {
  ids: string[];
  snapshots: Record<string, T>;
}

export const DEVELOPMENT_DEFAULT_SKILL_KEYS = [
  'pipeline',
  'coder',
  'qa',
  'audit',
  'architect',
] as const;

export function isDevelopmentExecutionNode(workItem?: { nodeTitle?: string } | null) {
  return workItem?.nodeTitle?.replace(/\s+/g, '') === '需求开发';
}

export function selectedSkillStateForKeys<
  T extends { id: string; skillKey?: string; name?: string },
>(available: T[], skillKeys: readonly string[]): SelectedSkillState<T> {
  const byKey = new Map<string, T>();
  for (const skill of available) {
    const keys = [skill.skillKey, skill.name]
      .map((key) => key?.trim().toLowerCase())
      .filter((key): key is string => Boolean(key));
    for (const key of keys) {
      if (!byKey.has(key)) byKey.set(key, skill);
    }
  }

  const ids: string[] = [];
  const snapshots: Record<string, T> = {};
  for (const rawKey of skillKeys) {
    const skill = byKey.get(rawKey.trim().toLowerCase());
    if (!skill || snapshots[skill.id]) continue;
    ids.push(skill.id);
    snapshots[skill.id] = skill;
  }
  return { ids, snapshots };
}

export function emptySelectedSkillState<T extends { id: string }>(): SelectedSkillState<T> {
  return { ids: [], snapshots: {} };
}

export function toggleSelectedSkill<T extends { id: string }>(
  state: SelectedSkillState<T>,
  skill: T,
): SelectedSkillState<T> {
  if (state.ids.includes(skill.id)) {
    const snapshots = { ...state.snapshots };
    delete snapshots[skill.id];
    return {
      ids: state.ids.filter((id) => id !== skill.id),
      snapshots,
    };
  }
  return {
    ids: [...state.ids, skill.id],
    snapshots: { ...state.snapshots, [skill.id]: skill },
  };
}

export function reconcileSelectedSkills<T extends { id: string }>(
  state: SelectedSkillState<T>,
  available: T[],
): SelectedSkillState<T> {
  const latest = new Map(available.map((skill) => [skill.id, skill]));
  const snapshots: Record<string, T> = {};
  for (const id of state.ids) {
    const skill = latest.get(id) ?? state.snapshots[id];
    if (skill) snapshots[id] = skill;
  }
  return { ids: [...state.ids], snapshots };
}

export function selectedSkillSummaries<T extends { id: string }>(
  state: SelectedSkillState<T>,
  available: T[],
): T[] {
  const latest = new Map(available.map((skill) => [skill.id, skill]));
  return state.ids.reduce<T[]>((skills, id) => {
    const skill = latest.get(id) ?? state.snapshots[id];
    if (skill) skills.push(skill);
    return skills;
  }, []);
}
