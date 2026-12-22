package review

import "fmt"

type Error struct {
	HTTPStatus int
	Code       string
	Message    string
	Retryable  bool
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func NewError(status int, code, message string, retryable bool) *Error {
	return &Error{HTTPStatus: status, Code: code, Message: UserFacingMessage(code, message), Retryable: retryable}
}
