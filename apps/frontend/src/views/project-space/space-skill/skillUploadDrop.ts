export type SkillDropUploadMode = 'zip' | 'folder';

export interface SkillUploadFileLike {
    name: string;
    type?: string;
}

interface DroppedFileSystemEntry {
    isFile: boolean;
    isDirectory: boolean;
    name: string;
}

interface DroppedFileEntry extends DroppedFileSystemEntry {
    file: (successCallback: (file: File) => void, errorCallback?: (error: DOMException) => void) => void;
}

interface DroppedDirectoryEntry extends DroppedFileSystemEntry {
    createReader: () => {
        readEntries: (
            successCallback: (entries: DroppedFileSystemEntry[]) => void,
            errorCallback?: (error: DOMException) => void,
        ) => void;
    };
}

export function isZipSkillUploadFile(file: SkillUploadFileLike) {
    const name = file.name.trim().toLowerCase();
    return name.endsWith('.zip') || file.type === 'application/zip' || file.type === 'application/x-zip-compressed';
}

export function resolveSkillDropUploadMode(files: SkillUploadFileLike[]): SkillDropUploadMode | null {
    if (files.length === 0) return null;
    if (files.length === 1 && isZipSkillUploadFile(files[0])) return 'zip';
    return 'folder';
}

export function skillUploadDisplayName(params: {
    mode?: SkillDropUploadMode | null;
    fileName?: string | null;
    folderName?: string | null;
    rootDir?: string | null;
}) {
    if (params.mode === 'folder') {
        const name = String(params.folderName || params.rootDir || params.fileName || '').trim();
        return name.replace(/\.zip$/i, '');
    }
    return String(params.fileName || params.folderName || params.rootDir || '').trim();
}

export function getSkillUploadRelativePath(file: File) {
    const path = (file as File & { relativePath?: string; webkitRelativePath?: string }).relativePath
        || (file as File & { webkitRelativePath?: string }).webkitRelativePath
        || file.name;
    return path.replace(/\\/g, '/');
}

export function attachSkillUploadRelativePath<T extends File>(file: T, relativePath: string): T {
    const normalized = relativePath.replace(/\\/g, '/').replace(/^\/+/, '');
    if (!normalized) return file;
    Object.defineProperty(file, 'relativePath', {
        value: normalized,
        configurable: true,
    });
    return file;
}

function getDroppedEntry(item: DataTransferItem) {
    const entryGetter = (item as DataTransferItem & {
        webkitGetAsEntry?: () => DroppedFileSystemEntry | null;
    }).webkitGetAsEntry;
    return entryGetter?.call(item) ?? null;
}

async function readDroppedFile(entry: DroppedFileEntry, relativePath: string) {
    return new Promise<File>((resolve, reject) => {
        entry.file(
            (file) => resolve(attachSkillUploadRelativePath(file, relativePath || file.name)),
            (error) => reject(error),
        );
    });
}

async function readDroppedDirectory(entry: DroppedDirectoryEntry, prefix: string): Promise<File[]> {
    const reader = entry.createReader();
    const batches: DroppedFileSystemEntry[] = [];
    while (true) {
        const entries = await new Promise<DroppedFileSystemEntry[]>((resolve, reject) => {
            reader.readEntries(resolve, reject);
        });
        if (entries.length === 0) break;
        batches.push(...entries);
    }
    const files = await Promise.all(batches.map((child) => collectDroppedEntryFiles(child, prefix)));
    return files.flat();
}

async function collectDroppedEntryFiles(entry: DroppedFileSystemEntry, parentPath = ''): Promise<File[]> {
    const relativePath = `${parentPath}${entry.name}`;
    if (entry.isFile) {
        return [await readDroppedFile(entry as DroppedFileEntry, relativePath)];
    }
    if (entry.isDirectory) {
        return readDroppedDirectory(entry as DroppedDirectoryEntry, `${relativePath}/`);
    }
    return [];
}

export async function collectSkillUploadDroppedFiles(dataTransfer: DataTransfer) {
    const items = Array.from(dataTransfer.items ?? []);
    const entries = items.map(getDroppedEntry).filter((entry): entry is DroppedFileSystemEntry => Boolean(entry));
    if (entries.length > 0) {
        const files = await Promise.all(entries.map((entry) => collectDroppedEntryFiles(entry)));
        return files.flat();
    }
    return Array.from(dataTransfer.files ?? []);
}
