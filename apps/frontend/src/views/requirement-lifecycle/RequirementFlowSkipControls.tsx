import { Radio } from '@gate/gate-ui';
import type { RequirementDevelopmentFlow } from '@/types/requirementWorkflow';
import type { FlowSkipControlCard } from './flowSkipControls';

export function RequirementFlowSkipControls({ cards, developmentFlow, disabled, onToggle, onToggleDevelopmentFlow }: {
    cards: readonly FlowSkipControlCard[];
    developmentFlow?: RequirementDevelopmentFlow;
    disabled: boolean;
    onToggle: (cardId: string, nextSkip: boolean) => void;
    onToggleDevelopmentFlow?: (nextSkip: boolean) => void;
}) {
    if (cards.length === 0 && !developmentFlow) return null;

    return (
        <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-2">
            {developmentFlow && (
                <Radio
                    label="是否跳过研发流程"
                    checked={developmentFlow.skipped}
                    disabled={disabled || !developmentFlow.canToggle}
                    size={12}
                    textSize={12}
                    gap={6}
                    onClick={() => {
                        if (!disabled && developmentFlow.canToggle) onToggleDevelopmentFlow?.(!developmentFlow.skipped);
                    }}
                    onChange={() => {}}
                />
            )}
            {cards.map((card) => {
                const heldByGroup = developmentFlow?.skippedCardIds?.includes(card.id) === true;
                return (
                    <Radio
                        key={card.id}
                        label={`是否跳过${card.title}`}
                        checked={heldByGroup || card.status === 'skipped'}
                        disabled={disabled || heldByGroup}
                        size={12}
                        textSize={12}
                        gap={6}
                        onClick={() => {
                            if (!disabled && !heldByGroup) onToggle(card.id, card.status !== 'skipped');
                        }}
                        // 点击已选项也可恢复节点；状态始终由需求缓存驱动。
                        onChange={() => {}}
                    />
                );
            })}
        </div>
    );
}
