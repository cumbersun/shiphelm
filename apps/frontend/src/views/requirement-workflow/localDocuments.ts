import { get, localGet, localDocument, type GatewayStatus, type Workspace } from '../local-conversation/api';
import type { DocumentMaterial } from './runtimeApi';

// Reuse the Gateway's existing bound-workspace checks. Never bind a directory
// from an AI reply and never forward document bytes to the backend.
export async function readWorkflowLocalDocument(material: DocumentMaterial, metadataOnly = false): Promise<{ content: string; root: string; workspaceRef?: string; path?: string; sha256?: string }> {
    try { return await readLocalDocument(material, metadataOnly); }
    catch (error) {
        const message = error instanceof Error ? error.message : '';
        const messages: Record<string, string> = {
            file_unavailable: '无法读取本地文件，请确认文件仍在原目录且有读取权限，再点击“重试”。',
            workspace_unavailable: '无法访问文档所在的工作目录，请连接生成文档时使用的本地工具后重试。',
            path_outside_workspace: '文件不在当前授权的工作目录内，请检查文件位置和目录权限。',
            not_regular_file: '该产物不是可读取的普通文件，请检查文件。',
            file_too_large: '文档超过读取大小限制（2 MB），请缩小文件后重试。',
            read_failed: '文档暂时读取失败，请稍后点击“重试”。',
        };
        if (messages[message]) throw new Error(messages[message]);
        if (/[\u4e00-\u9fff]/.test(message)) throw error;
        throw new Error('暂时无法连接本地工具，请确认本地工具正在运行，再点击“重试”。');
    }
}
async function readLocalDocument(material: DocumentMaterial, metadataOnly: boolean) {
    if (material.externalResearch) {
        const file = material.externalResearch;
        const gateway = await get<GatewayStatus>('/local-gateway/status');
        if (!gateway.online) throw new Error('本地工具（Gateway）离线，请连接后重试');
        if (gateway.gateway_id !== file.gatewayId) throw new Error('请连接生成调研报告的原 Gateway');
        if (!/^wsref_[a-f0-9-]{36}$/.test(file.workspaceRef) || !file.relativePath || file.relativePath.split('/').some(part => !part || part === '..' || part === '.') || /[\\\x00]/.test(file.relativePath)) throw new Error('调研材料目录引用无效');
        const directory = await localGet<Workspace>(`/workspaces/resolve?${new URLSearchParams({ workspace_ref: file.workspaceRef })}`);
        if (directory.workspace_ref !== file.workspaceRef) throw new Error('调研目录未授权，请返回 Cosignal 重新绑定');
        const params = new URLSearchParams({ workspace_ref: file.workspaceRef, path: file.relativePath });
        const info = await localGet<{ type: string; size: number }>(`/files/stat?${params}`);
        if (info.type !== 'file' || info.size !== file.size) throw new Error('调研原件已变化或缺失，请返回 Cosignal 登记新版本');
        const location = { root: directory.path, workspaceRef: file.workspaceRef, path: file.relativePath, sha256: file.sha256 };
        if (metadataOnly) return { content: '', ...location };
        const blob = await readExternalResearchBlob(file);
        return { content: await blob.text(), ...location };
    }

    if (material.gatewayFile) {
        const file = material.gatewayFile;
        const gateway = await get<GatewayStatus>('/local-gateway/status');
        if (!gateway.online) throw new Error('本地工具（Gateway）离线，请连接后重试');
        if (gateway.gateway_id !== file.gatewayId) throw new Error('当前 Gateway 与文件来源不一致，请连接原 Gateway 或重新选择文件');
        const params = new URLSearchParams({ workspace_ref: file.workspaceRef, path: file.name });
        await localGet(`/files/stat?${params}`);
        const location = { root: file.path.slice(0, -(file.name.length + 1)), workspaceRef: file.workspaceRef, path: file.name };
        if (metadataOnly) return { content: '', ...location };
        return { ...await localGet<{ content: string; sha256: string }>(`/files/content?${params}`), ...location };
    }
    if (!material.localFileRef || !material.workspaceRef || !material.gatewayId || !material.conversationId) throw new Error('文档来源信息不完整，请刷新文档列表后重试');
    const gateway = await get<GatewayStatus>('/local-gateway/status');
    if (!gateway.online) throw new Error('本地工具（Gateway）离线，请连接后重试');
    const gatewayChanged = gateway.gateway_id !== material.gatewayId;
    const reselectMessage = '无法确认当前工作目录中的文件是原文档，请重新选择文档';
    let directory: Workspace;
    const path = material.localFileRef.relativePath;
    // workspace_ref is a random ID persisted by the producing Gateway. Resolve
    // that exact binding; never fall back to a same-named path or bind a new one.
    try {
        directory = await localGet<Workspace>(`/workspaces/resolve?${new URLSearchParams({ workspace_ref: material.workspaceRef, conversation_id: material.conversationId, run_id: material.sourceRunId })}`);
        if (directory.workspace_ref !== material.workspaceRef) throw new Error(reselectMessage);
        const expectedPath = `${directory.path.replace(/\/$/, '')}/${path}`;
        if (material.filePath && material.filePath !== expectedPath) throw new Error('文档工作目录已变化，请重新生成');
        const info = await localGet<{ type: string }>(`/files/stat?${new URLSearchParams({ workspace_ref: directory.workspace_ref, path })}`);
        if (info.type !== 'file') throw new Error('本地产物不是文件');
    } catch (error) {
        if (gatewayChanged) throw new Error(reselectMessage);
        throw error;
    }
    const params = new URLSearchParams({ workspace_ref: directory.workspace_ref, path });
    if (metadataOnly) return { content: '', root: directory.path, workspaceRef: directory.workspace_ref, path };
    const result = await localGet<{ content: string; sha256: string }>(`/files/content?${params}`);
    if (!result.content.trim()) throw new Error('文档内容为空，请重新生成');
    return { content: result.content, sha256: result.sha256, root: directory.path, workspaceRef: directory.workspace_ref, path };
}
export async function checkWorkflowDocuments(materials: DocumentMaterial[] = []) {
    for (const material of materials) if (material.sourceType === 'LOCAL_FILE' || material.gatewayFile || material.externalResearch) await readWorkflowLocalDocument(material, !!material.gatewayFile);
}

async function readExternalResearchBlob(file: NonNullable<DocumentMaterial['externalResearch']>) {
    const blob = await localDocument(file.workspaceRef, file.relativePath);
    if (blob.size !== file.size || blob.size > 100 * 1024 * 1024) throw new Error('调研文件大小与登记版本不一致');
    const digest = await crypto.subtle.digest('SHA-256', await blob.arrayBuffer());
    const sha256 = [...new Uint8Array(digest)].map(value => value.toString(16).padStart(2, '0')).join('');
    if (sha256 !== file.sha256) throw new Error('调研文件内容已变化，请回到 Cosignal 登记新版本');
    return new Blob([blob], { type: file.mime });
}

export async function readWorkflowFile(material: DocumentMaterial) {
    const file = await readWorkflowLocalDocument(material, true);
    return { ...file, blob: material.externalResearch ? await readExternalResearchBlob(material.externalResearch) : await localDocument(file.workspaceRef!, file.path!) };
}


export function isEditableLocalDocument(material: DocumentMaterial) {
    return (material.sourceType === 'LOCAL_FILE' || !!material.gatewayFile) && /\.(md|markdown|txt|json|csv)$/i.test(material.gatewayFile?.name || material.localFileRef?.relativePath || '');
}
export async function overwriteWorkflowDocument(material: DocumentMaterial, content: string, expectedSHA256: string) {
    if (material.externalResearch || material.sourceType === 'EXTERNAL_RESEARCH') throw new Error('请回到 Cosignal 修改报告并登记新版本');
    const location = await readWorkflowLocalDocument(material, true);
    try {
        return await localGet<{ sha256: string }>('/files/write', { workspace_ref: location.workspaceRef, path: location.path, content, expected_sha256: expectedSHA256 });
    } catch (error) {
        const code = error instanceof Error ? error.message : '';
        if (code === 'file_changed') throw new Error('原文件已被其他操作修改。当前编辑内容已保留，请重新打开文档核对后再保存。');
        if (code === 'method_not_allowed' || code === 'not_found' || code.includes('缺少目录接口')) throw new Error('当前 Gateway 不支持保存文件，请更新 Gateway 后重试。');
        if (code === 'file_too_large') throw new Error('文档超过保存大小限制（2 MB）');
        throw new Error('本地文件保存失败，编辑内容已保留。请检查 Gateway 连接和文件写入权限后重试。');
    }
}

export async function revealWorkflowDocument(material: DocumentMaterial) {
    const file = await readWorkflowLocalDocument(material, true);
    try { await localGet('/files/action', { workspace_ref: file.workspaceRef, path: file.path, action: 'reveal' }); }
    catch { throw new Error('无法在 Finder 中显示，请确认使用 macOS 且 Gateway 已更新'); }
}
