package larkopenapi

// Preserve cancellation/timeout classification without rendering url.Error's
// request URL or an upstream transport's potentially private error text.
type larkTransportError struct{ cause error }

func (e *larkTransportError) Error() string { return "Lark API transport failed" }
func (e *larkTransportError) Unwrap() error { return e.cause }
