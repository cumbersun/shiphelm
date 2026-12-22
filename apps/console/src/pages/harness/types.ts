import type { RecordMetadata } from '@/components/ui/record-columns';

export interface HarnessRecordMetadata {
    created_at?: string | null;
    created_by?: string | null;
    updated_at?: string | null;
    updated_by?: string | null;
}
export function harnessMetadata(row: HarnessRecordMetadata): RecordMetadata {
    return { createdAt: row.created_at, createdUser: row.created_by, updatedAt: row.updated_at, updatedUser: row.updated_by };
}

/** Existing ISH management protocol. Console never receives gateway credentials. */
export interface Identity { username: string; role: 'admin' | 'editor' | 'viewer' }
export interface PublicConfig { selfServicePublications?: boolean; trialEnabled?: boolean; skillsEnabled?: boolean; systemMcpsEnabled?: boolean; copyEnabled?: boolean; importEnabled?: boolean; lifecycleEnabled?: boolean; exportEnabled?: boolean; debugMode?: string }
export interface Publication extends HarnessRecordMetadata { version?: string; revision: number; history?: {version: string; revision: number; actor: string; rollback: boolean; created_at: string}[] }
export interface Expert extends HarnessRecordMetadata {
    key: string; name?: string; version: string; active: boolean; originalPackage?: boolean;
    model: string; declaredModel?: string; skills: string[]; tools: string[]; owner?: string;
    capabilities?: {read?: boolean; edit?: boolean; publish?: boolean; manage?: boolean; delete?: boolean};
    lifecycle?: HarnessRecordMetadata & {state: 'enabled' | 'disabled' | 'archived'; revision: number}; publication?: Publication;
}
export interface Catalog { experts: Expert[]; assistants: {key: string; name: string; expert: string; status: string}[] }
export interface ModelProfile {
    name: string; display_name?: string; physicalModel?: string; business?: string; rule?: string;
    parameters?: Record<string, unknown>;
    thinking_level_config: {supported: boolean; allowed: string[]; default: string | null};
}
export interface ChildConfiguration {
    name: string; description: string; prompt: string; modelName: string;
    enabledTools: string[]; maxTurns: number; timeoutSeconds: number;
}
export interface Configuration {
    name: string; description: string; modelName: string; thinkingLevel?: string;
    enabledTools: string[]; children: ChildConfiguration[];
}
export interface SkillBinding {skill_id: string; inject_prompt: boolean}
/** One selectable tool as grouped by ISH; availability is absent when the deployment does not report it. */
export interface ToolDetail {name: string; group: 'builtin' | 'business' | 'mcp' | 'other'; description?: string;
    service?: {key: string; name: string}; available?: boolean; reason?: string}
export interface Detail {
    expert: string; base_version: string; name: string; model: string; tools: string[];
    active: boolean; prompt: string; capabilities: Expert['capabilities'];
    packageEditor?: {
        bindings: SkillBinding[];
        available: {skill_id: string; description?: string; files?: {path: string; bytes: number; sha256: string; content: string | null}[]}[];
        configuration: {key: string; models: string[]; modelProfiles?: ModelProfile[]; thinkingLevels?: string[];
            tools: string[]; childTools?: string[]; toolDetails?: ToolDetail[]; disabledTools: string[]; childDisabledTools?: Record<string, string[]>;
            modelEditingLocked?: boolean; values: Configuration};
    };
}
export interface EditorValues {prompt: string; configuration?: Configuration; skillBindings?: SkillBinding[]}
export interface Draft {id: string; revision: number; expert: string}
export interface Activation {expert: string; version: string; publicationRevision: number; activated: boolean}
export interface OwnedDraft extends Draft {base_version: string; prompt: string; packageEditor?: Detail['packageEditor']}
export interface AccessPolicy {key: string; owner: string | null; revision: number; editors?: string[]; viewers?: string[]; capabilities: Expert['capabilities']}
export interface Lifecycle {expert: string; state: 'enabled' | 'disabled' | 'archived'; revision: number; references: {routes: string[]; configured: string[]; drafts: string[]}; history: {previous_state: string; state: string; actor: string; reason: string; created_at: string}[]}
