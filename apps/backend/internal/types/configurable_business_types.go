package types

// Source: docs/traces/FEAT-a91c-configurable-business-list/trace.md

// ConfigurableBusinessesQuery is GET /api/businesses/configurable query.
// It intentionally mirrors LifecycleBusinessesQuery while keeping the
// permission-scoped endpoint contract distinct from the general business list.
type ConfigurableBusinessesQuery struct {
	SpaceID string
	Status  string
	Keyword string
	// ParentID keeps the general list's three-state hierarchy semantics.
	ParentID *string
	Page     int
	PageSize int
}

// ConfigurableBusinessesResponse reuses the established business tree shape.
type ConfigurableBusinessesResponse = LifecycleBusinessesResponse
