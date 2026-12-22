package types

// IterationDTO is the public iteration shape used by calendar preview/batch/list.
type IterationDTO struct {
	ID            string                 `json:"id,omitempty"`
	Year          int                    `json:"year"`
	Sequence      int                    `json:"sequence"`
	Name          string                 `json:"name"`
	DisplayName   string                 `json:"displayName,omitempty"`
	IterationType string                 `json:"iterationType"`
	StartDate     string                 `json:"startDate"`
	EndDate       string                 `json:"endDate"`
	Source        string                 `json:"source,omitempty"`
	CreatedBy     string                 `json:"createdBy,omitempty"`
	Creator       *LifecycleProjectOwner `json:"creator,omitempty"`
}

// IterationPhaseDTO is one calendar phase.
type IterationPhaseDTO struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	Category  string `json:"category"`
	StartDate string `json:"startDate"`
	EndDate   string `json:"endDate"`
	IsManual  bool   `json:"isManual,omitempty"`
}

// IterationCalendarItem is Iteration + phases (preview/list/batch unit).
type IterationCalendarItem struct {
	Iteration IterationDTO        `json:"iteration"`
	Phases    []IterationPhaseDTO `json:"phases"`
}

type IterationCalendarPreviewRequest struct {
	Type      string `json:"type"`
	StartDate string `json:"startDate"`
	Count     int    `json:"count"`
}

type IterationCalendarPreviewResponse struct {
	Items []IterationCalendarItem `json:"items"`
}

type IterationCalendarBatchRequest struct {
	Items []IterationCalendarBatchItem `json:"items"`
}

type IterationCalendarBatchItem struct {
	Iteration IterationCalendarBatchIteration `json:"iteration"`
	Phases    []IterationPhaseDTO             `json:"phases"`
}

type IterationCalendarBatchIteration struct {
	IterationType string `json:"iterationType"`
	StartDate     string `json:"startDate"`
	EndDate       string `json:"endDate"`
}

type IterationCalendarBatchResponse struct {
	Items []IterationCalendarItem `json:"items"`
}

type IterationCalendarListResponse struct {
	List []IterationCalendarItem `json:"list"`
	From string                  `json:"from"`
	To   string                  `json:"to,omitempty"`
}

type IterationCalendarPatchRequest struct {
	Phases []IterationCalendarPatchPhase `json:"phases"`
}

type IterationCalendarPatchPhase struct {
	Key       string `json:"key"`
	StartDate string `json:"startDate"`
	EndDate   string `json:"endDate"`
	IsManual  *bool  `json:"isManual,omitempty"`
}

// ---- Iteration CRUD ----

type CreateIterationRequest struct {
	IterationType string `json:"iterationType"`
	Sequence      int    `json:"sequence"`
	StartDate     string `json:"startDate"`
	// EndDate 可选。灵活型手动创建可指定执行期末；为空时由模板 ExecutionDuration 推断。
	EndDate string `json:"endDate,omitempty"`
}

type PatchIterationRequest struct {
	Sequence  *int    `json:"sequence,omitempty"`
	StartDate *string `json:"startDate,omitempty"`
	EndDate   *string `json:"endDate,omitempty"`
}

type ListIterationsResponse struct {
	List []IterationDTO `json:"list"`
}

