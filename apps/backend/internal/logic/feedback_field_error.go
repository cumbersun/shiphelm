package logic

// Field paths match the detail fieldRules and the submitted module DTO.
type FeedbackFieldValidationError struct{ Fields map[string]string }

func (e *FeedbackFieldValidationError) Error() string { return ErrFeedbackActionRequest.Error() }
func (e *FeedbackFieldValidationError) Unwrap() error { return ErrFeedbackActionRequest }

func feedbackFieldError(path, message string) error {

	return &FeedbackFieldValidationError{Fields: map[string]string{path: message}}
}
