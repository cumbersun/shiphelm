import type { FileInMessage } from '@/hooks/useLimenThreadStream';

/**
 * T16：建 Bug 嵌图证据。与 T9-A5 的 <mentions> 块同构——图片的平台永久 URL
 * 由前端附在消息文本尾部，模型直接用块内 platform_url 写 <img>，不用反查
 * limen 沙箱文件系统（沙箱路径对 Codrive 平台不可见）。
 * 只收平台上传成功（有 platform_url）的图片；上传失败的走降级，不进块，
 * 模型仍能通过 limen 侧看到图内容，只是建 Bug 时嵌不了图。
 */

const ATTACHMENTS_BLOCK_RE = /\n?<attachments>.*?<\/attachments>/gs;
const UPLOADED_FILES_BLOCK_RE = /\n?<uploaded_files>.*?<\/uploaded_files>/gs;

export function formatAttachmentsBlock(files: FileInMessage[]): string {
    const withUrl = files.filter((f) => f.platform_url);
    if (withUrl.length === 0) return '';
    const payload = withUrl.map((f) => ({ filename: f.filename, platform_url: f.platform_url }));
    return `\n<attachments>${JSON.stringify(payload)}</attachments>`;
}

/**
 * T103（插队bug：上传 xls + 说"创建bug"，AI 完全不知道有附件）：非图片文件（xls/csv/html等）
 * 从不带 platform_url（那个字段只服务建Bug嵌图场景），永远不会出现在 formatAttachmentsBlock
 * 里，导致模型在文本层面对这类附件完全无感——沙箱里确实有文件（is_current_turn_upload），
 * 但模型看不到任何信号提示"这轮有文件"。这里补一个不依赖 platform_url 的轻量信号块：
 * 只要是本轮上传成功的文件就报文件名+扩展名。
 *
 * T106（插队bug：截图批量建需求完全无响应）：图片附件之前被排除在这个块之外（当时以为
 * <attachments> 块已经够用），但那个块的 system_prompt 语义是"建Bug嵌图元信息，无建Bug
 * 意图时忽略"——用户说"按图建需求"时模型会按指令把图片信号也一起忽略掉，导致图片和非
 * 图片附件一样在文本层面"看不见"。现在两个块各司其职、不再互斥：uploaded_files=存在信号
 * （所有本轮上传文件，含图片），attachments=建Bug嵌图专用元信息（含 platform_url 的图片）。
 * 同一张图片会同时出现在两个块里，这是有意为之，不是重复冗余。
 */
export function formatUploadedFilesBlock(files: FileInMessage[]): string {
    const uploaded = files.filter((f) => f.is_current_turn_upload);
    if (uploaded.length === 0) return '';
    const payload = uploaded.map((f) => ({ filename: f.filename, extension: f.extension }));
    return `\n<uploaded_files>${JSON.stringify(payload)}</uploaded_files>`;
}

/** UI 回显（用户气泡/历史标题）时剥掉这两个块——模型要看，用户不用看。 */
export function stripAttachmentsBlock(text: string): string {
    return text.replace(ATTACHMENTS_BLOCK_RE, '').replace(UPLOADED_FILES_BLOCK_RE, '');
}
