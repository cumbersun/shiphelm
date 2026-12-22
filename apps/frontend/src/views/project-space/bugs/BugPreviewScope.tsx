import { createContext, useContext, useEffect, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { BUG_ID_QUERY_PARAM, readOpenedBugId } from '@/views/requirement-lifecycle/requirementDetailPreview';

/** An associated requirement is a local child; URL identifiers still belong to its host. */
export const BugPreviewScope = createContext<number | null>(null);

export function useRequirementBugPreview() {
    const scope = useContext(BugPreviewScope);
    const [searchParams, setSearchParams] = useSearchParams();
    const [bugId, setBugId] = useState<string | null>(() => scope === null ? readOpenedBugId(searchParams) : null);
    useEffect(() => {
        if (scope !== null) return;
        setBugId(readOpenedBugId(searchParams));
    }, [scope, searchParams]);
    const syncQuery = (id: string | null) => {
        if (scope !== null) return;
        setSearchParams(prev => {
            const next = new URLSearchParams(prev);
            next.delete('previewBugId');
            if (id) next.set(BUG_ID_QUERY_PARAM, id);
            else next.delete(BUG_ID_QUERY_PARAM);
            return next;
        }, { replace: true });
    };
    return { bugId, setBugId, syncQuery };
}
