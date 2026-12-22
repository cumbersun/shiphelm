import { createContext, useContext, type ReactNode } from 'react';

// A host may attach presentation-only feedback to one exact execution reply.
export const ReplyFooterContext = createContext<{ runId?: string; content?: ReactNode; forRun?: (runId: string) => ReactNode } | undefined>(undefined);
export function ReplyFooter({ runId }: { runId?: string }) {
    const footer = useContext(ReplyFooterContext);
    if (!runId) return null;
    return <>{footer?.runId === runId ? footer.content : null}{footer?.forRun?.(runId)}</>;
}
