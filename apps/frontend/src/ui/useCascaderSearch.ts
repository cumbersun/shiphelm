import { useEffect, useMemo, useRef, useState, type Dispatch, type SetStateAction } from 'react';
import type { CascaderOption } from './CascaderSelect';
import { filterCascaderOptions, filterCascaderPaths, resolveCascaderNavigation } from './cascaderSearch';

/** Search navigation never commits a value. Clearing restores the pre-search browsing path. */
export function useCascaderSearch(
    options: CascaderOption[],
    activePath: CascaderOption[],
    setActivePath: Dispatch<SetStateAction<CascaderOption[]>>,
    autoExpandSearch: boolean,
    opened: boolean,
) {
    const [searchKeyword, setSearchKeyword] = useState('');
    const beforeSearch = useRef<string[] | null>(null);
    const displayedOptions = useMemo(() => (autoExpandSearch ? filterCascaderPaths : filterCascaderOptions)(options, searchKeyword), [options, searchKeyword, autoExpandSearch]);
    const activePathRef = useRef(activePath);
    activePathRef.current = activePath;

    useEffect(() => {
        if (!opened) {
            beforeSearch.current = null;
            setSearchKeyword('');
            return;
        }
        if (!autoExpandSearch) return;
        const current = activePathRef.current.map(option => option.value);
        if (searchKeyword.trim()) {
            beforeSearch.current ??= current;
        } else if (beforeSearch.current === null) {
            return;
        }
        const next = resolveCascaderNavigation(displayedOptions, searchKeyword.trim() ? current : beforeSearch.current ?? [], Boolean(searchKeyword.trim()));
        if (!searchKeyword.trim()) beforeSearch.current = null;
        if (next.length !== current.length || next.some((option, index) => option.value !== current[index])) setActivePath(next);
    }, [autoExpandSearch, displayedOptions, opened, searchKeyword, setActivePath]);

    const changeSearchKeyword = (keyword: string) => {
        setSearchKeyword(keyword);
        if (!autoExpandSearch) setActivePath([]);
    };
    const navigationPath = autoExpandSearch
        ? resolveCascaderNavigation(displayedOptions, activePath.map(option => option.value))
        : activePath;

    return { searchKeyword, setSearchKeyword, changeSearchKeyword, displayedOptions, navigationPath };
}
