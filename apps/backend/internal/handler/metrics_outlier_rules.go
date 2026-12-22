package handler

import (
	"math"
	"net/url"
	"strconv"
)

// Node-duration validity is independent of the whole-delivery lower bound.
const nodeDwellMinSeconds = 8640

// deliveryOutlierRules is immutable and local to a metrics request. Bounds are inclusive.
type deliveryOutlierRules struct {
	MinDays       float64
	MaxDays       float64
	StageWaitDays float64
}

func defaultDeliveryOutlierRules() deliveryOutlierRules {
	return deliveryOutlierRules{MinDays: 0.1, MaxDays: 31, StageWaitDays: 31}
}

func validOutlierDays(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0 && value <= math.MaxFloat64/86400
}

func effectiveDeliveryOutlierRules(options ...deliveryOutlierRules) deliveryOutlierRules {
	defaults := defaultDeliveryOutlierRules()
	if len(options) == 0 {
		return defaults
	}
	rules := options[0]
	if !validOutlierDays(rules.MinDays) || !validOutlierDays(rules.MaxDays) || rules.MaxDays <= 0 || rules.MinDays > rules.MaxDays {
		rules.MinDays, rules.MaxDays = defaults.MinDays, defaults.MaxDays
	}
	if !validOutlierDays(rules.StageWaitDays) || rules.StageWaitDays <= 0 {
		rules.StageWaitDays = defaults.StageWaitDays
	}
	return rules
}

func parseDeliveryOutlierRules(query url.Values) deliveryOutlierRules {
	rules := defaultDeliveryOutlierRules()
	for key, target := range map[string]*float64{
		"deliveryCycleMinDays":     &rules.MinDays,
		"deliveryCycleMaxDays":     &rules.MaxDays,
		"deliveryStageWaitMaxDays": &rules.StageWaitDays,
	} {
		if value, err := strconv.ParseFloat(query.Get(key), 64); err == nil && validOutlierDays(value) && (value > 0 || key == "deliveryCycleMinDays") {
			*target = value
		}
	}
	return effectiveDeliveryOutlierRules(rules)
}

func (r deliveryOutlierRules) minSeconds() float64       { return r.MinDays * 86400 }
func (r deliveryOutlierRules) maxSeconds() float64       { return r.MaxDays * 86400 }
func (r deliveryOutlierRules) stageWaitSeconds() float64 { return r.StageWaitDays * 86400 }
func formatOutlierNumber(value float64) string           { return strconv.FormatFloat(value, 'f', -1, 64) }
