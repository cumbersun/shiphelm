/**
 * @file src/views/project-space/project-manage/detail/hooks/useProjectUserOptions.tsx
 * @module project-space/project-manage/detail
 * @description 项目详情人员搜索下拉选项 hook
 * @owner miquel-fe
 */
import { useMemo, useRef, useState, type ComponentProps } from 'react';
import { Avatar as GateAvatar, Select as GateSelect } from '@gate/gate-ui';
import { useDebounce } from 'ahooks';
import { useUsersQuery } from '@/api/requirementApi';
import { USERS_PAGE_SIZE } from '../detailFormModel';
import { OverflowTooltipText } from '@/ui/OverflowTooltipText';

function useProjectUserOptions(enabled: boolean) {
    const [keyword, setKeyword] = useState('');
    const normalizedKeyword = keyword.trim();
    const debouncedKeyword = useDebounce(normalizedKeyword, { wait: 300 });
    const hasKeyword = normalizedKeyword.length > 0;
    const searchReady = hasKeyword && debouncedKeyword === normalizedKeyword;
    const loadedLabelsRef = useRef<Map<string, string>>(new Map());
    const { data: pagedUsersData, isLoading: isPagedUsersLoading } = useUsersQuery(
        { status: 'ACTIVE', page: 1, pageSize: USERS_PAGE_SIZE },
        { enabled },
    );
    const { data: searchedUsersData, isFetching: isSearchUsersFetching } = useUsersQuery(
        { status: 'ACTIVE', keyword: debouncedKeyword },
        { enabled: enabled && debouncedKeyword.length > 0 },
    );

    const options = useMemo(() => {
        const source = hasKeyword
            ? (searchReady ? searchedUsersData?.list : [])
            : pagedUsersData?.list;
        const fromApi = (source ?? []).map((user) => ({ value: user.id, label: user.username, avatarUrl: user.avatarUrl || undefined }));
        fromApi.forEach(({ value, label }) => loadedLabelsRef.current.set(value, label));
        return fromApi;
    }, [hasKeyword, pagedUsersData?.list, searchedUsersData?.list, searchReady]);

    const renderUserOption = (option: any) => {
        const data = option.data || option;
        const avatarUrl = data.avatarUrl as string | undefined;
        const label = String(data.label ?? option.label ?? '');
        return (
            <span className="inline-flex items-center gap-1.5">
                <GateAvatar size={20} src={avatarUrl || null} rounded bg={avatarUrl ? undefined : 'var(--color-cmpt-button-soft, #f5f6f7)'} className="shrink-0 justify-center">
                    {!avatarUrl && label.slice(0, 1)}
                </GateAvatar>
                <span>{label}</span>
            </span>
        );
    };

    const renderGateUserOption: NonNullable<ComponentProps<typeof GateSelect>['renderOption']> = ({ option }) => {
        const value = typeof option === 'string' ? option : option.value;
        const matched = options.find((item) => item.value === value);
        const label = matched?.label ?? (typeof option === 'string' ? option : option.label) ?? value;
        return (
            <span className="inline-flex min-w-0 items-center gap-1.5">
                <GateAvatar
                    size={20}
                    src={matched?.avatarUrl}
                    name={label}
                    rounded
                    autoContrast
                    className="shrink-0"
                />
                <OverflowTooltipText className="min-w-0 truncate">{label}</OverflowTooltipText>
            </span>
        );
    };

    return {
        keyword,
        hasKeyword,
        setKeyword,
        options,
        renderUserOption,
        renderGateUserOption,
        loading: hasKeyword ? !searchReady || isSearchUsersFetching : isPagedUsersLoading,
        clearKeyword: () => setKeyword(''),
    };
}

export { useProjectUserOptions };
