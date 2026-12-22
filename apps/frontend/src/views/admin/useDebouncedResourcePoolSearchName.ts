import { useDebounce } from 'ahooks';

const RESOURCE_POOL_SEARCH_DEBOUNCE_MS = 300;

export function useDebouncedResourcePoolSearchName(name: string) {
    return useDebounce(name.trim(), { wait: RESOURCE_POOL_SEARCH_DEBOUNCE_MS });
}
