package larkopenapi

import "errors"

const larkRateLimitedCode = 99991400

// IsRateLimited recognizes only Lark's explicit quota refusal. Timeouts and
// arbitrary error text stay ambiguous.
func IsRateLimited(err error) bool {
	var api *chatAPIError
	return errors.As(err, &api) && api.Code == larkRateLimitedCode
}
