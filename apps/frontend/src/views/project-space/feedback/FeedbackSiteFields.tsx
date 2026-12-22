import { Tooltip } from '@gate/gate-ui';
import { FeedbackSidebarSelectField } from './FeedbackCreateSidebarFields';
import { feedbackSiteOptions, feedbackSiteSelection, feedbackSiteValues } from './feedbackAttributeChoices';

function renderSiteSummary(sites: string[]) {
    if (!sites.length) return undefined;
    const [first, ...rest] = sites;
    return (
        <span className="flex w-full min-w-0 items-center gap-1 whitespace-nowrap text-[var(--color-icon-icon-secondary)]">
            <span className="min-w-0 truncate" title={first}>{first}</span>
            {rest.length ? (
                <Tooltip label={<span className="block max-w-[240px] whitespace-normal">{sites.join('、')}</span>} withinPortal zIndex={1400}>
                    <span className="shrink-0 rounded bg-[var(--color-cmpt-button-soft,#f5f6f7)] px-1">+{rest.length}</span>
                </Tooltip>
            ) : null}
        </span>
    );
}

export function FeedbackSiteFields({ value, disabled, onChange }: {
    value: string[]; disabled: boolean; onChange: (value: string[]) => void;
}) {
    const sites = feedbackSiteValues(value);
    return <FeedbackSidebarSelectField label="所属站点" required multiple selectParentChildren value={sites} businessOptions={feedbackSiteOptions(sites)} searchPlaceholder="搜索站点" disabled={disabled} onChange={next => onChange(feedbackSiteSelection(sites, next))} renderSelection={renderSiteSummary} />;
}
