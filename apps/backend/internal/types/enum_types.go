package types

type EnumsQuery struct {
	EntityType string `form:"entityType"`
	Keys       string `form:"keys,optional"`
}

type EnumItemData struct {
	Key      string `json:"key"`
	CnValue  string `json:"cnValue"`
	EnValue  string `json:"enValue"`
	IsActive bool   `json:"isActive"`
}

type EnumsResp struct {
	Code    int                      `json:"code"`
	Message string                   `json:"message"`
	Data    map[string][]EnumItemData `json:"data"`
}
