/**
 * ask_user_input 澄清/确认卡的 Abee 风格渲染。单面板、无分步 sheet、无逐题跳过、
 * 无自定义文本兜底——按"用最简单的实现"只做 limen webui 参考实现里最核心的交互：
 * 每题选/填 → 一次性提交，或整体取消。
 */
import { useMemo, useState } from 'react';
import { IconCheck } from '@/ui/icons';
import type { ClarificationAnswer, ClarificationCardPayload, ClarificationQuestion } from '@/utils/limenInterrupt';
import { AgentCardButton } from './AgentCardButton';
import { agentCardClassNames, type AgentCardClassNames, type AgentCardVariant } from './agentCardStyles';

export type ClarificationCardProps = {
    payload: ClarificationCardPayload;
    disabled: boolean;
    onSubmit: (answers: ClarificationAnswer[]) => void;
    onDismiss: () => void;
    /**
     * 外观。`overlay` 是 Codrive Agent 浮层里的原样式；
     * `moments` 按动态区设计稿（Figma 6138-282107）走。
     */
    variant?: AgentCardVariant;
};

function QuestionField({
    question,
    value,
    disabled,
    style,
    onChange,
}: {
    question: ClarificationQuestion;
    value: ClarificationAnswer;
    disabled: boolean;
    style: AgentCardClassNames;
    onChange: (next: ClarificationAnswer) => void;
}) {
    if (question.type === 'text_input') {
        return (
            <input
                type="text"
                disabled={disabled}
                value={value.text ?? ''}
                placeholder={question.placeholder || '输入你的回答'}
                onChange={(e) => onChange({ ...value, text: e.target.value })}
                className={style.textInput}
            />
        );
    }

    const options = question.options ?? [];
    const selected = value.selected ?? [];
    const isMulti = question.type === 'multi_select';

    return (
        <div className="flex flex-wrap gap-1.5">
            {options.map((opt) => {
                const active = selected.includes(opt);
                return (
                    <button
                        key={opt}
                        type="button"
                        disabled={disabled}
                        onClick={() => {
                            if (isMulti) {
                                const next = active ? selected.filter((s) => s !== opt) : [...selected, opt];
                                onChange({ ...value, selected: next });
                            } else {
                                onChange({ ...value, selected: [opt] });
                            }
                        }}
                        className={style.optionButton(active)}
                    >
                        {active && <IconCheck size={10} stroke={2} aria-hidden />}
                        {opt}
                    </button>
                );
            })}
        </div>
    );
}

export function ClarificationCard({ payload, disabled, onSubmit, onDismiss, variant = 'overlay' }: ClarificationCardProps) {
    const style = agentCardClassNames(variant);
    const initial = useMemo<Record<string, ClarificationAnswer>>(
        () => Object.fromEntries(payload.questions.map((q) => [q.question, { question: q.question }])),
        [payload.card_id],
    );
    const [answers, setAnswers] = useState<Record<string, ClarificationAnswer>>(initial);

    // T49（BUG-1773）：契约（ClarificationQuestion）没有"可选/必填"字段，模型只能在问题文本里
    // 用"（可选，不指定则逐条推断）"这类说明表达可选——这里不解析那段文本（脆），干脆不再拦截：
    // formatClarificationAnswersToQA 本来就把未作答统一写成 "[No preference]" 回给模型，
    // 每题空着提交是这个组件自己早就设计好要接住的合法路径，canSubmit 不该反过来比它更严。
    const canSubmit = true;

    return (
        <div
            data-block="clarification-card"
            className={style.card}
        >
            {payload.context && (
                <div className={style.subtitle}>{payload.context}</div>
            )}
            <div className={style.questionList}>
                {payload.questions.map((q) => (
                    <div key={q.question} className={style.questionItem}>
                        <div className={style.questionLabel}>{q.question}</div>
                        <QuestionField
                            question={q}
                            disabled={disabled}
                            style={style}
                            value={answers[q.question] ?? { question: q.question }}
                            onChange={(next) => setAnswers((prev) => ({ ...prev, [q.question]: next }))}
                        />
                    </div>
                ))}
            </div>
            <div className={`${style.actions} justify-end`}>
                <AgentCardButton disabled={disabled} style={style} tone="secondary" variant={variant} onClick={onDismiss}>
                    取消
                </AgentCardButton>
                <AgentCardButton
                    disabled={disabled || !canSubmit}
                    style={style}
                    tone="primary"
                    variant={variant}
                    onClick={() => onSubmit(Object.values(answers))}
                >
                    确认
                </AgentCardButton>
            </div>
        </div>
    );
}
