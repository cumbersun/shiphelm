package larkopenapi

// MessageRateLimitError means the API explicitly rejected this send before acceptance.
// Transport failures and 5xx remain uncertain and must be reconciled.
type MessageRateLimitError struct{ RetryAfterSeconds int }

func (e *MessageRateLimitError) Error() string { return "Lark message send rejected by rate limit" }
