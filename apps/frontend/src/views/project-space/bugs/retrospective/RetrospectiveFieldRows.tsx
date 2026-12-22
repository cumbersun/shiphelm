/**
 * @file src/views/project-space/bugs/retrospective/RetrospectiveFieldRows.tsx
 * @module bugs/retrospective
 * @description 复盘单字段展示与草稿编辑，由 BugRetrospectiveSection 统一提交。
 * @owner Steve-Tools-FE
 */
import { useEffect, useRef, useState, type ReactNode, type Ref } from 'react';
import { Select as GateSelect, SelectItemCheckIcon as GateSelectItemCheckIcon, Tooltip as GateTooltip } from '@gate/gate-ui';
import { IconInfoCircle } from '@/ui/icons';
import { SelectChevronIcon } from '@/ui/SelectChevronIcon';
import { OverflowTooltipText } from '@/ui/OverflowTooltipText';
import { retrospectivePlainText } from '@/components/bug/bugStatusTransitionPanel';
import { BugInlineRichTextField, type BugInlineRichTextFieldHandle } from '../BugInlineRichTextField';
import { BUG_RETROSPECTIVE_RICH_TEXT_MAX_CHARACTERS, isRichTextOverLimit, richTextCharCountClassName, richTextCharacterCount } from './retrospectiveRichTextLimit';
import { formatRetrospectiveHintLines, type RetrospectiveFieldDef } from './retrospectiveModel';

const REQUIRED_HINT_CLASS = 'text-[12px] font-normal leading-[1.3] text-[var(--color-function-error,var(--app-danger))]';
export const EMPTY_TEXT = '待填';
const LABEL_CLASS = 'flex h-8 w-[128px] shrink-0 items-center text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-secondary))]';
const VALUE_CLASS = 'flex min-h-8 min-w-0 flex-1 items-center rounded-[6px] px-2 py-[7px] text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))] transition-colors';
const VALUE_INTERACTIVE_CLASS = `${VALUE_CLASS} cursor-pointer hover:bg-[var(--color-bg-secondary,var(--app-surface-alt))] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--app-accent)]`;
export const SELECT_VALUE_CLASS = 'group/retro-select flex h-8 min-w-0 flex-1 items-center rounded-[6px] px-2 text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))] transition-colors';
export const SELECT_VALUE_INTERACTIVE_CLASS = `${SELECT_VALUE_CLASS} cursor-pointer hover:bg-[var(--color-bg-secondary,var(--app-surface-alt))] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--app-accent)]`;
export const EMPTY_CLASS = 'text-[14px] font-normal text-[var(--color-text-text-tertiary,var(--app-text-muted))]';
const SELECT_CLASS_NAMES = {
    wrapper: '!m-0',
    input: '!h-8 !rounded-[6px] !border-0 !bg-[var(--color-bg-secondary,var(--app-surface-alt))] !px-2 !text-[14px] !font-medium !text-[var(--color-text-text-primary,var(--app-text))]',
    option: '!h-8 !min-h-8 !py-0 !text-[13px] !font-normal',
} as const;
const SELECT_PROPS = {
    autoFocus: true,
    defaultDropdownOpened: true,
    size: 'xs' as const,
    h: 32,
    className: 'w-full',
    classNames: SELECT_CLASS_NAMES,
    defaultArrowType: 'line' as const,
    popoverWidth: 320,
    dropdownPosition: 'bottom-start' as const,
    withinPortal: true,
} as const;
function RetrospectiveHintLabel({ hint }: { hint: string }) {
    return <span className="flex flex-col text-left text-[12px] font-normal leading-[1.3]">
        {formatRetrospectiveHintLines(hint).map((line) => <span key={line}>-{line}</span>)}
    </span>;
}

export function RetrospectiveRow({
    field,
    children,
    zIndex = 1300,
    requiredHint,
}: {
    field: RetrospectiveFieldDef;
    children: ReactNode;
    zIndex?: number;
    requiredHint?: string;
}) {
    return (
        <div className="flex min-w-0 items-start gap-2" data-retrospective-field={field.key}>
            <span className={LABEL_CLASS}>
                <span className="truncate">{field.label}</span>
                {field.hint ? (
                    <GateTooltip
                        label={<RetrospectiveHintLabel hint={field.hint} />}
                        multiline
                        position="top"
                        w={212}
                        withinPortal
                        zIndex={zIndex}
                        classNames={{ tooltip: '!px-3 !py-2 !text-[12px] !leading-[1.3] !rounded-[8px]' }}
                    >
                        <IconInfoCircle size={12} className="ml-1 text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]" aria-label={`${field.label}说明`} />
                    </GateTooltip>
                ) : null}
            </span>
            <div className="min-w-0 flex-1 [&>*]:w-full">
                {children}
                {requiredHint ? (
                    <span role="alert" className={`${REQUIRED_HINT_CLASS} mt-1 block px-2`}>{requiredHint}</span>
                ) : null}
            </div>
        </div>
    );
}

/** 下拉选择先写入复盘草稿；display 为空时显示「待填」。 */
export function RetrospectiveSelectRow({
    field,
    value,
    options,
    display,
    disabled,
    zIndex,
    requiredHint,
    onSave,
}: {
    field: RetrospectiveFieldDef;
    value: string | null;
    options: { value: string; label: string }[];
    display: ReactNode;
    disabled: boolean;
    zIndex: number;
    requiredHint?: string;
    onSave: (next: string | null) => Promise<void>;
}) {
    const [editing, setEditing] = useState(false);

    return (
        <RetrospectiveRow field={field} zIndex={zIndex} requiredHint={requiredHint}>
            {editing ? (
                <div
                    className="flex h-8 min-w-0 flex-1 items-center"
                    onKeyDown={(event) => {
                        if (event.key === 'Escape') {
                            event.preventDefault();
                            event.stopPropagation();
                            setEditing(false);
                        }
                    }}
                >
                    <GateSelect
                        {...SELECT_PROPS}
                        aria-label={`编辑${field.label}`}
                        disabled={disabled}
                        zIndex={zIndex}
                        clearable
                        value={value}
                        data={options}
                        renderOption={({ option, checked }) => {
                            const label = typeof option === 'string' ? option : option.label ?? option.value;
                            return (
                                <span className="flex w-full min-w-0 items-center gap-2">
                                    <OverflowTooltipText className="min-w-0 flex-1 truncate">{label}</OverflowTooltipText>
                                    {checked ? <GateSelectItemCheckIcon checked /> : null}
                                </span>
                            );
                        }}
                        onChange={(next: string | null) => void onSave(next || null)}
                        onDropdownClose={() => setEditing(false)}
                    />
                </div>
            ) : (
                <span
                    role="button"
                    tabIndex={disabled ? -1 : 0}
                    aria-disabled={disabled}
                    aria-label={`编辑${field.label}`}
                    className={disabled ? SELECT_VALUE_CLASS : SELECT_VALUE_INTERACTIVE_CLASS}
                    onClick={() => {
                        if (disabled) return;
                        setEditing(true);
                    }}
                    onKeyDown={(event) => {
                        if (!disabled && (event.key === 'Enter' || event.key === ' ')) {
                            event.preventDefault();
                            setEditing(true);
                        }
                    }}
                >
                    <span className="min-w-0 flex-1 truncate">
                        {value ? display : <span className={EMPTY_CLASS}>{EMPTY_TEXT}</span>}
                    </span>
                    {disabled ? null : (
                        <SelectChevronIcon
                            data-testid="retrospective-select-chevron"
                            className="ml-auto text-[var(--color-icon-icon-tertiary,var(--app-text-muted))] opacity-0 transition-opacity group-hover/retro-select:opacity-100 group-focus-visible/retro-select:opacity-100"
                        />
                    )}
                </span>
            )}
        </RetrospectiveRow>
    );
}

export function RetrospectiveRichTextRow({
    field,
    bugId,
    html,
    editorRef,
    onDraftChange,
    requiredHint,
    onSave,
}: {
    field: RetrospectiveFieldDef;
    bugId: string;
    html: string;
    editorRef: Ref<BugInlineRichTextFieldHandle>;
    onDraftChange: (next: string) => void;
    requiredHint?: string;
    onSave: (next: string) => Promise<void>;
}) {
    return (
        <RetrospectiveRow field={field} requiredHint={requiredHint}>
            <div className="min-w-0 flex-1">
                <BugInlineRichTextField
                    ref={editorRef}
                    html={html}
                    ownerId={`bug-retrospective-${field.key}-${bugId}`}
                    ariaLabel={`编辑${field.label}`}
                    emptyText={EMPTY_TEXT}
                    minHeight={120}
                    showEditHint={false}
                    previewClassName={`${VALUE_INTERACTIVE_CLASS} block cursor-text`}
                    emptyClassName={EMPTY_CLASS}
                    maxCharacters={BUG_RETROSPECTIVE_RICH_TEXT_MAX_CHARACTERS}
                    onSave={onSave}
                    onDraftChange={onDraftChange}
                />
            </div>
        </RetrospectiveRow>
    );
}

/** 缺陷根因保持纯文本（与「已解决」弹窗里的 note 同一字段） */
export function RetrospectiveNoteRow({
    field,
    value,
    disabled,
    onSave,
}: {
    field: RetrospectiveFieldDef;
    value: string;
    disabled: boolean;
    onSave: (next: string) => Promise<unknown>;
}) {
    const plainValue = retrospectivePlainText(value);
    const [editing, setEditing] = useState(false);
    const [draft, setDraft] = useState(plainValue);
    const originalValueRef = useRef(plainValue);
    const maxCharacters = BUG_RETROSPECTIVE_RICH_TEXT_MAX_CHARACTERS;
    const overLimit = isRichTextOverLimit(draft, maxCharacters);
    useEffect(() => {
        if (!editing) setDraft(plainValue);
    }, [editing, plainValue]);

    const commit = () => {
        if (overLimit) return;
        void onSave(draft.trim());
        setEditing(false);
    };

    return (
        <RetrospectiveRow field={field}>
            {editing ? (
                <div className="flex min-w-0 flex-1 flex-col gap-2">
                    <textarea
                        autoFocus
                        aria-label={`编辑${field.label}`}
                        className={`${VALUE_CLASS} min-h-[72px] resize-y whitespace-pre-wrap [word-break:break-word] border-0 bg-[var(--color-bg-secondary,var(--app-surface-alt))] outline-none`}
                        value={draft}
                        disabled={disabled}
                        onChange={(event) => {
                            setDraft(event.target.value);
                            void onSave(event.target.value);
                        }}
                        onBlur={() => void commit()}
                        onKeyDown={(event) => {
                            if (event.key === 'Escape') {
                                event.preventDefault();
                                setDraft(originalValueRef.current);
                                void onSave(originalValueRef.current);
                                setEditing(false);
                            }
                        }}
                    />
                    <output aria-live="polite" className={richTextCharCountClassName(overLimit)}>
                        {richTextCharacterCount(draft)}/{maxCharacters}
                    </output>
                </div>
            ) : (
                <span
                    role="button"
                    tabIndex={disabled ? -1 : 0}
                    aria-disabled={disabled}
                    aria-label={`编辑${field.label}`}
                    className={`${disabled ? VALUE_CLASS : VALUE_INTERACTIVE_CLASS} whitespace-pre-wrap [word-break:break-word]`}
                    onClick={() => {
                        if (disabled) return;
                        originalValueRef.current = plainValue;
                        setDraft(plainValue);
                        setEditing(true);
                    }}
                    onKeyDown={(event) => {
                        if (!disabled && (event.key === 'Enter' || event.key === ' ')) {
                            event.preventDefault();
                            originalValueRef.current = plainValue;
                            setDraft(plainValue);
                            setEditing(true);
                        }
                    }}
                >
                    {plainValue ? plainValue : <span className={EMPTY_CLASS}>{EMPTY_TEXT}</span>}
                </span>
            )}
        </RetrospectiveRow>
    );
}

