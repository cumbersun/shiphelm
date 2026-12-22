package types

import "encoding/json"

// FeedbackSites reads historical text without discarding it; new responses use arrays.
type FeedbackSites []string

func (s *FeedbackSites) UnmarshalJSON(data []byte) error {
	var values []string
	if err := json.Unmarshal(data, &values); err == nil {
		*s = values
		return nil
	}
	var legacy string
	if err := json.Unmarshal(data, &legacy); err != nil {
		return err
	}
	*s = []string{}
	if legacy != "" {
		*s = []string{legacy}
	}
	return nil
}
func (s FeedbackSites) MarshalJSON() ([]byte, error) {
	if s == nil {
		return []byte("[]"), nil
	}
	return json.Marshal([]string(s))
}
