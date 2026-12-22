export interface SkillFrontmatterMetadata {
    skillKey: string;
    name: string;
    description: string;
}

function stripQuotes(value: string) {
    return value.trim().replace(/^['"]|['"]$/g, '').trim();
}

function readFrontmatterValue(frontmatter: string, key: string) {
    const lines = frontmatter.split(/\r?\n/);
    for (let index = 0; index < lines.length; index += 1) {
        const line = lines[index];
        const match = line.match(new RegExp(`^\\s*${key}:\\s*(.*)$`));
        if (!match) continue;
        const value = match[1] ?? '';
        if (value.trim() !== '|') {
            return stripQuotes(value);
        }
        const blockLines: string[] = [];
        for (let next = index + 1; next < lines.length; next += 1) {
            const blockLine = lines[next];
            if (/^\S/.test(blockLine) && blockLine.includes(':')) break;
            blockLines.push(blockLine.replace(/^ {2}/, ''));
        }
        return blockLines.join('\n').trim();
    }
    return '';
}

export function parseSkillFrontmatterMetadata(content: string): SkillFrontmatterMetadata {
    const normalized = content.replace(/^\ufeff/, '');
    const match = normalized.match(/^---\r?\n([\s\S]*?)\r?\n---/);
    const frontmatter = match?.[1] ?? '';
    const skillKey = readFrontmatterValue(frontmatter, 'name');
    return {
        skillKey,
        name: readFrontmatterValue(frontmatter, 'display_name') || skillKey,
        description: readFrontmatterValue(frontmatter, 'description'),
    };
}

