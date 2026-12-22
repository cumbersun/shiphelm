package larkopenapi

import (
	"net/http"
	"strconv"
	"time"
)

// TodoTaskRateLimitError is a structured refusal, never an unknown POST result.
type TodoTaskRateLimitError struct{ RetryAfterSeconds int }

func (e *TodoTaskRateLimitError) Error() string { return "Lark TODO rate limited before creation" }
func todoRateLimitDelay(h http.Header) int {
	n := 60
	for _, key := range []string{"x-ogw-ratelimit-reset", "Retry-After"} {
		v := h.Get(key)
		sec, err := strconv.Atoi(v)
		if err != nil {
			if at, e := http.ParseTime(v); e == nil {
				sec = int(time.Until(at).Seconds()) + 1
			}
		}
		if sec > n {
			n = sec
		}
	}
	return n
}
