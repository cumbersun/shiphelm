import { get, localGet, LocalGatewayError, type GatewayStatus } from '../local-conversation/api';
import type { GatewayDocument } from './runtimeApi';

export async function pickWorkflowFile(): Promise<GatewayDocument | undefined> {
    const gateway = await get<GatewayStatus>('/local-gateway/status');
    if (!gateway.online || !gateway.gateway_id) throw new Error('请先连接本机 Gateway，再选择文件');
    try {
        const result = await localGet<{ cancelled: boolean; file?: Omit<GatewayDocument, 'gatewayId'> }>('/files/pick', {}, 300000);
        if (result.cancelled) return undefined;
        if (!result.file?.workspaceRef || !result.file.path) throw new Error('文件选择结果无效，请更新 Gateway 后重试');
        const current = await get<GatewayStatus>('/local-gateway/status');
        if (current.gateway_id !== gateway.gateway_id || !current.online) throw new Error('Gateway 连接已变化，请重新选择文件');
        return { ...result.file, gatewayId: gateway.gateway_id };
    } catch (error) {
        if (error instanceof LocalGatewayError && [404, 405].includes(error.status)) throw new Error('当前 Gateway 不支持文件选择，请更新并重启 Gateway');
        if (error instanceof LocalGatewayError && error.message === 'file_picker_busy') throw new Error('文件选择窗口已打开，请先完成或取消选择');
        if (error instanceof LocalGatewayError && error.message === 'unsupported_document_format') throw new Error('暂不支持此文件格式，请选择文档或图片');
        if (error instanceof LocalGatewayError && error.message === 'file_too_large') throw new Error('文件不能超过 100 MiB');
        if (error instanceof LocalGatewayError && error.message === 'sensitive_file') throw new Error('不能关联此文件，请选择普通文档');
        if (error instanceof LocalGatewayError && error.message === 'file_picker_unavailable') throw new Error('无法打开系统文件选择框，请确认使用 macOS 且 Gateway 正常运行');
        if (error instanceof TypeError) throw new Error('无法连接本机 Gateway，请检查服务后重试');
        throw error;
    }
}
