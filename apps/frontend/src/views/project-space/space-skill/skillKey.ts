function stableHash(value: string) {
    let hash = 5381;
    for (const char of value) {
        hash = ((hash << 5) + hash) + (char.codePointAt(0) || 0);
        hash >>>= 0;
    }
    return hash.toString(36);
}

export function stableSkillKey(value: string) {
    const raw = value.trim();
    if (!raw) return 'skill-empty';

    const normalized = raw.normalize('NFKD');
    const parts: string[] = [];
    let startsWithEncoded = false;
    for (const char of normalized) {
        const lower = char.toLowerCase();
        if (/[\u0300-\u036f]/.test(lower)) continue;
        if (/[a-z0-9]/.test(lower)) {
            parts.push(lower);
        } else if (lower === '-' || lower === '_' || /\s/.test(lower)) {
            parts.push('-');
        } else {
            const code = char.codePointAt(0);
            if (code) {
                if (parts.length === 0) startsWithEncoded = true;
                if (parts.length && parts[parts.length - 1] !== '-') parts.push('-');
                parts.push(`u${code.toString(36)}`);
                parts.push('-');
            }
        }
    }

    const slug = parts.join('').replace(/-+/g, '-').replace(/^-+|-+$/g, '');
    const key = slug || `skill-${stableHash(raw)}`;
    return /^[a-z]/.test(key) && !startsWithEncoded ? key : `skill-${key}`;
}
