/**
 * T107：从剪贴板数据里取出真实文件（截图工具截图/Finder 复制文件都会填充 `files`；
 * 浏览器内右键复制图片这类走 `items` 里 `kind === 'file'` 的项）。纯文本粘贴时
 * 两者都拿不到文件，返回空数组——调用方据此判断要不要拦截原生粘贴行为。
 */
export function extractFilesFromClipboard(clipboardData: DataTransfer): File[] {
    if (clipboardData.files?.length) {
        return Array.from(clipboardData.files);
    }
    return Array.from(clipboardData.items ?? [])
        .filter((item) => item.kind === 'file')
        .map((item) => item.getAsFile())
        .filter((file): file is File => file !== null);
}
