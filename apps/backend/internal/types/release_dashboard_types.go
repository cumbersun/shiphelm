package types

type ReleaseDashboardStatus string

const (
	ReleaseDashboardStatusCompleted ReleaseDashboardStatus = "COMPLETED"
	ReleaseDashboardStatusPending   ReleaseDashboardStatus = "PENDING"
	ReleaseDashboardStatusOverdue   ReleaseDashboardStatus = "OVERDUE"
)

type ReleaseDashboardAnomalyReason string

const (
	ReleaseDashboardAnomalyReleasedDateMissing ReleaseDashboardAnomalyReason = "RELEASED_DATE_MISSING"
)

type ReleaseDashboardFilters struct {
	ClientType  string
	SpaceIDs    []string
	BusinessIDs []string
	Keyword     string
}

type ReleaseDashboardWeek struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	StartDate string `json:"startDate"`
	EndDate   string `json:"endDate"`
}

type ReleaseDashboardWindow struct {
	Today     string                 `json:"today"`
	StartDate string                 `json:"startDate"`
	EndDate   string                 `json:"endDate"`
	Weeks     []ReleaseDashboardWeek `json:"weeks"`
}

type ReleaseDashboardPerson struct {
	UserID    string `json:"userId"`
	Username  string `json:"username"`
	AvatarURL string `json:"avatarUrl,omitempty"`
}

type ReleaseDashboardBusiness struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type ReleaseDashboardRequirement struct {
	ID               string                    `json:"id"`
	RequirementNo    string                    `json:"requirementNo"`
	Title            string                    `json:"title"`
	ReleasedDate     string                    `json:"releasedDate"`
	PlannedReleaseAt int64                     `json:"plannedReleaseAt,omitempty"`
	Priority         string                    `json:"priority"`
	Status           ReleaseDashboardStatus    `json:"status"`
	ClientTypes      []string                  `json:"clientTypes"`
	Business         *ReleaseDashboardBusiness `json:"business,omitempty"`
	ProductManagers  []ReleaseDashboardPerson  `json:"productManagers"`
}

type ReleaseDashboardPagination struct {
	Page       int `json:"page"`
	PageSize   int `json:"pageSize"`
	TotalItems int `json:"totalItems"`
	TotalPages int `json:"totalPages"`
}

type ReleaseDashboardRequirementPage struct {
	List       []ReleaseDashboardRequirement `json:"list"`
	Pagination ReleaseDashboardPagination    `json:"pagination"`
}

type ReleaseDashboardCount struct {
	ClientType string  `json:"clientType,omitempty"`
	Reason     string  `json:"reason,omitempty"`
	Count      int     `json:"count"`
	Ratio      float64 `json:"ratio,omitempty"`
}

type ReleaseDashboardMetrics struct {
	TodayPlannedCount    int                     `json:"todayPlannedCount"`
	TodayCompletedCount  int                     `json:"todayCompletedCount"`
	TodayCompletionRatio float64                 `json:"todayCompletionRatio"`
	TodayPlatformCounts  []ReleaseDashboardCount `json:"todayPlatformCounts"`
	WindowReleaseCount   int                     `json:"windowReleaseCount"`
	WindowBusinessCount  int                     `json:"windowBusinessCount"`
}

type ReleaseDashboardDay struct {
	Date    string                        `json:"date"`
	Weekday int                           `json:"weekday"`
	Total   int                           `json:"total"`
	Preview []ReleaseDashboardRequirement `json:"preview"`
}

type ReleaseDashboardCalendarWeek struct {
	Key       string                `json:"key"`
	Label     string                `json:"label"`
	StartDate string                `json:"startDate"`
	EndDate   string                `json:"endDate"`
	Days      []ReleaseDashboardDay `json:"days"`
}

type ReleaseDashboardBusinessDistribution struct {
	BusinessID   string `json:"businessId"`
	BusinessName string `json:"businessName"`
	Count        int    `json:"count"`
}

type ReleaseDashboardClientDistribution struct {
	TotalMemberships int                     `json:"totalMemberships"`
	Items            []ReleaseDashboardCount `json:"items"`
}

type ReleaseDashboardAnomalySummary struct {
	Total        int                     `json:"total"`
	ReasonCounts []ReleaseDashboardCount `json:"reasonCounts"`
}

type ReleaseDashboardBusinessOption struct {
	ID       string                           `json:"id"`
	Name     string                           `json:"name"`
	Children []ReleaseDashboardBusinessOption `json:"children,omitempty"`
}

type ReleaseDashboardSpaceOption struct {
	ID              string                           `json:"id"`
	Name            string                           `json:"name"`
	BusinessOptions []ReleaseDashboardBusinessOption `json:"businessOptions,omitempty" gorm:"-"`
}

type ReleaseDashboardResponse struct {
	GeneratedAt            int64                                  `json:"generatedAt"`
	Timezone               string                                 `json:"timezone"`
	Window                 ReleaseDashboardWindow                 `json:"window"`
	Metrics                ReleaseDashboardMetrics                `json:"metrics"`
	Today                  ReleaseDashboardRequirementPage        `json:"today"`
	Calendar               []ReleaseDashboardCalendarWeek         `json:"calendar"`
	BusinessDistribution   []ReleaseDashboardBusinessDistribution `json:"businessDistribution"`
	ClientTypeDistribution ReleaseDashboardClientDistribution     `json:"clientTypeDistribution"`
	AnomalySummary         ReleaseDashboardAnomalySummary         `json:"anomalySummary"`
	SpaceOptions           []ReleaseDashboardSpaceOption          `json:"spaceOptions"`
	BusinessOptions        []ReleaseDashboardBusinessOption       `json:"businessOptions"`
}

type ReleaseDashboardAnomalyRequirement struct {
	ReleaseDashboardRequirement
	Reasons         []ReleaseDashboardAnomalyReason `json:"reasons"`
	TemplateName    string                          `json:"templateName,omitempty"`
	TemplateVersion int                             `json:"templateVersion,omitempty"`
}

type ReleaseDashboardAnomalyPage struct {
	List       []ReleaseDashboardAnomalyRequirement `json:"list"`
	Pagination ReleaseDashboardPagination           `json:"pagination"`
}
