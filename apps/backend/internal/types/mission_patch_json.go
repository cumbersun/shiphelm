package types

import (
	"bytes"
	"encoding/json"
)

// Preserve the existing pointer fields for ordinary Mission callers. Acceptance
// mutations additionally distinguish an explicit null estimate from omission.
func (r *PatchMissionRequest) UnmarshalJSON(body []byte) error {
	type payload PatchMissionRequest
	var decoded payload
	if err := json.Unmarshal(body, &decoded); err != nil {
		return err
	}
	var fields struct {
		EstimateDays json.RawMessage `json:"estimateDays"`
	}
	if err := json.Unmarshal(body, &fields); err != nil {
		return err
	}
	*r = PatchMissionRequest(decoded)
	r.ClearEstimate = bytes.Equal(bytes.TrimSpace(fields.EstimateDays), []byte("null"))
	return nil
}
