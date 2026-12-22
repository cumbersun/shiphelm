import type { AcceptanceReport } from '@/api/acceptanceReportApi';

export function shouldShowMergedAcceptanceReport(
    documentView: boolean,
    report: Pick<AcceptanceReport, 'environment' | 'submissionCount'>,
): boolean {
    return documentView && report.environment === 'production'
        && report.submissionCount > 0;
}
