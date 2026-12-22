export interface WorkItemsRefetchIntervalInput {
    items?: Array<{ id?: string; status?: string }> | null;
}

export function getWorkItemsRefetchInterval(_data?: WorkItemsRefetchIntervalInput): false {
    return false;
}
