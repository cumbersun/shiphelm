/**
 * @file src/views/project-space/bugs/retrospective/RetrospectiveReviewersRow.tsx
 * @module bugs/retrospective
 * @description 复盘代码 CR 人选择与展示，选人结果写入本页草稿。
 * @owner Steve-Tools-FE
 */
import { useEffect, useMemo, useRef, useState } from 'react';
import { useDebounce } from 'ahooks';
import { Avatar as GateAvatar, Checkbox as GateCheckbox } from '@gate/gate-ui';
import { useUsersQuery } from '@/api/requirementApi';
import type { BugDetail } from '@/types/bug';
import { SidebarUserMultiSelect, SidebarUserOptionRow } from '@/ui';
import type { RetrospectiveFieldDef } from './retrospectiveModel';
import { EMPTY_CLASS, EMPTY_TEXT, SELECT_VALUE_CLASS, SELECT_VALUE_INTERACTIVE_CLASS, RetrospectiveRow } from './RetrospectiveFieldRows';

const REVIEWER_CHIP_MAX_VISIBLE = 4;

type ReviewerOption = { value: string; label: string; avatarUrl?: string };

export function RetrospectiveReviewersRow({
    field,
    bug,
    value,
    disabled,
    onSave,
}: {
    field: RetrospectiveFieldDef;
    bug: BugDetail;
    value: string[];
    disabled: boolean;
    onSave: (next: string[]) => Promise<void>;
}) {
    const [keyword, setKeyword] = useState('');
    const debouncedKeyword = useDebounce(keyword, { wait: 300 }).trim();
    const { data: pagedUsers, isLoading: loadingPaged } = useUsersQuery({ status: 'ACTIVE', page: 1, pageSize: 50 });
    const { data: searchedUsers, isFetching: searching } = useUsersQuery(
        { status: 'ACTIVE', keyword: debouncedKeyword },
        { enabled: Boolean(debouncedKeyword) },
    );
    const [draft, setDraft] = useState<string[]>(value);
    const optionCacheRef = useRef(new Map<string, ReviewerOption>());

    useEffect(() => {
        setDraft(value);
    }, [value]);

    const knownById = useMemo(() => {
        const map = new Map<string, { label: string; avatarUrl?: string }>();
        for (const reviewer of bug.codeReviewers ?? []) {
            map.set(reviewer.userId, { label: reviewer.userName || reviewer.userId, avatarUrl: reviewer.avatarUrl });
        }
        return map;
    }, [bug.codeReviewers]);

    const options = useMemo(() => {
        const source = debouncedKeyword ? searchedUsers?.list : pagedUsers?.list;
        const list: ReviewerOption[] = (source ?? []).map((user) => ({
            value: user.id,
            label: user.username || user.userKey || user.id,
            avatarUrl: user.avatarUrl || undefined,
        }));
        const seen = new Set(list.map((option) => option.value));
        for (const id of draft) {
            if (seen.has(id)) continue;
            const known = knownById.get(id);
            const cached: ReviewerOption | undefined = optionCacheRef.current.get(id)
                ?? (known ? { value: id, label: known.label, avatarUrl: known.avatarUrl } : undefined);
            if (cached) {
                seen.add(id);
                list.push(cached);
            }
        }
        list.forEach((option) => optionCacheRef.current.set(option.value, option));
        return list;
    }, [debouncedKeyword, draft, knownById, pagedUsers?.list, searchedUsers?.list]);

    const resolveUser = (id: string) => {
        const option = optionCacheRef.current.get(id) ?? options.find((item) => item.value === id);
        const known = knownById.get(id);
        return { userId: id, label: known?.label || option?.label || id, avatarUrl: known?.avatarUrl || option?.avatarUrl };
    };

    const selectedUsers = draft.map(resolveUser);
    const visibleUsers = selectedUsers.slice(0, REVIEWER_CHIP_MAX_VISIBLE);
    const hiddenCount = selectedUsers.length - visibleUsers.length;

    const removeReviewer = (id: string) => {
        const next = draft.filter((item) => item !== id);
        setDraft(next);
        void onSave(next);
    };

    const chips = (
        <span className="flex min-w-0 flex-nowrap items-center gap-2 overflow-hidden">
            {visibleUsers.map((user) => (
                <span
                    key={user.userId}
                    className="inline-flex h-6 max-w-full items-center gap-1 rounded-full bg-[var(--color-bg-secondary,var(--app-surface-alt))] pl-1 pr-2 text-[12px] font-medium text-[var(--color-text-text-primary,var(--app-text))]"
                >
                    <GateAvatar src={user.avatarUrl || null} name={user.label} size={16} rounded autoContrast className="shrink-0">
                        {!user.avatarUrl && user.label.slice(0, 1)}
                    </GateAvatar>
                    <span className="min-w-0 truncate">{user.label}</span>
                    {!disabled ? (
                        <button
                            type="button"
                            aria-label={`移除${user.label}`}
                            className="inline-flex size-4 shrink-0 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 text-[10px] text-[var(--color-text-text-tertiary,var(--app-text-muted))] hover:text-[var(--color-text-text-primary,var(--app-text))]"
                            onClick={(event) => {
                                event.preventDefault();
                                event.stopPropagation();
                                removeReviewer(user.userId);
                            }}
                        >
                            ✕
                        </button>
                    ) : null}
                </span>
            ))}
            {hiddenCount > 0 ? (
                <span className="inline-flex h-6 items-center rounded-full bg-[var(--color-bg-secondary,var(--app-surface-alt))] px-2 text-[12px] font-medium text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                    +{hiddenCount}
                </span>
            ) : null}
            {selectedUsers.length === 0 ? <span className={EMPTY_CLASS}>{EMPTY_TEXT}</span> : null}
        </span>
    );

    if (disabled) {
        return (
            <RetrospectiveRow field={field}>
                <span className={SELECT_VALUE_CLASS}>{chips}</span>
            </RetrospectiveRow>
        );
    }

    const selectedSet = new Set(draft);
    const selectOptions = [
        ...selectedUsers.map((user) => ({ value: user.userId, label: user.label })),
        ...options.filter((option) => !selectedSet.has(option.value)).map(({ value: id, label }) => ({ value: id, label })),
    ];
    const loading = debouncedKeyword ? searching : loadingPaged;

    return (
        <RetrospectiveRow field={field}>
            <SidebarUserMultiSelect
                value={draft}
                data={selectOptions}
                searchPlaceholder="搜索代码CR人"
                searchBoxLoading={loading}
                nothingFound={(
                    <div className="flex items-center justify-center px-3 py-4 text-[13px] leading-[1.3] text-[var(--color-text-text-tertiary,#a0a3a7)]">
                        {loading ? '正在加载...' : '暂无匹配人员'}
                    </div>
                )}
                popoverWidth={260}
                className="w-full max-w-full min-w-0 flex-1"
                renderOption={({ option, checked }) => {
                    const optionValue = typeof option === 'string' ? option : option.value;
                    const optionLabel = typeof option === 'string' ? option : option.label ?? option.value;
                    return (
                        <SidebarUserOptionRow
                            avatarUrl={resolveUser(optionValue).avatarUrl}
                            label={optionLabel}
                            trailing={<GateCheckbox checked={Boolean(checked)} readOnly size={16} className="pointer-events-none ml-auto shrink-0" />}
                        />
                    );
                }}
                onSearchChange={setKeyword}
                onChange={(ids) => {
                    const next = [...new Set(ids.filter(Boolean))];
                    setDraft(next);
                    void onSave(next);
                }}
                targetComponent={({ onClick, dropdownOpened }) => (
                    <button
                        type="button"
                        aria-label={`编辑${field.label}`}
                        aria-expanded={Boolean(dropdownOpened)}
                        className={`${SELECT_VALUE_INTERACTIVE_CLASS} w-full border-0 bg-transparent text-left`}
                        onClick={onClick}
                    >
                        {chips}
                    </button>
                )}
            />
        </RetrospectiveRow>
    );
}

