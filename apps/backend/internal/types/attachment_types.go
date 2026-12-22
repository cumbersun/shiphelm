package types

type AttachmentsQuery struct {
	EntityType string `form:"entityType"`
	EntityId   string `form:"entityId"`
	Page       int    `form:"page,optional"`
	PageSize   int    `form:"pageSize,optional"`
}

type CreateAttachmentReq struct {
	EntityType string `json:"entityType"`
	EntityId   string `json:"entityId"`
	FileUrl    string `json:"fileUrl"`
	FileName   string `json:"fileName,optional,omitempty"`
}

type AttachmentData struct {
	Id         string `json:"id"`
	EntityType string `json:"entityType"`
	EntityId   string `json:"entityId"`
	FileUrl    string `json:"fileUrl"`
	FileName   string `json:"fileName,optional,omitempty"`
	CreatedAt  string `json:"createdAt"`
}

type AttachmentsPageData struct {
	List  []AttachmentData `json:"list"`
	Total int              `json:"total"`
}

type AttachmentsPageResp struct {
	Code    int               `json:"code"`
	Message string            `json:"message"`
	Data    AttachmentsPageData `json:"data"`
}

type AttachmentResp struct {
	Code    int            `json:"code"`
	Message string         `json:"message"`
	Data    AttachmentData `json:"data"`
}
