import type { WorkItemTag } from '@/types/tag';

export const MAX_CUSTOM_TAGS_PER_ITEM = 10;
export const MAX_HAN_TAG_LENGTH = 10;
export const MAX_NON_HAN_TAG_LENGTH = 20;

const HAN_PATTERN = /\p{Script=Han}/u;

export function normalizeTagDisplayName(value: string): string {
    return value.trim();
}

export function tagNameLookupKey(value: string): string {
    return normalizeTagDisplayName(value).toLowerCase();
}

export function getTagNameValidationError(value: string): string | null {
    const name = normalizeTagDisplayName(value);
    if (!name) return '请输入标签名称';
    const length = Array.from(name).length;
    if (HAN_PATTERN.test(name) && length > MAX_HAN_TAG_LENGTH) {
        return `含中文的标签最多 ${MAX_HAN_TAG_LENGTH} 个字符`;
    }
    if (!HAN_PATTERN.test(name) && length > MAX_NON_HAN_TAG_LENGTH) {
        return `标签最多 ${MAX_NON_HAN_TAG_LENGTH} 个字符`;
    }
    return null;
}

export function countCustomTags(tags: WorkItemTag[]): number {
    return tags.filter((tag) => tag.kind === 'CUSTOM').length;
}

export function findTagByName(tags: WorkItemTag[], name: string): WorkItemTag | undefined {
    const lookupKey = tagNameLookupKey(name);
    if (!lookupKey) return undefined;
    return tags.find((tag) => tagNameLookupKey(tag.name) === lookupKey);
}

export function shouldShowTagAddButton({
    tags,
    candidates,
    candidatesLoading,
}: {
    tags: WorkItemTag[];
    candidates: WorkItemTag[];
    candidatesLoading: boolean;
}): boolean {
    if (candidatesLoading || countCustomTags(tags) < MAX_CUSTOM_TAGS_PER_ITEM) return true;
    const selectedIds = new Set(tags.map((tag) => tag.id));
    return candidates.some((tag) => tag.kind === 'SYSTEM' && !selectedIds.has(tag.id));
}
