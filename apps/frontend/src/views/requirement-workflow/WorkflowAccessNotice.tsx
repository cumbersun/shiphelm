export function WorkflowAccessNotice({ reason, onBack }: { reason: string; onBack?: () => void }) {
    return <div role="alert" className="flex flex-1 flex-col items-center justify-center gap-3 px-8 text-center">
        <p className="text-[14px] text-[var(--color-text-text-secondary)]">{reason}</p>
        {onBack && <button type="button" className="cursor-pointer rounded-full border-0 bg-[var(--color-cmpt-button-soft)] px-4 py-2 text-[var(--color-text-text-primary)]" onClick={onBack}>返回需求详情</button>}
    </div>;
}
