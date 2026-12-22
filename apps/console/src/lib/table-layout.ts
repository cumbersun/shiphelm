import { recordWidths } from '@/components/ui/record-columns';
/** Shared by actual tables and their loading placeholders. null fills remaining space. */
export const tableColumns = {
    announcementAudit: [132, null, ...recordWidths, 96],
    announcements: [null, 104, 96, 152, 128, 170, ...recordWidths, 100],
    members: [180, 150, 112, 120, 100, null, ...recordWidths, 180],
    audit: [128, 150, null, ...recordWidths, 116],
    storage: [null, 128, 96, 152, 172, 144],
} as const;
