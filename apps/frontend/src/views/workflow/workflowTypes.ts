export type WorkflowNodeType = 'agent' | 'condition' | 'human-check' | 'competitive-research';
export type WorkflowNodeCategory = 'REVIEW' | 'EXECUTION';
export type WorkflowOutputType = 'TEXT' | 'MARKDOWN' | 'JSON' | 'HTML' | 'FILE' | 'LINK' | 'FORM';
export type WorkflowFileFormat = 'ANY' | 'PDF' | 'DOCX' | 'XLSX' | 'PPTX' | 'CSV' | 'IMAGE' | 'AUDIO' | 'VIDEO' | 'ZIP';

export interface WorkflowFileConfig {
    format?: WorkflowFileFormat;
    /** 命名要求仅作为配置声明，不执行模板或正则。 */
    fileNameRule?: string;
}

export interface WorkflowLinkConfig {
    purpose?: string;
    /** 地址要求仅作为配置声明，不触发访问或读取。 */
    addressRule?: string;
}
export type WorkflowFormFieldType = 'TEXT' | 'TEXTAREA' | 'SINGLE_SELECT' | 'MULTI_SELECT' | 'NUMBER' | 'DATE' | 'BOOLEAN';

export interface WorkflowFormField {
    /** 已有业务更新接口的字段名；key 为 Skill 输出键。 */
    targetField?: string;
    aiReview?: boolean;
    /** 当前表单中是否开启此字段的 AI 建议；缺省继承旧表单开关。 */
    aiSuggestions?: boolean;
    optionsSource?: 'USERS' | 'PROJECTS' | 'BUSINESS_LINES' | 'FUNCTIONAL_MODULES' | 'ITERATIONS';
    exclusiveOption?: string;
    key: string;
    label: string;
    type: WorkflowFormFieldType;
    required: boolean;
    placeholder?: string;
    options?: string[];
    optionLabels?: Record<string, string>;
}

export type WorkflowFormTargetType = 'REQUIREMENT' | 'BUG' | 'WORK_ITEM' | 'MISSION';

export interface WorkflowFormTarget {
    value: WorkflowFormTargetType;
    label: string;
    fields: WorkflowFormField[];
}

export interface WorkflowOutputSchema {
    mode?: 'ENTITY_FIELDS' | 'SCENARIO_FIELDS';
    profile?: 'ABEE_BASIC_INFO' | 'ABEE_COLLABORATION';
    /** 场景字段目录版本；旧配置缺省按该场景 legacyVersion 解释，不自动升级。 */
    profileVersion?: number;
    targetType?: WorkflowFormTargetType;
    submitMode?: 'USER_CONFIRM';
    aiSuggestions?: boolean;
    title: string;
    description?: string;
    fields: WorkflowFormField[];
}

export interface WorkflowOutputDeclaration {
    usage?: 'REFERENCE' | 'DELIVERABLE';
    id: string;
    type: WorkflowOutputType;
    name: string;
    required: boolean;
    instructions?: string;
    jsonSchema?: Record<string, unknown>;
    delivery?: 'INLINE' | 'MATERIALS';
    presentation?: WorkflowOutputPresentation;
    contextConfig?: WorkflowContextConfig;
    reviewConfig?: WorkflowReviewConfig;
    fileConfig?: WorkflowFileConfig;
    linkConfig?: WorkflowLinkConfig;
}

export type WorkflowOutputPresentation = 'DOCUMENT' | 'STRUCTURED' | 'FILE' | 'LINK' | 'FORM' | 'CONTEXT_LIST' | 'REVIEW_MATERIALS';

export interface WorkflowMaterial {
    artifactId: string;
    version: number;
    name: string;
    type: 'TEXT' | 'MARKDOWN' | 'HTML';
    source: 'GENERATED' | 'CONTEXT';
    content?: string;
    fileId?: string;
    category?: string;
    reason?: string;
    verificationStatus?: 'VERIFIED' | 'PENDING';
}

export interface WorkflowContextConfig {
    categories: Array<'BUSINESS_RULE' | 'HISTORICAL_REQUIREMENT' | 'PRODUCT_DOCUMENT'>;
    requireReason: boolean;
    allowExclude: boolean;
    requireVerifiedForCitation: boolean;
}
export interface WorkflowReviewConfig {
    sources: Array<'GENERATED' | 'CONTEXT'>;
    finalSelection: 'USER_SELECT';
    allowEmptyFinalSelection: boolean;
}
export type WorkflowBusinessAction = 'CONFIRM_OUTPUTS' | 'SAVE_BASIC_INFO' | 'CONFIRM_CONTEXT' | 'CONFIRM_PLAN' | 'SUBMIT_REVIEW_MATERIALS' | 'COMPLETE_TASK';
export type WorkflowScenarioStep = 'BASIC_INFO' | 'CONTEXT' | 'PLAN' | 'COLLABORATION' | 'REVIEW';
export interface WorkflowStepGate {
    affectDownstream?: boolean;
    allowEmptyDocuments?: boolean;
    classifyDocuments?: boolean;
    mode: 'USER_CONFIRM';
    actionLabel: string;
    action?: WorkflowBusinessAction;
}

export interface WorkflowPosition {
    x: number;
    y: number;
}

/** 配置合约：docs/specs/FEAT-5208-workflow-configuration.spec.md。 */
export interface WorkflowSkillBinding {
    id: string;
    skillId: string;
}

export interface WorkflowAgentConfiguration {
    id: string;
    name: string;
    description: string;
    instruction?: string;
    sourceAgentId?: string;
    /** 编辑时展示的来源版本；执行按 sourceAgentId 读取最新内容，不固定此版本。 */
    sourceAgentVersion?: string;
    capabilities: {
        skills: WorkflowSkillBinding[];
    };
}

export interface WorkflowNodeCapabilities {
    skills: WorkflowSkillBinding[];
    agents: WorkflowAgentConfiguration[];
}

export interface WorkflowNode {
    conversationPolicy?: { allowMultiple: boolean };
    id: string;
    type: WorkflowNodeType;
    /** 业务节点用途；旧配置缺省为执行节点。 */
    nodeCategory?: WorkflowNodeCategory;
    name: string;
    description: string;
    position: WorkflowPosition;
    capabilities?: WorkflowNodeCapabilities;
    /** 以下 agent* 与 skillIds 仅用于读取旧版配置；V2 使用 capabilities。 */
    agentId?: string;
    agentVersion?: string;
    agentScopeType?: 'PERSONAL' | 'ORGANIZATION' | 'BUSINESS_LINE';
    agentReadOnly?: boolean;
    instruction?: string;
    skillIds?: string[];
    inputMapping?: string;
    outputName?: string;
    outputType?: WorkflowOutputType;
    outputTypes?: WorkflowOutputType[];
    outputs?: WorkflowOutputDeclaration[];
    stepGate?: WorkflowStepGate;
    scenarioStep?: WorkflowScenarioStep;
    outputSchema?: WorkflowOutputSchema;
    conditionSource?: string;
    conditionInstruction?: string;
    conditionExpression?: string;
    missingBehavior?: string;
    reviewer?: string;
    reviewerUserId?: string;
    reviewerUserName?: string;
    checkInstruction?: string;
    timeout?: string;
    timeoutAction?: string;
}

export interface WorkflowEdge {
    id: string;
    source: string;
    sourceHandle?: string | null;
    target: string;
    targetHandle?: string | null;
}

export interface WorkflowGraph {
    /** 缺省或 1 表示旧单 Agent 格式，2 表示分层配置。 */
    schemaVersion?: 1 | 2;
    nodes: WorkflowNode[];
    edges: WorkflowEdge[];
}

export type WorkflowCreationMethod = 'BLANK' | 'TEMPLATE' | 'COPY';

export interface WorkflowEditorSeed {
    name: string;
    description: string;
    scene: string;
    creationMethod: WorkflowCreationMethod;
    scopeType?: 'PERSONAL' | 'ORGANIZATION';
    graph: WorkflowGraph;
}

export interface WorkflowDraft {
    id: string;
    name: string;
    description: string;
    scopeType: 'PERSONAL' | 'ORGANIZATION';
    scene: string;
    status: 'DRAFT' | 'PUBLISHED' | 'ARCHIVED';
    owner: string;
    ownerAvatarUrl?: string;
    nodeCount: number;
    callCount: number;
    favoriteCount: number;
    currentVersion?: string;
    binding?: string;
    bindings?: WorkflowExistingBinding[];
    isOwned: boolean;
    isFavorited: boolean;
    graph: WorkflowGraph;
    createdAt: string;
    updatedAt: string;
}

export interface WorkflowExistingBinding {
    templateId: string;
    templateName: string;
    nodeId: string;
    nodeName: string;
    isDefault: boolean;
}

export type WorkflowWritePayload = Pick<WorkflowDraft, 'name' | 'description' | 'scopeType' | 'scene' | 'graph'>;

export interface WorkflowBindingTarget {
    id: string;
    name: string;
    nodes: Array<{ id: string; name: string }>;
}

export type WorkflowPublishPayload = Record<string, never>;
