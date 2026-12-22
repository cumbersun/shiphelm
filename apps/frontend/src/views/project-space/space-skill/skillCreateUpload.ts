import JSZip from 'jszip';
import { stableSkillKey } from './skillKey';
import { parseSkillFrontmatterMetadata } from './skillFrontmatter';
import type { ParsedUploadItem } from './types';

const MAX_UPLOAD_BYTES = 20 * 1024 * 1024;

export function validateUploadedSkillContent(content: string) {
    const normalized = content.replace(/^\ufeff/, '');
    const frontmatter = normalized.match(/^---\r?\n[\s\S]*?\r?\n---[ \t]*(?:\r?\n|$)/);
    if (!frontmatter) {
        throw new Error('不是标准的 SKILL.md：文件开头需有用 --- 包围的元信息，并填写 name 和 description');
    }
    const metadata = parseSkillFrontmatterMetadata(normalized);
    if (!metadata.skillKey.trim()) throw new Error('不是标准的 SKILL.md：元信息中缺少非空 name（技能名称）');
    if (!metadata.description.trim()) throw new Error('不是标准的 SKILL.md：元信息中缺少非空 description（技能说明）');
    if (!normalized.slice(frontmatter[0].length).trim()) throw new Error('不是标准的 SKILL.md：元信息后需填写技能正文（执行说明）');
    return metadata;
}

function filenameToSkillName(filename: string) {
    return filename.replace(/\.[^.]+$/, '').trim() || '未命名 Skill';
}

export async function parseSingleMarkdown(file: File): Promise<ParsedUploadItem> {
    if (file.size > MAX_UPLOAD_BYTES) throw new Error('单个上传内容不能超过 20 MB');
    if (file.name.toLowerCase() !== 'skill.md') throw new Error('请上传文件名为 SKILL.md 的技能文件');
    const content = await file.text();
    const meta = validateUploadedSkillContent(content);
    const folderName = meta.name || filenameToSkillName(file.name) || 'skill';
    const rootDir = stableSkillKey(meta.skillKey || meta.name || folderName) || 'skill';
    const zip = new JSZip();
    zip.file(`${rootDir}/SKILL.md`, content);
    const zipBlob = await zip.generateAsync({ type: 'blob' });
    const zipFile = new File([zipBlob], `${rootDir}.zip`, { type: 'application/zip' });
    return {
        id: `markdown-${file.name}-${file.lastModified}`,
        folderName,
        files: [file],
        rootDir,
        skillDir: rootDir,
        skillPath: `${rootDir}/SKILL.md`,
        uploadMode: 'zip',
        sourceZipFile: zipFile,
        parsedSkillKey: meta.skillKey,
        parsedName: meta.name || folderName,
        parsedDescription: meta.description || '',
        skillContent: content,
    };
}

export function resolveUploadedSkillKey(item: Pick<ParsedUploadItem, 'parsedSkillKey' | 'parsedName' | 'folderName'>): string {
    return stableSkillKey(item.parsedSkillKey || item.parsedName || item.folderName);
}

export function resolveUploadedSkillName(item: Pick<ParsedUploadItem, 'parsedName'>, skillKey: string): string {
    return item.parsedName?.trim() || skillKey;
}

function normalizeZipPath(path: string) {
    return path.replace(/\\/g, '/').replace(/^\/+|\/+$/g, '');
}

function isIgnoredZipPath(path: string) {
    return path.split('/').some((part) => {
        const normalized = part.trim().toLowerCase();
        return normalized === '' || normalized === '__macosx' || normalized === '.ds_store' || normalized.startsWith('._');
    });
}

function assertUploadSize(files: File[]) {
    const total = files.reduce((size, file) => size + file.size, 0);
    if (total > MAX_UPLOAD_BYTES) throw new Error('单个上传内容不能超过 20 MB');
}

export async function parseSingleZip(file: File): Promise<ParsedUploadItem> {
    assertUploadSize([file]);
    const zip = await JSZip.loadAsync(await file.arrayBuffer());
    const skillFiles = Object.values(zip.files)
        .filter((entry) => !entry.dir)
        .map((entry) => normalizeZipPath(entry.name))
        .filter((path) => path && !path.includes('../') && !isIgnoredZipPath(path) && path.split('/').pop()?.toLowerCase() === 'skill.md')
        .sort();
    if (skillFiles.length === 0) throw new Error(`${file.name} 中未找到 SKILL.md`);
    if (skillFiles.length > 1) throw new Error('新建 Skill 仅支持单个 Skill，请上传只包含一个 SKILL.md 的 zip');
    const skillPath = skillFiles[0];
    const entry = zip.file(skillPath);
    if (!entry) throw new Error(`${file.name} 中未找到 SKILL.md`);
    const content = await entry.async('string');
    const meta = validateUploadedSkillContent(content);
    const skillDir = skillPath.split('/').slice(0, -1).join('/');
    const folderName = skillDir.split('/').filter(Boolean).pop() || meta.name || filenameToSkillName(file.name);
    return {
        id: `zip-${file.name}-${skillPath}`,
        folderName,
        files: [file],
        rootDir: filenameToSkillName(file.name),
        skillDir,
        skillPath,
        uploadMode: 'zip',
        sourceZipFile: file,
        parsedSkillKey: meta.skillKey,
        parsedName: meta.name || folderName,
        parsedDescription: meta.description || '',
        skillContent: content,
    };
}
