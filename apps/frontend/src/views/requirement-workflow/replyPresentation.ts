import type { DocumentMaterial } from './runtimeApi';

export const documentHref = (material: DocumentMaterial) => `workflow-document:${encodeURIComponent(material.materialId)}`;
const readResult = (value: string) => {
    try {
        const data = JSON.parse(value);
        if (data?.schemaVersion !== 1 || typeof data.instanceId !== 'string' || typeof data.stepId !== 'string' || !Array.isArray(data.outputs)) return undefined;
        const forms = data.outputs.filter((output: { type?: string } | null) => output?.type === 'FORM');
        return { form: forms.length > 0, suggestions: forms.some((output: { suggestions?: unknown }) => output.suggestions && typeof output.suggestions === 'object' && !Array.isArray(output.suggestions) && Object.keys(output.suggestions).length > 0) };
    } catch { return undefined; }
};
// Presentation only: never alter the stored reply used for projection or link evidence.
export function workflowReply(text: string, runID?: string, materials: DocumentMaterial[] = []): string {
    let protocol = false;
    let form = false;
    let suggestions = false;
    const isResult = (body: string) => {
        const result = readResult(body);
        if (!result) return false;
        form ||= result.form; suggestions ||= result.suggestions;
        return true;
    };
    let visible = text.replace(/^[ \t]*(`{3,}|~{3,})workflow-result[^\n]*\n[\s\S]*?(?:^[ \t]*\1[ \t]*(?:\n|$)|(?![\s\S]))/gm, (block, fence: string) => {
        protocol = true;
        const body = block.slice(block.indexOf('\n') + 1).replace(new RegExp(`^[ \t]*${fence}[ \t]*(?:\n|$)$`, 'm'), '');
        isResult(body);
        return '';
    });
    visible = visible.replace(/^[ \t]*(`{3,}|~{3,})(?:json)?[ \t]*\n([\s\S]*?)^[ \t]*\1[ \t]*(?:\n|$)/gm, (block, _fence, body) => {
        if (!isResult(body)) return block;
        protocol = true; return '';
    });
    if (isResult(visible.trim())) { protocol = true; visible = ''; }
    if (!protocol) return visible;
    const links = materials.filter((material) => material.sourceRunId === runID).filter((material) => !material.localFileRef || !visible.includes(material.localFileRef.relativePath)).map((material) => {
        const title = material.title.replace(/[\\[\]]/g, '\\$&').replace(/[\r\n]/g, ' ');
        return `[${title}](${documentHref(material)})`;
    });
    const reply = [visible.trim(), ...links].filter(Boolean).join('\n\n');
    if (!reply && form) return suggestions ? '请在右侧查看 AI 建议，按需采纳后确认。' : '本轮没有新的表单建议，你可以继续补充信息或手动填写。';
    return reply;
}

export function findReplyDocument(materials: DocumentMaterial[], href: string, runID?: string) {
    let path = href;
    try { path = decodeURIComponent(href.replace(/^file:\/\//, '').split(/[?#]/)[0]).replace(/^\.\//, ''); } catch { return undefined; }
    return materials.find((material) => (!runID || material.sourceRunId === runID) && (
        href === documentHref(material) || path === material.localFileRef?.relativePath || path === material.filePath
    ));
}
