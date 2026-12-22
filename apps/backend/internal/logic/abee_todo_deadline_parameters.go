package logic

import (
	"fmt"
	"strings"
	"time"
)

// AbeeTodoDeadlineParameters is interpreted by the extraction agent and
// independently confirmed by the review agent. Quote is verbatim evidence;
// Date/At are normalized values, never replacements for source evidence.
type AbeeTodoDeadlineParameters struct {
	Status   string `json:"status"`
	Quote    string `json:"quote"`
	Date     string `json:"date,omitempty"`
	At       string `json:"at,omitempty"`
	Timezone string `json:"timezone,omitempty"`
}

func validateAbeeTodoDeadlineParameters(p *AbeeTodoDeadlineParameters, dueText, decision string, parts []string, required bool) error {
	if p == nil {
		if required {
			return fmt.Errorf("Abee TODO requires an explicit deadline declaration")
		}
		return nil
	}
	grounded := false
	for _, part := range parts {
		if p.Quote != "" && strings.Contains(part, p.Quote) {
			grounded = true
			break
		}
	}
	if !grounded {
		return fmt.Errorf("Abee TODO deadline quote is absent from source")
	}
	switch p.Status {
	case "none":
		if dueText != "" || p.Date != "" || p.At != "" || p.Timezone != "" {
			return fmt.Errorf("Abee TODO no-deadline declaration contains a deadline")
		}
	case "ambiguous":
		if decision != "defer" || p.Date != "" || p.At != "" || p.Timezone != "" {
			return fmt.Errorf("Abee TODO ambiguous deadline must defer without resolved parameters")
		}
	case "resolved":
		if dueText == "" || !strings.Contains(p.Quote, dueText) {
			return fmt.Errorf("Abee TODO resolved deadline requires its complete source quote")
		}
		if _, _, err := abeeTodoDeadlineParameterValues(p); err != nil {
			return err
		}
	default:
		return fmt.Errorf("Abee TODO invalid deadline status")
	}
	return nil
}

// Validate canonical dates, timezone and timestamp consistency, not language.
func abeeTodoDeadlineParameterValues(p *AbeeTodoDeadlineParameters) (string, *time.Time, error) {
	if p.Status == "none" {
		return "", nil, nil
	}
	if p.Status != "resolved" {
		return "", nil, fmt.Errorf("Abee TODO deadline is unresolved")
	}
	day, err := time.Parse(time.DateOnly, p.Date)
	if err != nil || day.Format(time.DateOnly) != p.Date || day.Year() < 1 {
		return "", nil, fmt.Errorf("Abee TODO deadline has an invalid calendar date")
	}
	// This product's current scheduling contract is UTC+8. Require an explicit
	// supported IANA timezone rather than silently normalizing a foreign clock.
	if p.Timezone != "Asia/Taipei" && p.Timezone != "Asia/Shanghai" {
		return "", nil, fmt.Errorf("Abee TODO deadline requires a supported UTC+8 timezone")
	}
	zone, err := time.LoadLocation(p.Timezone)
	if err != nil {
		return "", nil, fmt.Errorf("Abee TODO deadline timezone is unavailable")
	}
	if p.At == "" {
		return p.Date, nil, nil
	}
	at, err := time.Parse(time.RFC3339, p.At)
	if err != nil {
		return "", nil, fmt.Errorf("Abee TODO deadline has an invalid timestamp")
	}
	_, offset := at.Zone()
	_, expectedOffset := at.In(zone).Zone()
	if offset != expectedOffset || at.In(zone).Format(time.DateOnly) != p.Date {
		return "", nil, fmt.Errorf("Abee TODO deadline timestamp conflicts with its date or timezone")
	}
	return p.Date, &at, nil
}

func abeeTodoReviewedDeadline(c AbeeTodoExtractCandidate) (string, *time.Time, error) {
	if !c.reviewedDeadline {
		return "", nil, fmt.Errorf("Abee TODO deadline has no independent review")
	}
	if c.Deadline.Status == "ambiguous" {
		return "", nil, fmt.Errorf("Abee TODO deadline is unresolved")
	}
	return abeeTodoDeadlineParameterValues(c.Deadline)
}
