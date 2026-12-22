import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import { AnimatePresence, motion } from "framer-motion"
import { Check, X } from "@/pages/harness/conversation/icons"

import { Button } from "@/pages/harness/conversation/reused/components/ui/button"
import { Input } from "@/pages/harness/conversation/reused/components/ui/input"
import {
  formatClarificationAnswersToQA,
  type ClarificationAnswer,
} from "@/pages/harness/conversation/reused/core/clarification"
import type { InterruptQuestion } from "./interrupt-router"

const TYPE_ICONS: Record<string, string> = {
  missing_info: "❓",
  ambiguous_requirement: "🤔",
  approach_choice: "🔀",
  risk_confirmation: "⚠️",
  suggestion: "💡",
}

const TYPE_LABELS: Record<string, string> = {
  missing_info: "需要补充信息",
  ambiguous_requirement: "需求确认",
  approach_choice: "方案选择",
  risk_confirmation: "风险确认",
  suggestion: "建议",
}

interface AskUserInputCardProps {
  questions: InterruptQuestion[]
  /** 多轮澄清：提交 Q:/A: 拼接正文（有则使用会话内全页分步面板） */
  onSubmitQA?: (text: string) => void | Promise<void>
  /** 兼容旧 interrupt：传对象或字符串 */
  onSubmit?: (value: unknown) => void
  onDismissCard?: () => void
  onSkip?: () => void
  disabled?: boolean
  /** 只读模式 — 历史回看 */
  readOnly?: boolean
  /** 只读模式下的用户回答 */
  userResponse?: unknown
  /** 澄清类型（可选），有值时渲染类型图标和标签 */
  clarificationType?: string
  /** 背景说明（可选），解释为什么提问 */
  context?: string
}

export function AskUserInputCard({
  questions,
  onSubmitQA,
  onSubmit,
  onDismissCard,
  onSkip,
  disabled,
  readOnly,
  userResponse,
  clarificationType,
  context,
}: AskUserInputCardProps) {
  const [choiceState, setChoiceState] = useState<Record<number, string | string[]>>({})
  const [skippedByIndex, setSkippedByIndex] = useState<Record<number, boolean>>({})
  const [customText, setCustomText] = useState("")
  const [isSubmitting, setIsSubmitting] = useState(false)
  const submittingRef = useRef(false)
  const [step, setStep] = useState(0)

  const useSheet = Boolean(onSubmitQA) && !readOnly

  const questionsFingerprint = useMemo(
    () => questions.map((q) => `${q.type}:${q.question}`).join("\n"),
    [questions],
  )

  useEffect(() => {
    setStep(0)
  }, [questionsFingerprint])

  const skipQuestion = useCallback((index: number) => {
    setSkippedByIndex((prev) => ({ ...prev, [index]: true }))
    setChoiceState((prev) => {
      const next = { ...prev }
      delete next[index]
      return next
    })
  }, [])

  const undoSkipQuestion = useCallback((index: number) => {
    setSkippedByIndex((prev) => {
      const next = { ...prev }
      delete next[index]
      return next
    })
  }, [])

  // 只读模式渲染
  if (readOnly) {
    return <ReadOnlyView questions={questions} userResponse={userResponse} clarificationType={clarificationType} context={context} />
  }

  function updateAnswer(index: number, value: string | string[]) {
    setSkippedByIndex((prev) => {
      if (!prev[index]) return prev
      const next = { ...prev }
      delete next[index]
      return next
    })
    setChoiceState((prev) => ({ ...prev, [index]: value }))
  }

  async function handleSubmit(latestAnswer?: { index: number; value: string | string[] }) {
    if(disabled || submittingRef.current)return
    submittingRef.current=true
    setIsSubmitting(true)
    const builtAnswers: ClarificationAnswer[] = questions.map((q, i) => {
      if (skippedByIndex[i] && latestAnswer?.index !== i) {
        if (q.type === "text_input") return { question: q.question, text: "" }
        return { question: q.question, selected: [] }
      }
      const answer = latestAnswer?.index === i ? latestAnswer.value : choiceState[i]
      if (q.type === "text_input") {
        return { question: q.question, text: typeof answer === "string" ? answer : "" }
      }
      const sel = Array.isArray(answer) ? answer : answer ? [String(answer)] : []
      return { question: q.question, selected: sel }
    })
    const qa = formatClarificationAnswersToQA(questions, builtAnswers)
    if (onSubmitQA) {
      try { await onSubmitQA(qa) } finally { submittingRef.current=false;setIsSubmitting(false) }
    } else if (onSubmit) {
      onSubmit({ answers: builtAnswers })
    }
  }

  function handleDismiss() {
    if(disabled || submittingRef.current)return
    if (onDismissCard) {
      onDismissCard()
    } else {
      onSkip?.()
    }
  }

  async function handleCustomSubmit() {
    if (!customText.trim() || disabled || submittingRef.current) return
    submittingRef.current=true
    setIsSubmitting(true)
    if (onSubmitQA) {
      try { await onSubmitQA(customText.trim()) } finally { submittingRef.current=false;setIsSubmitting(false) }
    } else {
      onSubmit?.(customText.trim())
    }
  }

  useEffect(() => {
    if (!useSheet) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || disabled || isSubmitting) return
      if (onDismissCard) onDismissCard()
      else onSkip?.()
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [useSheet, onDismissCard, onSkip, disabled, isSubmitting])

  const isDisabled = disabled || isSubmitting

  const title =
    (clarificationType && TYPE_LABELS[clarificationType]) ||
    "需要你的选择"

  const lastStep = questions.length - 1
  const safeStep = Math.min(step, Math.max(0, lastStep))
  const q = questions[safeStep]

  if (useSheet) {
    return (
      <motion.div
        role="dialog"
        aria-labelledby="clarification-sheet-title"
        initial={{ opacity: 0, y: 16 }}
        animate={{ opacity: 1, y: 0 }}
        exit={{ opacity: 0, y: 16 }}
        transition={{ duration: 0.22, ease: [0.16, 1, 0.3, 1] }}
        className="overflow-hidden rounded-[20px] border border-border bg-card shadow-[rgba(0,0,0,0.075)_0px_4px_20px_0px,rgba(31,30,29,0.3)_0px_0px_0px_0.5px]"
      >
        <div className="flex items-center justify-between gap-3 px-4 py-2.5">
          <div className="flex min-w-0 items-center gap-2 text-body font-semibold text-foreground">
            {clarificationType && <span className="shrink-0">{TYPE_ICONS[clarificationType] ?? "❓"}</span>}
            <span id="clarification-sheet-title" className="truncate">{title}</span>
            {questions.length > 1 && (
              <span className="text-caption font-normal text-muted-foreground">
                {safeStep + 1}/{questions.length}
              </span>
            )}
          </div>
          <div className="flex shrink-0 items-center gap-1">
            {questions.length > 1 ? (
              <button
                type="button"
                onClick={handleDismiss}
                disabled={isDisabled}
                className="rounded-md px-2 py-1 text-caption text-muted-foreground hover:bg-muted hover:text-foreground disabled:opacity-40"
              >
                跳过全部
              </button>
            ) : null}
            <button
              type="button"
              onClick={handleDismiss}
              disabled={isDisabled}
              className="rounded-md p-1.5 text-muted-foreground hover:bg-muted hover:text-foreground disabled:opacity-40"
              aria-label="关闭"
            >
              <X className="size-4" />
            </button>
          </div>
        </div>
        {context && safeStep === 0 ? (
          <p className="border-t border-border px-4 py-2 text-caption text-muted-foreground">{context}</p>
        ) : null}
        <div className="max-h-[40dvh] overflow-y-auto border-t border-border px-4 py-3">
          <AnimatePresence initial={false} mode="wait">
            <motion.div
              key={safeStep}
              initial={{ opacity: 0, x: 12 }}
              animate={{ opacity: 1, x: 0 }}
              exit={{ opacity: 0, x: -8 }}
              transition={{ duration: 0.15, ease: "easeOut" }}
            >
              {q ? (
                <QuestionField
                  question={q}
                  value={choiceState[safeStep]}
                  onChange={(val) => {
                    if (isDisabled || submittingRef.current) return
                    updateAnswer(safeStep, val)
                    if (q.type === "single_select") {
                      if (safeStep < lastStep) setStep(safeStep + 1)
                      else void handleSubmit({ index: safeStep, value: val })
                    }
                  }}
                  disabled={isDisabled}
                  skipped={Boolean(skippedByIndex[safeStep])}
                  onSkipThis={() => skipQuestion(safeStep)}
                  onUndoSkip={() => undoSkipQuestion(safeStep)}
                  hidePerQuestionSkip
                />
              ) : null}
            </motion.div>
          </AnimatePresence>
        </div>
        <div className="flex flex-wrap items-center gap-2 border-t border-border px-4 py-2.5">
          {safeStep > 0 ? (
            <Button type="button" variant="outline" size="sm" disabled={isDisabled} onClick={() => setStep((s) => s - 1)}>
              上一步
            </Button>
          ) : null}
          {skippedByIndex[safeStep] ? (
            <Button type="button" variant="ghost" size="sm" disabled={isDisabled} onClick={() => undoSkipQuestion(safeStep)}>
              撤销跳过
            </Button>
          ) : (
            <Button type="button" variant="ghost" size="sm" disabled={isDisabled} onClick={() => skipQuestion(safeStep)}>
              跳过本题
            </Button>
          )}
          <div className="min-w-[1rem] flex-1" />
          {safeStep < lastStep ? (
            <Button type="button" size="sm" disabled={isDisabled} onClick={() => setStep((s) => Math.min(s + 1, lastStep))}>
              下一步
            </Button>
          ) : (
            <Button type="button" size="sm" disabled={isDisabled} onClick={() => void handleSubmit()}>
              {isSubmitting ? "提交中..." : "提交"}
            </Button>
          )}
        </div>
        {safeStep === lastStep ? (
          <div className="border-t border-border px-4 py-2.5">
            <div className="flex gap-2">
              <Input
                aria-label="自定义回答"
                value={customText}
                onChange={(e) => setCustomText(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter" && !e.shiftKey) {
                    e.preventDefault()
                    handleCustomSubmit()
                  }
                }}
                placeholder="或者输入自定义回答..."
                disabled={isDisabled}
                className="flex-1"
              />
              <Button onClick={handleCustomSubmit} disabled={isDisabled || !customText.trim()} size="sm" variant="outline">
                发送
              </Button>
            </div>
          </div>
        ) : null}
      </motion.div>
    )
  }

  return (
    <div className="rounded-lg border border-border bg-card p-4">
      {clarificationType && (
        <div className="mb-3 flex items-center gap-2 text-caption text-muted-foreground">
          <span>{TYPE_ICONS[clarificationType] ?? "❓"}</span>
          <span>{TYPE_LABELS[clarificationType] ?? "澄清问题"}</span>
        </div>
      )}
      {context ? <p className="mb-3 text-body text-muted-foreground">{context}</p> : null}
      <div className="flex flex-col gap-4">
        {questions.map((qi, i) => (
          <QuestionField
            key={i}
            question={qi}
            value={choiceState[i]}
            onChange={(val) => updateAnswer(i, val)}
            disabled={isDisabled}
            skipped={Boolean(skippedByIndex[i])}
            onSkipThis={() => skipQuestion(i)}
            onUndoSkip={() => undoSkipQuestion(i)}
          />
        ))}
      </div>
      <div className="mt-4 flex flex-col gap-3">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <Button onClick={() => void handleSubmit()} disabled={isDisabled} size="sm">
            {isSubmitting ? "提交中..." : "提交"}
          </Button>
          <button
            type="button"
            onClick={handleDismiss}
            disabled={isDisabled}
            className="text-body text-muted-foreground hover:text-foreground disabled:opacity-50"
          >
            跳过
          </button>
        </div>
        <div className="mt-3 border-t border-border pt-3">
          <p className="mb-1.5 text-caption text-muted-foreground">或者输入自定义回答</p>
          <div className="flex gap-2">
            <Input
              aria-label="自定义回答"
                value={customText}
              onChange={(e) => setCustomText(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" && !e.shiftKey) {
                  e.preventDefault()
                  handleCustomSubmit()
                }
              }}
              placeholder="输入你的回答..."
              disabled={isDisabled}
              className="flex-1"
            />
            <Button onClick={handleCustomSubmit} disabled={isDisabled || !customText.trim()} size="sm" variant="outline">
              发送
            </Button>
          </div>
        </div>
      </div>
    </div>
  )
}

function QuestionField({
  question,
  value,
  onChange,
  disabled,
  skipped,
  onSkipThis,
  onUndoSkip,
  hidePerQuestionSkip,
}: {
  question: InterruptQuestion
  value: string | string[] | undefined
  onChange: (val: string | string[]) => void
  disabled?: boolean
  skipped: boolean
  onSkipThis: () => void
  onUndoSkip: () => void
  /** 分步向导：跳过入口在页脚，此处不重复「跳过本题」 */
  hidePerQuestionSkip?: boolean
}) {
  if (hidePerQuestionSkip) {
    return (
      <div className={skipped ? "rounded-xl border border-dashed border-muted-foreground/35 bg-muted/25 p-4" : ""}>
        <div className="mb-4">
          <p className="text-reading font-medium leading-snug text-foreground">{question.question}</p>
          {skipped ? (
            <p className="mt-2 text-body text-muted-foreground">
              本题将按「无偏好」提交（[No preference]）。请使用底部「撤销跳过」继续编辑。
            </p>
          ) : null}
        </div>
        {!skipped ? (
          <>
            {question.type === "text_input" && (
              <Input
                aria-label={question.question}
                value={typeof value === "string" ? value : ""}
                onChange={(e) => onChange(e.target.value)}
                placeholder={question.placeholder ?? ""}
                disabled={disabled}
              />
            )}
            {question.type === "single_select" && (
              <div className="flex flex-wrap gap-2">
                {question.options?.map((opt) => (
                  <Button
                    variant="secondary"
                    key={opt}
                    type="button"
                    onClick={() => onChange(opt)}
                    disabled={disabled}
                    aria-pressed={value === opt}
                    className="clarification-option"
                  >
                    <Check aria-hidden="true" className={value === opt ? "" : "invisible"} />
                    <span>{opt}</span>
                  </Button>
                ))}
              </div>
            )}
            {question.type === "multi_select" && (
              <div className="flex flex-wrap gap-2">
                {question.options?.map((opt) => {
                  const selected = Array.isArray(value) && value.includes(opt)
                  return (
                    <Button
                      variant="secondary"
                      key={opt}
                      type="button"
                      onClick={() => {
                        const current = Array.isArray(value) ? value : []
                        onChange(selected ? current.filter((v) => v !== opt) : [...current, opt])
                      }}
                      disabled={disabled}
                      aria-pressed={selected}
                      className="clarification-option"
                    >
                      <Check aria-hidden="true" className={selected ? "" : "invisible"} />
                      <span>{opt}</span>
                    </Button>
                  )
                })}
              </div>
            )}
            {question.type === "rank_priorities" && (
              <div className="flex flex-col gap-1">
                {(Array.isArray(value) ? value : question.options ?? []).map((opt, idx) => (
                  <div
                    key={opt}
                    className="flex items-center gap-2 rounded-md border border-border px-3 py-1.5 text-body"
                  >
                    <span className="text-muted-foreground">{idx + 1}.</span>
                    <span>{opt}</span>
                    {!disabled && idx > 0 && (
                      <button
                        type="button"
                        onClick={() => {
                          const list = Array.isArray(value) ? [...value] : [...(question.options ?? [])]
                          ;[list[idx - 1], list[idx]] = [list[idx]!, list[idx - 1]!]
                          onChange(list)
                        }}
                        className="ml-auto text-caption text-muted-foreground hover:text-foreground"
                      >
                        ↑
                      </button>
                    )}
                  </div>
                ))}
              </div>
            )}
          </>
        ) : null}
      </div>
    )
  }

  return (
    <div className={skipped ? "rounded-lg border border-dashed border-muted-foreground/30 bg-muted/30 p-3" : ""}>
      <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
        <p className="text-body font-medium text-foreground">{question.question}</p>
        {!skipped ? (
          <button
            type="button"
            onClick={onSkipThis}
            disabled={disabled}
            className="shrink-0 text-caption text-muted-foreground hover:text-foreground disabled:opacity-50"
          >
            跳过本题
          </button>
        ) : (
          <button
            type="button"
            onClick={onUndoSkip}
            disabled={disabled}
            className="shrink-0 text-caption text-primary hover:underline disabled:opacity-50"
          >
            撤销跳过
          </button>
        )}
      </div>
      {skipped ? (
        <p className="text-caption text-muted-foreground">本题将按「无偏好」提交（[No preference]）</p>
      ) : (
        <>
          {question.type === "text_input" && (
            <Input
              aria-label={question.question}
                value={typeof value === "string" ? value : ""}
              onChange={(e) => onChange(e.target.value)}
              placeholder={question.placeholder ?? ""}
              disabled={disabled}
            />
          )}
          {question.type === "single_select" && (
            <div className="flex flex-wrap gap-2">
              {question.options?.map((opt) => (
                <Button
                  variant="secondary"
                  key={opt}
                  type="button"
                  onClick={() => onChange(opt)}
                  disabled={disabled}
                  aria-pressed={value === opt}
                  className="clarification-option"
                >
                  <Check aria-hidden="true" className={value === opt ? "" : "invisible"} />
                  <span>{opt}</span>
                </Button>
              ))}
            </div>
          )}
          {question.type === "multi_select" && (
            <div className="flex flex-wrap gap-2">
              {question.options?.map((opt) => {
                const selected = Array.isArray(value) && value.includes(opt)
                return (
                  <Button
                    variant="secondary"
                    key={opt}
                    type="button"
                    onClick={() => {
                      const current = Array.isArray(value) ? value : []
                      onChange(selected ? current.filter((v) => v !== opt) : [...current, opt])
                    }}
                    disabled={disabled}
                    aria-pressed={selected}
                    className="clarification-option"
                  >
                    <Check aria-hidden="true" className={selected ? "" : "invisible"} />
                    <span>{opt}</span>
                  </Button>
                )
              })}
            </div>
          )}
          {question.type === "rank_priorities" && (
            <div className="flex flex-col gap-1">
              {(Array.isArray(value) ? value : question.options ?? []).map((opt, idx) => (
                <div
                  key={opt}
                  className="flex items-center gap-2 rounded-md border border-border px-3 py-1.5 text-body"
                >
                  <span className="text-muted-foreground">{idx + 1}.</span>
                  <span>{opt}</span>
                  {!disabled && idx > 0 && (
                    <button
                      type="button"
                      onClick={() => {
                        const list = Array.isArray(value) ? [...value] : [...(question.options ?? [])]
                        ;[list[idx - 1], list[idx]] = [list[idx]!, list[idx - 1]!]
                        onChange(list)
                      }}
                      className="ml-auto text-caption text-muted-foreground hover:text-foreground"
                    >
                      ↑
                    </button>
                  )}
                </div>
              ))}
            </div>
          )}
        </>
      )}
    </div>
  )
}

function ReadOnlyView({
  questions,
  userResponse,
  clarificationType,
  context,
}: {
  questions: InterruptQuestion[]
  userResponse: unknown
  clarificationType?: string
  context?: string
}) {
  const response = userResponse as { answers?: Array<{ question: string; selected?: string[]; text?: string }> } | null

  return (
    <div className="rounded-lg border border-border bg-card/50 p-4 opacity-75">
      {clarificationType && (
        <div className="mb-2 flex items-center gap-2 text-caption text-muted-foreground">
          <span>{TYPE_ICONS[clarificationType] ?? "❓"}</span>
          <span>{TYPE_LABELS[clarificationType] ?? "澄清问题"}</span>
        </div>
      )}
      {context && (
        <p className="mb-2 text-body text-muted-foreground">{context}</p>
      )}
      <div className="flex flex-col gap-3">
        {questions.map((q, i) => {
          const answer = response?.answers?.[i]
          return (
            <div key={i}>
              <p className="mb-1 text-body font-medium text-foreground">{q.question}</p>
              {q.type === "text_input" && (
                <p className="text-body text-muted-foreground">{answer?.text ?? "—"}</p>
              )}
              {(q.type === "single_select" || q.type === "multi_select") && (
                <div className="flex flex-wrap gap-2">
                  {q.options?.map((opt) => {
                    const isSelected = answer?.selected?.includes(opt)
                    return (
                      <span
                        key={opt}
                        className={`rounded-md border px-3 py-1.5 text-body ${
                          isSelected
                            ? "border-primary bg-primary/10 text-primary"
                            : "border-border text-muted-foreground"
                        }`}
                      >
                        {opt}
                      </span>
                    )
                  })}
                </div>
              )}
              {q.type === "rank_priorities" && (
                <div className="flex flex-col gap-1">
                  {(answer?.selected ?? q.options ?? []).map((opt, idx) => (
                    <div
                      key={opt}
                      className="flex items-center gap-2 rounded-md border border-border px-3 py-1.5 text-body text-muted-foreground"
                    >
                      <span>{idx + 1}.</span>
                      <span>{opt}</span>
                    </div>
                  ))}
                </div>
              )}
            </div>
          )
        })}
      </div>
    </div>
  )
}
