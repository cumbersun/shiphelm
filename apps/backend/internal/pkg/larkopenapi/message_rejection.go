package larkopenapi

import "fmt"

// MessageRejectionError means Lark explicitly rejected this send.
// A rejection does not resolve an earlier attempt with an unknown outcome.
type MessageRejectionError struct {
	code int
}

func (e *MessageRejectionError) Error() string {
	return fmt.Sprintf("lark send message rejected code=%d", e.code)
}

func (e *MessageRejectionError) MessageRejectionCode() int {
	return e.code
}
