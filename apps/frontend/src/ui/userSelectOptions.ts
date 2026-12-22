export interface UserPickerOption {
    value: string;
    label: string;
    avatarUrl?: string;
    disabled?: boolean;
}

export function normalizeUserPickerSelectedIds(selectedIds: readonly unknown[]): string[] {
    return selectedIds.filter(
        (id): id is string => typeof id === 'string' && id.length > 0,
    );
}

function normalizeUserPickerOption(
    option: UserPickerOption | null | undefined,
): UserPickerOption | undefined {
    if (!option || typeof option.value !== 'string' || option.value.length === 0) {
        return undefined;
    }
    return {
        ...option,
        label: typeof option.label === 'string' && option.label.length > 0
            ? option.label
            : option.value,
    };
}

export function mergeUserPickerOptionsWithSelectedIds(
    options: Array<UserPickerOption | null | undefined>,
    selectedIds: readonly unknown[],
    cachedOptions: Iterable<UserPickerOption | null | undefined> = [],
): UserPickerOption[] {
    const cachedOptionByValue = new Map<string, UserPickerOption>();
    for (const option of cachedOptions) {
        const normalizedOption = normalizeUserPickerOption(option);
        if (normalizedOption) {
            cachedOptionByValue.set(normalizedOption.value, normalizedOption);
        }
    }

    const optionByValue = new Map<string, UserPickerOption>();
    options.forEach((option) => {
        const normalizedOption = normalizeUserPickerOption(option);
        if (normalizedOption) {
            const cachedOption = cachedOptionByValue.get(normalizedOption.value);
            const currentLabelIsFallback = normalizedOption.label === normalizedOption.value;
            const cachedLabelIsResolved = cachedOption && cachedOption.label !== cachedOption.value;
            optionByValue.set(
                normalizedOption.value,
                currentLabelIsFallback && cachedLabelIsResolved
                    ? {
                        ...normalizedOption,
                        label: cachedOption.label,
                        avatarUrl: normalizedOption.avatarUrl ?? cachedOption.avatarUrl,
                    }
                    : normalizedOption,
            );
        }
    });
    normalizeUserPickerSelectedIds(selectedIds).forEach((id) => {
        if (optionByValue.has(id)) return;
        optionByValue.set(
            id,
            cachedOptionByValue.get(id) ?? { value: id, label: id },
        );
    });
    return Array.from(optionByValue.values());
}
