import dayjs from 'dayjs';
import JSZip from 'jszip';

import type { QualityReviewDetailItem, QualityReviewDrilldownMetric } from '@/api/metricsApi';

const XLSX_MIME = 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet';

function xmlText(value: unknown): string {
    return String(value ?? '')
        .replace(/[\u0000-\u0008\u000b\u000c\u000e-\u001f]/g, '')
        .replace(/&/g, '&amp;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;');
}

function columnName(index: number): string {
    let value = index + 1;
    let result = '';
    while (value > 0) {
        value--;
        result = String.fromCharCode(65 + (value % 26)) + result;
        value = Math.floor(value / 26);
    }
    return result;
}

function formatDateTime(value?: string): string {
    if (!value) return '';
    const parsed = dayjs(value);
    return parsed.isValid() ? parsed.format('YYYY-MM-DD HH:mm:ss') : value;
}

export function qualityReviewActionLabel(item: QualityReviewDetailItem): string {
    if (!item.valid) return `已排除：${item.exclusionReason || '不计入有效建议'}`;
    if (item.adopted) return '已采纳';
    if (item.action === 'not_applicable') return '不适用';
    return '未采纳';
}

export function qualityReviewRejectionReason(item: QualityReviewDetailItem): string {
    if (item.adopted) return '';
    return item.resolutionReason?.trim() || item.exclusionReason?.trim() || '';
}

function exportRows(items: QualityReviewDetailItem[], metric: QualityReviewDrilldownMetric): string[][] {
    if (metric === 'duration') {
        return [
            ['需求编号', '需求名称', '审查耗时（小时）', '开始时间', '完成时间', '审查工作项 ID', '需求链接'],
            ...items.map((item) => [
                item.requirementNo || item.requirementId,
                item.requirementTitle,
                String(item.durationHours ?? 0),
                formatDateTime(item.startedAt),
                formatDateTime(item.completedAt),
                item.reviewWorkItemId || '',
                item.requirementUrl,
            ]),
        ];
    }
    return [
        ['需求编号', '需求名称', '检查项', '建议', '类型', '严重级别', '采纳判定', '不采纳理由', '轮次', '审查时间', '需求链接'],
        ...items.map((item) => [
            item.requirementNo || item.requirementId,
            item.requirementTitle,
            item.findingTitle || '',
            item.suggestion || '',
            item.itemLabel || item.itemType || '',
            item.severity || '',
            qualityReviewActionLabel(item),
            qualityReviewRejectionReason(item),
            item.roundNo ? `第 ${item.roundNo} 轮` : '',
            formatDateTime(item.roundCreatedAt),
            item.requirementUrl,
        ]),
    ];
}

function worksheetXML(rows: string[][]): string {
    const body = rows.map((row, rowIndex) => {
        const cells = row.map((value, columnIndex) => {
            const ref = `${columnName(columnIndex)}${rowIndex + 1}`;
            return `<c r="${ref}" t="inlineStr"><is><t xml:space="preserve">${xmlText(value)}</t></is></c>`;
        }).join('');
        return `<row r="${rowIndex + 1}">${cells}</row>`;
    }).join('');
    return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>${body}</sheetData></worksheet>`;
}

export async function createQualityReviewWorkbook(
    items: QualityReviewDetailItem[],
    metric: QualityReviewDrilldownMetric,
): Promise<Blob> {
    return createTabularWorkbook(exportRows(items, metric));
}

export async function createTabularWorkbook(rows: string[][]): Promise<Blob> {
    const zip = new JSZip();
    zip.file('[Content_Types].xml', '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>');
    zip.file('_rels/.rels', '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>');
    zip.file('xl/workbook.xml', '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="度量明细" sheetId="1" r:id="rId1"/></sheets></workbook>');
    zip.file('xl/_rels/workbook.xml.rels', '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>');
    zip.file('xl/worksheets/sheet1.xml', worksheetXML(rows));
    return zip.generateAsync({ type: 'blob', mimeType: XLSX_MIME, compression: 'DEFLATE' });
}
