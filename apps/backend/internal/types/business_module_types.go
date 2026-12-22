package types

type BusinessModule struct {
	ID          string `json:"id"`
	SpaceID     string `json:"spaceId"`
	BusinessID  string `json:"businessId"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Status      string `json:"status"`
	Version     int64  `json:"version"`
}
type BusinessModuleCreateRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Status      string `json:"status"`
}
type BusinessModulePatchRequest struct {
	BusinessID  *string `json:"businessId"`
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Status      *string `json:"status"`
}
type BusinessModuleStatusRequest struct {
	Status string `json:"status"`
}
type BusinessModuleListResponse struct {
	Items []BusinessModule `json:"items"`
	Total int              `json:"total"`
}
type BusinessModuleDeleteConflicts struct {
	ChildrenCount                  int64 `json:"childrenCount"`
	BusinessReferencesCount        int64 `json:"businessReferencesCount"`
	PersonnelModuleReferencesCount int64 `json:"personnelModuleReferencesCount"`
}
