/** Match the existing ISH original-package envelope; decoding and ZIP checks remain server-side. */
export const MAX_PACKAGE_BYTES = 2 * 1024 * 1024;
export function fileBase64(file: File): Promise<string> {
    return new Promise((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = () => resolve(String(reader.result).split(',')[1]);
        reader.onerror = () => reject(new Error('未能读取所选文件，请重新选择。'));
        reader.readAsDataURL(file);
    });
}
export function saveZip(blob: Blob, filename: string) {
    if (blob.type !== 'application/zip' || blob.size < 1 || blob.size > MAX_PACKAGE_BYTES) throw new Error('下载内容格式或大小异常，请重新读取。');
    const url = URL.createObjectURL(blob), link = document.createElement('a');
    link.href = url; link.download = filename; document.body.append(link); link.click(); link.remove();
    setTimeout(() => URL.revokeObjectURL(url), 30000);
}
