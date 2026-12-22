package productacceptance

// Historical pre-eight-table fixtures only. Runtime uses explicit scoped
// journal projections, never these retired physical table names.
func (AlertState) TableName() string    { return "product_acceptance_deliveries" }
func (AlertDelivery) TableName() string { return "product_acceptance_deliveries" }
func (Delivery) TableName() string      { return "product_acceptance_deliveries" }
