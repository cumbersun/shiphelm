package config

import "testing"

func TestProductAcceptanceWeeklyCron(t *testing.T) {
	for _, schedule := range []string{"0 17 * * 5", "30 18 * * 1", "0 0 * * 0", "59 23 * * 7", "15 9 * * MON", "17:00"} {
		if err := (ProductAcceptanceReviewConf{Schedule: schedule}).Validate(); err != nil {
			t.Errorf("%s: %v", schedule, err)
		}
	}
	for _, schedule := range []string{"0 17 * * *", "0 17 * * 1,5", "0 17 * * 1-5", "*/5 17 * * 1", "0 17 1 * 1", "0 17 * 1 1", "0 0 17 * * 5", "60 17 * * 5", "0 24 * * 5", "0 17 * * 8", "7:00"} {
		if err := (ProductAcceptanceReviewConf{Schedule: schedule}).Validate(); err == nil {
			t.Errorf("accepted %s", schedule)
		}
	}
}
