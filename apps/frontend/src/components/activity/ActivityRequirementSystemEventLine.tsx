import type { ActivityDisplaySnapshot, ActivityTimelineItem } from '@/api/activityApi';
import { Tag } from '@/ui/Tag';
import { isFinalizedArtifactLink, resolveFinalizedArtifactFromActivityItem } from './activityArtifactPreview';
import { ActivityInlineAttachmentIcon, ActivityInlineLinkIcon } from './activityInlineIcons';
import { ActivitySystemEventRow, SYSTEM_EVENT_CHIP_TEXT, SystemEventValueChip } from './activitySystemEventShared';
import { ActivityAcceptanceEventAction, isProductAcceptanceEvent } from './ActivityAcceptanceEventAction';

const REQUIREMENT_STATUS_LABEL: Record<string, string> = {
    active: '进行中',
    in_progress: '进行中',
    done: '已完成',
    completed: '已完成',
    terminated: '已终止',
    ended: '已结束',
};

function resolveRequirementChipDisplay(value: ActivityDisplaySnapshot) {
    if (value.type !== 'status') return value.display;
    const mapped = REQUIREMENT_STATUS_LABEL[String(value.raw ?? value.display).trim().toLowerCase()];
    return mapped || value.display;
}

const REQUIREMENT_NODE_FLOW_EVENT_PREFIX = 'requirement_node_';

function RequirementNodeNameChip({ value }: { value: ActivityDisplaySnapshot }) {
    const display = resolveRequirementChipDisplay(value);

    return (
        <span className={`activity-event__status activity-event__status--node inline-flex max-w-full items-center gap-1 ${SYSTEM_EVENT_CHIP_TEXT}`} data-node-id="3244:281859">
            <span
                aria-hidden
                className="size-1.5 shrink-0 rounded-full bg-[var(--codrive-v5-tag-status-success,#288F30)]"
                data-node-id="3244:281860"
                data-requirement-node-flow-marker="true"
            />
            <span className="truncate" data-node-id="3244:281861">{display}</span>
        </span>
    );
}

function RequirementSystemEventChip({ markNodeName, value }: { markNodeName: boolean; value?: ActivityDisplaySnapshot | null }) {
    if (markNodeName && value?.display && value.type === 'text') {
        return <RequirementNodeNameChip value={value} />;
    }
    return <SystemEventValueChip resolveDisplay={resolveRequirementChipDisplay} value={value} />;
}

/** 需求详情动态区系统日志行。Figma 1130:92345 / 2577:282061 / 1132:94581 */
export function ActivityRequirementSystemEventLine({
    item,
    onPreviewArtifact,
}: {
    item: ActivityTimelineItem;
    onPreviewArtifact?: (item: ActivityTimelineItem) => void;
}) {
    const markNodeName = item.eventType?.startsWith(REQUIREMENT_NODE_FLOW_EVENT_PREFIX) ?? false;
    const finalizedArtifact = resolveFinalizedArtifactFromActivityItem(item);
    const finalizedArtifactIsLink = finalizedArtifact ? isFinalizedArtifactLink(finalizedArtifact) : false;

    return (
        <ActivitySystemEventRow
            dataNodeId="1130:92345"
            item={item}
            renderAction={isProductAcceptanceEvent(item) ? verb => <ActivityAcceptanceEventAction item={item} verb={verb} /> : undefined}
            renderChip={(value) => {
                const chip = <RequirementSystemEventChip markNodeName={markNodeName} value={value} />;
                if (!finalizedArtifact || !onPreviewArtifact || value?.display !== finalizedArtifact.fileName) {
                    return chip;
                }
                return (
                    <button
                        type="button"
                        className="activity-event__artifact-action"
                        aria-label={`${finalizedArtifactIsLink ? '打开链接' : '预览'} ${finalizedArtifact.fileName}`}
                        title={`${finalizedArtifactIsLink ? '打开链接' : '预览'} ${finalizedArtifact.fileName}`}
                        onClick={() => onPreviewArtifact(item)}
                    >
                        <Tag
                            variant="status"
                            tone="muted"
                            className="activity-event__artifact-tag"
                            leadingIcon={finalizedArtifactIsLink ? <ActivityInlineLinkIcon /> : <ActivityInlineAttachmentIcon />}
                        >
                            {finalizedArtifact.fileName}
                        </Tag>
                    </button>
                );
            }}
        />
    );
}
