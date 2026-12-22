export type FileTarget = { path: string; line?: number };

// This is presentation/path normalization, not authorization. Gateway remains
// responsible for realpath, symlink and workspace boundary enforcement.
export function resolveFileLink(href: string, root: string): FileTarget {
    let value = href;
    if (/^file:/i.test(value)) {
        const url = new URL(value);
        if (url.hostname && url.hostname !== 'localhost') throw new Error('不支持远程文件路径');
        value = url.pathname + url.hash;
    } else if (/^[a-z][a-z\d+.-]*:/i.test(value) || value.startsWith('//')) {
        throw new Error('不支持此文件链接');
    }
    const location = value.match(/(?:#L(\d+)(?:C\d+)?(?:-L?\d+)?|:(\d+)(?::\d+)?)$/);
    const line = location ? Number(location[1] || location[2]) : undefined;
    if (location) value = value.slice(0, location.index);
    try { value = decodeURIComponent(value); } catch { throw new Error('文件路径编码无效'); }
    if (!value || /[\x00-\x1f\\]/.test(value)) throw new Error('文件路径无效');
    const normalize = (path: string) => {
        const parts: string[] = [];
        for (const part of path.split('/')) {
            if (!part || part === '.') continue;
            if (part === '..') { if (!parts.length) throw new Error('文件不在当前工作目录内'); parts.pop(); }
            else parts.push(part);
        }
        return '/' + parts.join('/');
    };
    const base = normalize(root);
    const absolute = normalize(value.startsWith('/') ? value : `${base}/${value}`);
    const prefix = base === '/' ? '/' : base + '/';
    if (!absolute.startsWith(prefix) || absolute === base) throw new Error('文件不在当前工作目录内');
    return { path: absolute.slice(prefix.length), ...(line && Number.isSafeInteger(line) ? { line } : {}) };
}

export function isLocalFileLink(href: string): boolean {
    return !!href && !href.startsWith('#') && !href.startsWith('//') && (!/^[a-z][a-z\d+.-]*:/i.test(href) || /^file:/i.test(href));
}
