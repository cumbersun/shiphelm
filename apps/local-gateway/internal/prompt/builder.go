package prompt

// AgentSkillItem represents a skill item for Agent execution.
type AgentSkillItem struct {
	ID       string
	SkillKey string
	Name     string
}

// TaskDocumentInfo is a document embedded in a GateAI task prompt.
type TaskDocumentInfo struct {
	DocumentID string
	Title      string
	Body       string
}

// TaskMaterialInfo is a material (artifact) referenced by a task, downloaded to the local archive.
type TaskMaterialInfo struct {
	ArtifactID     string
	TaskID         string
	Name           string
	FileName       string
	LocalPath      string // 本地归档路径，下载失败时为空
	DownloadFailed bool
}

// TaskNexusKnowledgeInfo is the Nexus wiki bound to the task's project.
type TaskNexusKnowledgeInfo struct {
	WikiID   string
	WikiName string
	Enabled  bool
}

// TaskDetailInfo is the task detail fetched by local-gateway before launching an agent.
type TaskDetailInfo struct {
	ID                     string
	RequirementID          string
	RequirementNodeID      string
	CardID                 string
	RequirementTitle       string
	RequirementDescription string
	SkillKey               string
	SkillName              string
	ContextText            string
	ExpectedOutput         string
	TraceID                string
	TraceDocPath           string
	TraceDocsBranch        string
	TraceStatus            string
	TraceStatusText        string
	Documents              []TaskDocumentInfo
	DocumentsBodyOmitted   bool
	Materials              []TaskMaterialInfo
	NexusKnowledge         *TaskNexusKnowledgeInfo
}
