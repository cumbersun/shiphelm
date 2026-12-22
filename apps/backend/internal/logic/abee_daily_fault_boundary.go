package logic

import "errors"

var errAbeeDailyDependencyPanic = errors.New("Abee daily dependency aborted this attempt")

// Keep unexpected dependency failures inside one attempt. Never put the panic
// value (which may contain a remote payload or credentials) in logs or replies.
// Retry, lease fencing and send reconciliation stay with the existing caller.
func isolateAbeeDailyAttempt(call func() error) (err error) {
	defer func() {
		if recover() != nil {
			err = errAbeeDailyDependencyPanic
		}
	}()
	return call()
}
