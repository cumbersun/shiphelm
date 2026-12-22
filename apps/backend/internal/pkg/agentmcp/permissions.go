package agentmcp

import (
	"path"
	"sort"
	"strings"
)

// RoutePermissionMapping is a one-way authorization adapter from a private
// Agent route to an existing Web/API permission boundary. Web routes never
// depend on these mappings. AGENT_* permission items remain route catalog
// records only and must not receive independent permission-group grants.
type RoutePermissionMapping struct {
	AgentKey       string
	Path           string
	Method         string
	PlatformKeys   []string
	PlatformPath   string
	PlatformMethod string
}

var routePermissionMappings = []RoutePermissionMapping{
	{AgentKey: "AGENT_TOPIC_ROOMS_LIST", Path: "/api/agent/topic/rooms", Method: "GET", PlatformPath: "/api/topic/rooms", PlatformMethod: "GET"},
	{AgentKey: "AGENT_TOPIC_TOPICS_LIST", Path: "/api/agent/topic/rooms/*/topics", Method: "GET", PlatformPath: "/api/topic/rooms/:roomId/topics", PlatformMethod: "GET"},
	{AgentKey: "AGENT_TOPIC_MESSAGES_LIST", Path: "/api/agent/topic/topics/*/messages", Method: "GET", PlatformPath: "/api/topic/topics/:topicId/messages", PlatformMethod: "GET"},
	{AgentKey: "AGENT_TOPIC_DOCUMENTS_LIST", Path: "/api/agent/topic/topics/*/documents", Method: "GET", PlatformPath: "/api/topic/topics/:topicId/documents", PlatformMethod: "GET"},
	{AgentKey: "AGENT_TOPIC_ARTIFACTS_LIST", Path: "/api/agent/topic/topics/*/artifacts", Method: "GET", PlatformPath: "/api/topic/artifacts/by-topic/:topicId", PlatformMethod: "GET"},
	{AgentKey: "AGENT_TOPIC_TOPICS_GET", Path: "/api/agent/topic/topics/*", Method: "GET", PlatformPath: "/api/topic/topics/:topicId", PlatformMethod: "GET"},
	{AgentKey: "AGENT_TOPIC_DOCUMENTS_GET", Path: "/api/agent/topic/documents/*", Method: "GET", PlatformPath: "/api/topic/topics/:topicId/documents", PlatformMethod: "GET"},
	{AgentKey: "AGENT_TOPIC_ARTIFACTS_GET", Path: "/api/agent/topic/artifacts/*", Method: "GET", PlatformPath: "/api/topic/artifacts/:artifactId", PlatformMethod: "GET"},
	{AgentKey: "AGENT_TOPIC_CREATE", Path: "/api/agent/topic/rooms/*/topics", Method: "POST", PlatformPath: "/api/topic/rooms/:roomId/topics", PlatformMethod: "POST"},
	{AgentKey: "AGENT_TOPIC_UPDATE", Path: "/api/agent/topic/topics/*", Method: "PATCH", PlatformPath: "/api/topic/topics/:topicId", PlatformMethod: "PATCH"},
	{AgentKey: "AGENT_TOPIC_DOCUMENT_CREATE", Path: "/api/agent/topic/topics/*/documents", Method: "POST", PlatformPath: "/api/topic/topics/:topicId/documents", PlatformMethod: "POST"},
	{AgentKey: "AGENT_TOPIC_DOCUMENT_UPDATE", Path: "/api/agent/topic/documents/*", Method: "PATCH", PlatformPath: "/api/topic/documents/:docId", PlatformMethod: "PATCH"},
	{AgentKey: "AGENT_TOPIC_DISCUSSION", Path: "/api/agent/topic/topics/*/discussions", Method: "POST", PlatformPath: "/api/topic/topics/:topicId/messages", PlatformMethod: "POST"},
	{AgentKey: "AGENT_ITERATION_CALENDAR_UPDATE", Path: "/api/agent/iteration-calendars/*", Method: "PATCH", PlatformPath: "/api/iteration-calendars/:iterationId", PlatformMethod: "PATCH"},
	{AgentKey: "AGENT_ITERATION_PREVIEW", Path: "/api/agent/iteration-calendars:preview", Method: "POST", PlatformPath: "/api/iteration-calendars/preview", PlatformMethod: "POST"},
	{AgentKey: "AGENT_ITERATION_CREATE", Path: "/api/agent/iterations", Method: "POST", PlatformPath: "/api/iterations", PlatformMethod: "POST"},
	{AgentKey: "AGENT_ITERATION_UPDATE", Path: "/api/agent/iterations/*", Method: "PATCH", PlatformPath: "/api/iterations/:id", PlatformMethod: "PATCH"},
	{AgentKey: "AGENT_ITERATION_BATCH", Path: "/api/agent/iteration-calendars:batch", Method: "POST", PlatformPath: "/api/iteration-calendars/batch", PlatformMethod: "POST"},
	{AgentKey: "AGENT_NODE_ROLLBACK", Path: "/api/agent/requirements/*/nodes/*/rollback", Method: "POST", PlatformPath: "/api/requirements/:id/cards/:cardId/rollback", PlatformMethod: "POST"},
	{AgentKey: "AGENT_NODE_COMPLETE_OWN_PART", Path: "/api/agent/requirements/*/nodes/*/own-part", Method: "POST", PlatformPath: "/api/requirements/:id/cards/:cardId/my-part/complete", PlatformMethod: "POST"},
	{AgentKey: "AGENT_FEEDBACK_CREATE", Path: "/api/agent/feedbacks", Method: "POST", PlatformPath: "/api/feedbacks", PlatformMethod: "POST"},
	{AgentKey: "AGENT_FEEDBACK_SAVE", Path: "/api/agent/feedbacks/*/draft", Method: "PATCH", PlatformPath: "/api/feedbacks/:id", PlatformMethod: "PATCH"},
	{AgentKey: "AGENT_FEEDBACK_ACT", Path: "/api/agent/feedbacks/*/actions", Method: "POST", PlatformPath: "/api/feedbacks/:id/actions", PlatformMethod: "POST"},
	{AgentKey: "AGENT_FEEDBACK_DELETE", Path: "/api/agent/feedbacks/*/delete", Method: "POST", PlatformPath: "/api/feedbacks/:id", PlatformMethod: "DELETE"},
	{AgentKey: "AGENT_FEEDBACK_LINK", Path: "/api/agent/feedbacks/*/links", Method: "POST", PlatformPath: "/api/feedbacks/:id/links", PlatformMethod: "POST"},
	{AgentKey: "AGENT_FEEDBACK_UNLINK", Path: "/api/agent/feedbacks/*/links/*", Method: "DELETE", PlatformPath: "/api/feedbacks/:id/links/:linkId", PlatformMethod: "DELETE"},
	{AgentKey: "AGENT_FEEDBACK_CREATE_BUG", Path: "/api/agent/feedbacks/*/bugs", Method: "POST", PlatformPath: "/api/feedbacks/:id/bugs", PlatformMethod: "POST"},
	{AgentKey: "AGENT_FEEDBACK_CREATE_REQUIREMENT", Path: "/api/agent/feedbacks/*/requirements", Method: "POST", PlatformPath: "/api/requirements", PlatformMethod: "POST"},
	{AgentKey: "AGENT_PROJECT_DOCUMENT_GET", Path: "/api/agent/projects/*/materials/*", Method: "GET", PlatformPath: "/api/projects/:id", PlatformMethod: "GET"},
	{AgentKey: "AGENT_BUG_DOCUMENT_GET", Path: "/api/agent/bugs/*/documents/*", Method: "GET", PlatformPath: "/api/bugs/:id/documents/:documentId/content", PlatformMethod: "GET"},
	{AgentKey: "AGENT_MISSION_LIST", Path: "/api/agent/missions:search", Method: "POST", PlatformPath: "/api/query/search", PlatformMethod: "POST"},
	{AgentKey: "AGENT_MISSION_GET", Path: "/api/agent/missions/*", Method: "GET", PlatformPath: "/api/missions/:id", PlatformMethod: "GET"},
	{AgentKey: "AGENT_MISSION_CREATE", Path: "/api/agent/missions", Method: "POST", PlatformPath: "/api/missions", PlatformMethod: "POST"},
	{AgentKey: "AGENT_MISSION_UPDATE", Path: "/api/agent/missions/*", Method: "PATCH", PlatformPath: "/api/missions/:id", PlatformMethod: "PATCH"},
	{AgentKey: "AGENT_MISSION_DELETE", Path: "/api/agent/missions/*", Method: "DELETE", PlatformPath: "/api/missions/:id", PlatformMethod: "DELETE"},
	{AgentKey: "AGENT_MISSION_RESULT", Path: "/api/agent/missions/*/acceptance/result", Method: "POST", PlatformPath: "/api/missions/:id/acceptance/result", PlatformMethod: "PUT"},
	{AgentKey: "AGENT_MISSION_ACTION", Path: "/api/agent/missions/*/acceptance/actions", Method: "POST", PlatformPath: "/api/missions/:id", PlatformMethod: "PATCH"},
	{AgentKey: "AGENT_ARTIFACT_GET", Path: "/api/agent/artifacts/*", Method: "GET", PlatformPath: "/api/artifacts/:artifact_id/content", PlatformMethod: "GET"},
	// 上传两步都单向映射到既有的人工上传权限 POST /api/requirements/:id/artifacts，
	// 不新增 scope、不接受独立授权。段数与通配都要能对上 matchRoute 的逐段匹配。
	{AgentKey: "AGENT_ARTIFACT_UPLOAD_PREPARE", Path: "/api/agent/work-items/*/artifact-uploads:prepare", Method: "POST", PlatformPath: "/api/requirements/:id/artifacts", PlatformMethod: "POST"},
	{AgentKey: "AGENT_WORK_ITEM_ARTIFACT_CREATE_TEXT", Path: "/api/agent/work-items/*/artifacts", Method: "POST", PlatformPath: "/api/requirements/:id/artifacts", PlatformMethod: "POST"},
	{AgentKey: "AGENT_WORK_ITEM_ARTIFACT_CREATE_LINK", Path: "/api/agent/work-items/*/artifacts/links", Method: "POST", PlatformPath: "/api/requirements/:id/artifacts/links", PlatformMethod: "POST"},
	{AgentKey: "AGENT_WORK_ITEM_ARTIFACT_UPDATE", Path: "/api/agent/work-items/*/artifacts/*", Method: "PATCH", PlatformPath: "/api/requirements/:id/artifacts/:artifactId", PlatformMethod: "PATCH"},
	{AgentKey: "AGENT_WORK_ITEM_ARTIFACT_FINALIZE", Path: "/api/agent/work-items/*/artifacts/*/finalization", Method: "POST", PlatformPath: "/api/requirements/:id/artifacts/:artifactId/finalization", PlatformMethod: "POST"},
	{AgentKey: "AGENT_MISSION_ARTIFACT_CREATE_TEXT", Path: "/api/agent/missions/*/artifacts", Method: "POST", PlatformPath: "/api/missions/:id/artifacts", PlatformMethod: "POST"},
	{AgentKey: "AGENT_MISSION_ARTIFACT_CREATE_LINK", Path: "/api/agent/missions/*/artifacts/links", Method: "POST", PlatformPath: "/api/missions/:id/artifacts/links", PlatformMethod: "POST"},
	{AgentKey: "AGENT_MISSION_ARTIFACT_UPDATE", Path: "/api/agent/missions/*/artifacts/*", Method: "PATCH", PlatformPath: "/api/missions/:id/artifacts/:artifactId", PlatformMethod: "PATCH"},
	{AgentKey: "AGENT_MISSION_ARTIFACT_FINALIZE", Path: "/api/agent/missions/*/artifacts/*/finalization", Method: "POST", PlatformPath: "/api/missions/:id/artifacts/:artifactId", PlatformMethod: "PATCH"},
	{AgentKey: "AGENT_BUG_ARTIFACT_CREATE_LINK", Path: "/api/agent/bugs/*/documents/links", Method: "POST", PlatformPath: "/api/bugs/:id/documents/links", PlatformMethod: "POST"},
	{AgentKey: "AGENT_MISSION_UPLOAD_PREPARE", Path: "/api/agent/missions/*/artifact-uploads:prepare", Method: "POST", PlatformPath: "/api/missions/:id/artifacts", PlatformMethod: "POST"},
	{AgentKey: "AGENT_MISSION_UPLOAD_COMPLETE", Path: "/api/agent/missions/*/artifact-uploads/*:complete", Method: "POST", PlatformPath: "/api/missions/:id/artifacts", PlatformMethod: "POST"},
	{AgentKey: "AGENT_BUG_UPLOAD_PREPARE", Path: "/api/agent/bugs/*/artifact-uploads:prepare", Method: "POST", PlatformPath: "/api/bugs/:id/documents", PlatformMethod: "POST"},
	{AgentKey: "AGENT_BUG_UPLOAD_COMPLETE", Path: "/api/agent/bugs/*/artifact-uploads/*:complete", Method: "POST", PlatformPath: "/api/bugs/:id/documents", PlatformMethod: "POST"},
	{AgentKey: "AGENT_PROJECT_UPLOAD_PREPARE", Path: "/api/agent/projects/*/artifact-uploads:prepare", Method: "POST", PlatformPath: "/api/projects/:id/materials", PlatformMethod: "POST"},
	{AgentKey: "AGENT_PROJECT_UPLOAD_COMPLETE", Path: "/api/agent/projects/*/artifact-uploads/*:complete", Method: "POST", PlatformPath: "/api/projects/:id/materials", PlatformMethod: "POST"},
	{AgentKey: "AGENT_ARTIFACT_UPLOAD_COMPLETE", Path: "/api/agent/artifact-uploads/*:complete", Method: "POST", PlatformPath: "/api/requirements/:id/artifacts", PlatformMethod: "POST"},
	{AgentKey: "AGENT_CONTEXT_V1_BROWSE", Path: "/api/agent/context/v1/browse", Method: "POST", PlatformPath: "/api/query", PlatformMethod: "POST"},
	{AgentKey: "AGENT_CONTEXT_V1_READ", Path: "/api/agent/context/v1/read", Method: "POST", PlatformPath: "/api/query", PlatformMethod: "POST"},
	{AgentKey: "AGENT_CONTEXT_V2_SEARCH", Path: "/api/agent/context/v2/search", Method: "POST", PlatformPath: "/api/query", PlatformMethod: "POST"},
	{AgentKey: "AGENT_CONTEXT_V2_READ", Path: "/api/agent/context/v2/read", Method: "POST", PlatformPath: "/api/query", PlatformMethod: "POST"},
	{AgentKey: "AGENT_REQUIREMENT_CONTEXT", Path: "/api/agent/requirements/*/context", Method: "GET", PlatformPath: "/api/requirements/:id", PlatformMethod: "GET"},
	{AgentKey: "AGENT_REQUIREMENT_LIST", Path: "/api/agent/requirements:search", Method: "POST", PlatformPath: "/api/requirements", PlatformMethod: "GET"},
	{AgentKey: "AGENT_PROJECT_LIST", Path: "/api/agent/projects:search", Method: "POST", PlatformPath: "/api/projects", PlatformMethod: "GET"},
	{AgentKey: "AGENT_PROJECT_CREATE", Path: "/api/agent/projects", Method: "POST", PlatformPath: "/api/projects", PlatformMethod: "POST"},
	{AgentKey: "AGENT_PROJECT_UPDATE", Path: "/api/agent/projects/*", Method: "PATCH", PlatformPath: "/api/projects/:id", PlatformMethod: "PATCH"},
	// MCP 周审查第三轮 P2：项目详情与「关联项目」此前只有人工侧有。单向映射到人工侧
	// 同一份读边界——能在页面上打开这个项目的人，才读得到它的正文、标签与关联项目。
	{AgentKey: "AGENT_PROJECT_GET", Path: "/api/agent/projects/*", Method: "GET", PlatformPath: "/api/projects/:id", PlatformMethod: "GET"},
	// MCP 周审查第三轮 P1：协作群此前只有人工侧有。读映射到人工侧查绑定，
	// 写映射到人工侧建群——建群、绑定、解绑在人工侧是同一份能力边界（同一个页面按钮组），
	// 能在页面上建群的人才能让 Agent 代建。
	{AgentKey: "AGENT_LARK_CHAT_GET", Path: "/api/agent/lark-chats", Method: "GET", PlatformPath: "/api/lark-chats", PlatformMethod: "GET"},
	{AgentKey: "AGENT_ABEE_DAILY_SUMMARIES_GET", Path: "/api/agent/abee-daily-summaries", Method: "GET", PlatformPath: "/api/query", PlatformMethod: "POST"},
	{AgentKey: "AGENT_ABEE_TODOS_GET", Path: "/api/agent/abee-todos", Method: "GET", PlatformPath: "/api/query", PlatformMethod: "POST"},
	{AgentKey: "AGENT_LARK_CHAT_SAVE", Path: "/api/agent/lark-chats", Method: "POST", PlatformPath: "/api/lark-chats", PlatformMethod: "POST"},
	{AgentKey: "AGENT_PROJECT_REQUIREMENTS_LINK", Path: "/api/agent/projects/*/requirements:link", Method: "POST", PlatformPath: "/api/requirements/bulk", PlatformMethod: "PATCH"},
	{AgentKey: "AGENT_TEMPLATE_LIST", Path: "/api/agent/templates:search", Method: "POST", PlatformPath: "/api/requirement-templates", PlatformMethod: "GET"},
	{AgentKey: "AGENT_SPACE_LIST", Path: "/api/agent/spaces:search", Method: "POST", PlatformPath: "/api/spaces", PlatformMethod: "GET"},
	{AgentKey: "AGENT_BUSINESS_LIST", Path: "/api/agent/businesses:search", Method: "POST", PlatformPath: "/api/businesses", PlatformMethod: "GET"},
	{AgentKey: "AGENT_ENTITY_RESOLVE", Path: "/api/agent/entities:resolve", Method: "POST", PlatformPath: "/api/query", PlatformMethod: "POST"},
	{AgentKey: "AGENT_USER_SEARCH", Path: "/api/agent/users:search", Method: "POST", PlatformPath: "/api/users", PlatformMethod: "GET"},
	{AgentKey: "AGENT_REQUIREMENT_NODE_SEARCH", Path: "/api/agent/requirement-nodes:search", Method: "POST", PlatformPath: "/api/requirements/my-nodes/calendar", PlatformMethod: "GET"},
	{AgentKey: "AGENT_WORK_ITEM_SEARCH", Path: "/api/agent/work-items:search", Method: "POST", PlatformPath: "/api/work-items", PlatformMethod: "GET"},
	{AgentKey: "AGENT_AUDIT_LIST", Path: "/api/agent/audit-logs:search", Method: "POST", PlatformPath: "/api/audit-logs", PlatformMethod: "GET"},
	{AgentKey: "AGENT_ENUM_LIST", Path: "/api/agent/enums:search", Method: "POST", PlatformPath: "/api/enums", PlatformMethod: "GET"},
	{AgentKey: "AGENT_ITERATION_LIST", Path: "/api/agent/iterations:search", Method: "POST", PlatformPath: "/api/iterations", PlatformMethod: "GET"},
	{AgentKey: "AGENT_REQUIREMENT_ARTIFACT_LIST", Path: "/api/agent/requirement-artifacts:search", Method: "POST", PlatformPath: "/api/requirements/:id/artifacts", PlatformMethod: "GET"},
	// 飞书文档块读取：平台侧无独立 Feishu UI 路由，单向映射到通用查询读边界（与 Context / entity.resolve 同级）。
	{AgentKey: "AGENT_LARK_DOCUMENT_BLOCKS", Path: "/api/agent/lark-document-blocks:search", Method: "POST", PlatformPath: "/api/query", PlatformMethod: "POST"},
	{AgentKey: "AGENT_LARK_SPREADSHEET_SHEETS", Path: "/api/agent/lark-spreadsheet-sheets:search", Method: "POST", PlatformPath: "/api/query", PlatformMethod: "POST"},
	{AgentKey: "AGENT_LARK_SPREADSHEET_VALUES", Path: "/api/agent/lark-spreadsheet-values:search", Method: "POST", PlatformPath: "/api/query", PlatformMethod: "POST"},
	{AgentKey: "AGENT_LARK_BITABLE_RECORDS", Path: "/api/agent/lark-bitable-records:search", Method: "POST", PlatformPath: "/api/query", PlatformMethod: "POST"},
	{AgentKey: "AGENT_LARK_WIKI_NODES", Path: "/api/agent/lark-wiki-nodes:get", Method: "POST", PlatformPath: "/api/query", PlatformMethod: "POST"},
	{AgentKey: "AGENT_BUG_SEARCH", Path: "/api/agent/bugs:search", Method: "POST", PlatformPath: "/api/bugs", PlatformMethod: "GET"},
	{AgentKey: "AGENT_BUG_BATCH_GET", Path: "/api/agent/bugs/batches/*", Method: "GET", PlatformPath: "/api/audit-logs", PlatformMethod: "GET"},
	// 必须排在 AGENT_BUG_BATCH_GET 之后：/api/agent/bugs/* 的通配会吃掉 /bugs/batches/xxx。
	{AgentKey: "AGENT_BUG_GET", Path: "/api/agent/bugs/*", Method: "GET", PlatformPath: "/api/bugs/:id", PlatformMethod: "GET"},
	{AgentKey: "AGENT_BUG_REMIND_CANDIDATES", Path: "/api/agent/bugs/remind-candidates:search", Method: "POST", PlatformPath: "/api/bugs", PlatformMethod: "GET"},
	{AgentKey: "AGENT_BUG_CREATE", Path: "/api/agent/bugs", Method: "POST", PlatformPath: "/api/bugs", PlatformMethod: "POST"},
	{AgentKey: "AGENT_BUG_BATCH_CREATE", Path: "/api/agent/bugs:batch", Method: "POST", PlatformPath: "/api/bugs", PlatformMethod: "POST"},
	{AgentKey: "AGENT_ACTIVITY_LIST", Path: "/api/agent/activity:list", Method: "POST", PlatformPath: "/api/activity/timeline", PlatformMethod: "GET"},
	{AgentKey: "AGENT_ACTIVITY_ATTACHMENT_GET", Path: "/api/agent/activity/attachments/*/download-url", Method: "GET", PlatformPath: "/api/activity/attachments/:attachmentId/download-url", PlatformMethod: "GET"},
	{AgentKey: "AGENT_ACTIVITY_SAVE", Path: "/api/agent/activity/items", Method: "POST", PlatformPath: "/api/activity/comments", PlatformMethod: "POST"},
	// 图片上传对齐**人工富文本物料上传**这条平台路径：两者落的是同一个图床、产出的是
	// 同一种公网 URL，权限自然应当同源——网页上能往富文本里贴图的人，让 Abee 代劳也该能。
	{AgentKey: "AGENT_IMAGE_UPLOAD", Path: "/api/agent/images:upload", Method: "POST", PlatformPath: "/api/projects/materials", PlatformMethod: "POST"},
	{AgentKey: "AGENT_COMMENT_LIST", Path: "/api/agent/comments:search", Method: "POST", PlatformPath: "/api/comments", PlatformMethod: "GET"},
	{AgentKey: "AGENT_COMMENT_SAVE", Path: "/api/agent/comments", Method: "POST", PlatformPath: "/api/comments", PlatformMethod: "POST"},
	{AgentKey: "AGENT_BUG_UPDATE", Path: "/api/agent/bugs/*", Method: "PATCH", PlatformPath: "/api/bugs/:id", PlatformMethod: "PATCH"},
	{AgentKey: "AGENT_BUG_REMIND", Path: "/api/agent/bugs/*/remind", Method: "POST", PlatformPath: "/api/bugs/:id/remind", PlatformMethod: "POST"},
	{AgentKey: "AGENT_REQUIREMENT_CREATE", Path: "/api/agent/requirements", Method: "POST", PlatformPath: "/api/requirements", PlatformMethod: "POST"},
	{AgentKey: "AGENT_REQUIREMENT_BATCH_CREATE", Path: "/api/agent/requirements:batch", Method: "POST", PlatformPath: "/api/requirements", PlatformMethod: "POST"},
	// T28：与 AGENT_BUG_BATCH_GET 同构——数据源是批次审计记录，故平台侧对应审计读权限。
	// 必须排在 AGENT_REQUIREMENT_* 的通配规则之前，避免 /requirements/batches/xxx 被通配吃掉。
	{AgentKey: "AGENT_REQUIREMENT_BATCH_GET", Path: "/api/agent/requirements/batches/*", Method: "GET", PlatformPath: "/api/audit-logs", PlatformMethod: "GET"},
	{AgentKey: "AGENT_REQUIREMENT_UPDATE", Path: "/api/agent/requirements/*", Method: "PATCH", PlatformPath: "/api/requirements/:id", PlatformMethod: "PATCH"},
	{AgentKey: "AGENT_REQUIREMENT_DOCUMENT_REMOVE", Path: "/api/agent/requirements/*/documents/*/remove", Method: "POST", PlatformPath: "/api/requirements/:id/documents/:documentId", PlatformMethod: "DELETE"},
	{AgentKey: "AGENT_REQUIREMENT_DOCUMENT_REMOVE_PREVIEW", Path: "/api/agent/requirements/*/documents/*/remove-preview", Method: "GET", PlatformPath: "/api/requirements/:id/documents/:documentId", PlatformMethod: "DELETE"},
	{AgentKey: "AGENT_REQUIREMENT_ARTIFACT_REMOVE", Path: "/api/agent/requirements/*/artifacts/*/remove", Method: "POST", PlatformPath: "/api/requirements/:id/artifacts/:artifactId", PlatformMethod: "DELETE"},
	{AgentKey: "AGENT_REQUIREMENT_ARTIFACT_REMOVE_PREVIEW", Path: "/api/agent/requirements/*/artifacts/*/remove-preview", Method: "GET", PlatformPath: "/api/requirements/:id/artifacts/:artifactId", PlatformMethod: "DELETE"},
	{AgentKey: "AGENT_MISSION_ARTIFACT_REMOVE", Path: "/api/agent/missions/*/artifacts/*/remove", Method: "POST", PlatformPath: "/api/missions/:id/artifacts/:artifactId", PlatformMethod: "DELETE"},
	{AgentKey: "AGENT_MISSION_ARTIFACT_REMOVE_PREVIEW", Path: "/api/agent/missions/*/artifacts/*/remove-preview", Method: "GET", PlatformPath: "/api/missions/:id/artifacts/:artifactId", PlatformMethod: "DELETE"},
	{AgentKey: "AGENT_BUG_DOCUMENT_REMOVE", Path: "/api/agent/bugs/*/documents/*/remove", Method: "POST", PlatformPath: "/api/bugs/:id/documents/:documentId", PlatformMethod: "DELETE"},
	{AgentKey: "AGENT_BUG_DOCUMENT_REMOVE_PREVIEW", Path: "/api/agent/bugs/*/documents/*/remove-preview", Method: "GET", PlatformPath: "/api/bugs/:id/documents/:documentId", PlatformMethod: "DELETE"},
	{AgentKey: "AGENT_REQUIREMENT_ATTACHMENT_REMOVE", Path: "/api/agent/requirements/*/attachments/*/remove", Method: "POST", PlatformPath: "/api/attachments/:id", PlatformMethod: "DELETE"},
	{AgentKey: "AGENT_REQUIREMENT_ATTACHMENT_REMOVE_PREVIEW", Path: "/api/agent/requirements/*/attachments/*/remove-preview", Method: "GET", PlatformPath: "/api/attachments/:id", PlatformMethod: "DELETE"},
	{AgentKey: "AGENT_PROJECT_ATTACHMENT_REMOVE", Path: "/api/agent/projects/*/attachments/*/remove", Method: "POST", PlatformPath: "/api/attachments/:id", PlatformMethod: "DELETE"},
	{AgentKey: "AGENT_PROJECT_ATTACHMENT_REMOVE_PREVIEW", Path: "/api/agent/projects/*/attachments/*/remove-preview", Method: "GET", PlatformPath: "/api/attachments/:id", PlatformMethod: "DELETE"},
	{AgentKey: "AGENT_BUG_ATTACHMENT_REMOVE", Path: "/api/agent/bugs/*/attachments/*/remove", Method: "POST", PlatformPath: "/api/attachments/:id", PlatformMethod: "DELETE"},
	{AgentKey: "AGENT_BUG_ATTACHMENT_REMOVE_PREVIEW", Path: "/api/agent/bugs/*/attachments/*/remove-preview", Method: "GET", PlatformPath: "/api/attachments/:id", PlatformMethod: "DELETE"},
	{AgentKey: "AGENT_PROJECT_DELETE_PREVIEW", Path: "/api/agent/projects/*/delete-preview", Method: "GET", PlatformPath: "/api/projects/:id", PlatformMethod: "DELETE"},
	{AgentKey: "AGENT_PROJECT_DELETE", Path: "/api/agent/projects/*", Method: "DELETE", PlatformPath: "/api/projects/:id", PlatformMethod: "DELETE"},
	{AgentKey: "AGENT_BUG_DELETE_PREVIEW", Path: "/api/agent/bugs/*/delete-preview", Method: "GET", PlatformPath: "/api/bugs/:id", PlatformMethod: "DELETE"},
	{AgentKey: "AGENT_BUG_DELETE", Path: "/api/agent/bugs/*", Method: "DELETE", PlatformPath: "/api/bugs/:id", PlatformMethod: "DELETE"},
	{AgentKey: "AGENT_REQUIREMENT_DELETE", Path: "/api/agent/requirements/*", Method: "DELETE", PlatformPath: "/api/requirements/:id", PlatformMethod: "DELETE"},
	{AgentKey: "AGENT_REQUIREMENT_SWITCH_TYPE", Path: "/api/agent/requirements/*/type-switch", Method: "POST", PlatformPath: "/api/requirements/:id/type-switch", PlatformMethod: "POST"},
	{AgentKey: "AGENT_REQUIREMENT_SWITCH_PREVIEW", Path: "/api/agent/requirements/*/type-switch/preview", Method: "GET", PlatformPath: "/api/requirements/:id/type-switch/preview", PlatformMethod: "GET"},
	{AgentKey: "AGENT_NODE_ASSIGN", Path: "/api/agent/requirements/*/nodes:assign", Method: "POST", PlatformKeys: []string{"CARD_EDIT"}, PlatformPath: "/api/requirements/:id/cards/:cardId", PlatformMethod: "PATCH"},
	{AgentKey: "AGENT_WORK_ITEM_CREATE", Path: "/api/agent/work-items", Method: "POST", PlatformPath: "/api/work-items", PlatformMethod: "POST"},
	{AgentKey: "AGENT_WORK_ITEM_DELETE", Path: "/api/agent/work-items/*", Method: "DELETE", PlatformPath: "/api/work-items/:id", PlatformMethod: "DELETE"},
	{AgentKey: "AGENT_WORK_ITEM_UPDATE", Path: "/api/agent/work-items/*", Method: "PATCH", PlatformPath: "/api/work-items/:id", PlatformMethod: "PATCH"},
	{AgentKey: "AGENT_NODE_TRANSITION", Path: "/api/agent/requirements/*/nodes/*:complete", Method: "POST", PlatformPath: "/api/requirements/:id/cards/:cardId/complete", PlatformMethod: "POST"},
	{AgentKey: "AGENT_STAGE_ADVANCE", Path: "/api/agent/requirements/*/stages:advance", Method: "POST", PlatformPath: "/api/requirements/:id/cards/:cardId/complete", PlatformMethod: "POST"},
	{AgentKey: "AGENT_GATE_PASS", Path: "/api/agent/requirements/*/gates/*:pass", Method: "POST", PlatformPath: "/api/requirements/:id/cards/:cardId/complete", PlatformMethod: "POST"},
	{AgentKey: "AGENT_ACTION_RESULT", Path: "/api/agent/actions/*/result", Method: "GET", PlatformPath: "/api/audit-logs", PlatformMethod: "GET"},
	// REQ-3774 G-1：读能力补齐第一批，三条都单向映射到人工侧同一份能力边界。
	// AGENT_WORK_ITEM_GET 必须排在 AGENT_WORK_ITEM_* 的通配之前不成立——三者方法不同
	// （GET / PATCH / DELETE），不会互相吃掉，按可读性就近排在一起即可。
	{AgentKey: "AGENT_WORK_ITEM_GET", Path: "/api/agent/work-items/*", Method: "GET", PlatformPath: "/api/work-items/:id", PlatformMethod: "GET"},
	{AgentKey: "AGENT_FEEDBACK_GET", Path: "/api/agent/feedbacks/*", Method: "GET", PlatformPath: "/api/feedbacks/:id", PlatformMethod: "GET"},
	{AgentKey: "AGENT_FEEDBACK_LIST", Path: "/api/agent/feedbacks:search", Method: "POST", PlatformPath: "/api/query/search", PlatformMethod: "POST"},
	{AgentKey: "AGENT_RELEASE_QUERY", Path: "/api/agent/releases:query", Method: "POST", PlatformPath: "/api/release-dashboard", PlatformMethod: "GET"},
	{AgentKey: "AGENT_WORKLOAD_QUERY", Path: "/api/agent/workload:query", Method: "POST", PlatformPath: "/api/query/search", PlatformMethod: "POST"},
	{AgentKey: "AGENT_WORKBENCH_BOARD", Path: "/api/agent/workbench/board:query", Method: "POST", PlatformPath: "/api/workbench/board/query", PlatformMethod: "POST"},
	{AgentKey: "AGENT_WORKBENCH_MENTIONS", Path: "/api/agent/workbench/mentions", Method: "GET", PlatformPath: "/api/workbench/mentions", PlatformMethod: "GET"},
	// REQ-3774 E：审查读与处理，单向映射到人工侧的质量审查读/写边界。
	// act 覆盖 apply / not-applicable / confirm-all / retry 四个动作，人工侧它们是四条
	// 独立路由但共用同一份权限边界，这里取"应用修复"那条作为代表——
	// 四者要么都能做，要么都不能做，不存在只给其中之一的授权形态。
	// 这两条 Agent 路由服务三种审查（信息 / 质量 / 角色协同确认），但一条映射只能钉一个
	// 人工端点——中间件在路由层还不知道这个工作项是哪一种审查。这里**刻意**钉在质量审查上，
	// 因为三者里它的人工边界最严：协同确认的人工路由
	// （/api/collaboration-assessment-work-items/*）走的是"登录即放行、由业务层做对象级校验"，
	// 钉过去等于把质量审查的 Agent 边界一起放松。代价是：能在页面上确认协同、却没有质量审查
	// 权限项的人，走 Agent 会被挡在路由层；协同确认真正的授权（来源任务 owner、需求可见性、
	// 版本 guard）在 CollaborationAssessmentLogic 里照常执行，不会因为这条映射被跳过。
	{AgentKey: "AGENT_REVIEW_GET", Path: "/api/agent/reviews/*", Method: "GET", PlatformPath: "/api/quality-review-work-items/:workItemId", PlatformMethod: "GET"},
	{AgentKey: "AGENT_REVIEW_ACT", Path: "/api/agent/reviews/*:act", Method: "POST", PlatformPath: "/api/quality-review-work-items/:workItemId/findings/:findingId/apply", PlatformMethod: "POST"},
	// REQ-3774 F：保存视图。两条都只读，映射到人工侧的视图列表与查询边界。
	{AgentKey: "AGENT_VIEW_LIST", Path: "/api/agent/query-views:search", Method: "POST", PlatformPath: "/api/query/views", PlatformMethod: "GET"},
	{AgentKey: "AGENT_VIEW_RUN", Path: "/api/agent/query-views/*:run", Method: "POST", PlatformPath: "/api/query/search", PlatformMethod: "POST"},
	// REQ-3774 G-2：任务执行记录与统一排期查询，两条都只读。
	{AgentKey: "AGENT_TASK_SEARCH", Path: "/api/agent/tasks:search", Method: "POST", PlatformPath: "/api/tasks", PlatformMethod: "GET"},
	{AgentKey: "AGENT_SCHEDULE_QUERY", Path: "/api/agent/schedules:query", Method: "POST", PlatformPath: "/api/requirements/my-nodes/calendar", PlatformMethod: "GET"},
	// 用例管理（技术方案 §8.1 权限键映射）：save→CASE_EDIT；读三条→CASE_VIEW。
	// 平台侧用例路由走能力键而非精确路径权限项，所以这里以 PlatformKeys 为授权面，
	// PlatformPath 仅作同边界标注。save 精确路径必须排在 case-sets/* 通配之前。
	{AgentKey: "AGENT_CASE_SET_LIST", Path: "/api/agent/case-sets", Method: "GET", PlatformKeys: []string{"CASE_VIEW"}, PlatformPath: "/api/case-sets", PlatformMethod: "GET"},
	{AgentKey: "AGENT_CASE_MARKDOWN_GET", Path: "/api/agent/case-sets/*/markdown/content", Method: "GET", PlatformKeys: []string{"CASE_VIEW"}, PlatformPath: "/api/case-sets/:id/markdown/content", PlatformMethod: "GET"},
	{AgentKey: "AGENT_CASE_MARKDOWN_IMPORT", Path: "/api/agent/case-docs", Method: "POST", PlatformKeys: []string{"CASE_IMPORT"}, PlatformPath: "/api/case-docs", PlatformMethod: "POST"},
	{AgentKey: "AGENT_CASE_REVIEW_LIST", Path: "/api/agent/case-sets/*/reviews", Method: "GET", PlatformKeys: []string{"CASE_VIEW"}, PlatformPath: "/api/case-sets/:id/reviews", PlatformMethod: "GET"},
	{AgentKey: "AGENT_CASE_REVIEW_GET", Path: "/api/agent/case-reviews/*", Method: "GET", PlatformKeys: []string{"CASE_VIEW"}, PlatformPath: "/api/case-reviews/:id", PlatformMethod: "GET"},
	{AgentKey: "AGENT_CASE_REVIEW_CREATE", Path: "/api/agent/case-reviews", Method: "POST", PlatformKeys: []string{"CASE_REVIEW_INITIATE"}, PlatformPath: "/api/case-reviews", PlatformMethod: "POST"},
	{AgentKey: "AGENT_CASE_REVIEW_MARK", Path: "/api/agent/case-reviews/*/marks", Method: "POST", PlatformKeys: []string{"CASE_REVIEW_PARTICIPATE"}, PlatformPath: "/api/case-reviews/:id/marks", PlatformMethod: "POST"},
	{AgentKey: "AGENT_CASE_REVIEW_CLOSE", Path: "/api/agent/case-reviews/*/close", Method: "POST", PlatformKeys: []string{"CASE_REVIEW_CLOSE"}, PlatformPath: "/api/case-reviews/:id/close", PlatformMethod: "POST"},
	{AgentKey: "AGENT_CASE_REVIEW_DONE", Path: "/api/agent/case-reviews/*/participants/*/done", Method: "POST", PlatformKeys: []string{"CASE_REVIEW_PARTICIPATE"}, PlatformPath: "/api/case-reviews/:id/participants/:userId/done", PlatformMethod: "POST"},
	{AgentKey: "AGENT_CASE_REVIEW_COMMENT", Path: "/api/agent/case-reviews/*/comments", Method: "POST", PlatformKeys: []string{"CASE_REVIEW_PARTICIPATE"}, PlatformPath: "/api/case-reviews/:id/comments", PlatformMethod: "POST"},
	{AgentKey: "AGENT_CASE_REVIEW_COMMENTS", Path: "/api/agent/case-reviews/*/comments", Method: "GET", PlatformKeys: []string{"CASE_VIEW"}, PlatformPath: "/api/case-reviews/:id/comments", PlatformMethod: "GET"},
	{AgentKey: "AGENT_CASE_SET_PUBLISH", Path: "/api/agent/case-sets/*/publish", Method: "POST", PlatformKeys: []string{"CASE_EDIT"}, PlatformPath: "/api/case-sets/:id/publish", PlatformMethod: "POST"},
	{AgentKey: "AGENT_CASE_SET_ARCHIVE", Path: "/api/agent/case-sets/*/archive", Method: "POST", PlatformKeys: []string{"CASE_EDIT"}, PlatformPath: "/api/case-sets/:id/archive", PlatformMethod: "POST"},
	{AgentKey: "AGENT_CASE_SET_MOVE", Path: "/api/agent/case-sets/*/move", Method: "POST", PlatformKeys: []string{"CASE_EDIT"}, PlatformPath: "/api/case-sets/:id/move", PlatformMethod: "POST"},
	{AgentKey: "AGENT_CASE_SET_DELETE", Path: "/api/agent/case-sets/*/delete", Method: "POST", PlatformKeys: nil, PlatformPath: "/api/case-sets/:id", PlatformMethod: "DELETE"},
	{AgentKey: "AGENT_CASE_SET_UNARCHIVE", Path: "/api/agent/case-sets/*/unarchive", Method: "POST", PlatformKeys: []string{"CASE_EDIT"}, PlatformPath: "/api/case-sets/:id/unarchive", PlatformMethod: "POST"},
	{AgentKey: "AGENT_CASE_SET_SAVE", Path: "/api/agent/case-sets/save", Method: "POST", PlatformKeys: []string{"CASE_EDIT"}, PlatformPath: "/api/case-sets", PlatformMethod: "POST"},
	{AgentKey: "AGENT_CASE_SET_GET", Path: "/api/agent/case-sets/*", Method: "GET", PlatformKeys: []string{"CASE_VIEW"}, PlatformPath: "/api/case-sets/:id", PlatformMethod: "GET"},
	{AgentKey: "AGENT_CASE_WRITE_REQUEST_GET", Path: "/api/agent/case-write-requests/*", Method: "GET", PlatformKeys: []string{"CASE_VIEW"}, PlatformPath: "/api/case-sets/:id", PlatformMethod: "GET"},
	{AgentKey: "AGENT_CASE_FIELD_RULE_LIST", Path: "/api/agent/case-field-rules", Method: "GET", PlatformKeys: []string{"CASE_VIEW"}, PlatformPath: "/api/case-field-defs", PlatformMethod: "GET"},
}

func RoutePermissionMappings() []RoutePermissionMapping {
	result := make([]RoutePermissionMapping, len(routePermissionMappings))
	for index, mapping := range routePermissionMappings {
		result[index] = mapping
		result[index].PlatformKeys = append([]string(nil), mapping.PlatformKeys...)
	}
	return result
}

func RequiredPlatformPermissionKeys(method, actualPath string) []string {
	for _, mapping := range routePermissionMappings {
		if strings.EqualFold(strings.TrimSpace(method), mapping.Method) && matchRoute(mapping.Path, actualPath) {
			return append([]string(nil), mapping.PlatformKeys...)
		}
	}
	return nil
}

// EquivalentPlatformRoute returns the existing UI/API route whose configured
// permission behavior an Agent protocol adapter must reuse.
func EquivalentPlatformRoute(method, actualPath string) (string, string, bool) {
	for _, mapping := range routePermissionMappings {
		if mapping.PlatformPath != "" && mapping.PlatformMethod != "" &&
			strings.EqualFold(strings.TrimSpace(method), mapping.Method) && matchRoute(mapping.Path, actualPath) {
			return mapping.PlatformMethod, mapping.PlatformPath, true
		}
	}
	return "", "", false
}

func PlatformPermissionKeys() []string {
	seen := make(map[string]struct{})
	for _, mapping := range routePermissionMappings {
		for _, key := range mapping.PlatformKeys {
			seen[key] = struct{}{}
		}
	}
	keys := make([]string, 0, len(seen))
	for key := range seen {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func matchRoute(pattern, actual string) bool {
	pattern = strings.Trim(strings.TrimSpace(pattern), "/")
	actual = strings.Trim(strings.TrimSpace(actual), "/")
	patternParts, actualParts := strings.Split(pattern, "/"), strings.Split(actual, "/")
	if len(patternParts) != len(actualParts) {
		return false
	}
	for index, expected := range patternParts {
		if expected == actualParts[index] {
			continue
		}
		matched, err := path.Match(expected, actualParts[index])
		if err != nil || !matched {
			return false
		}
	}
	return true
}
