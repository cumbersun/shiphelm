package logic

import (
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/repo"
	"sort"
)

type AbeeDailyPreparedPublication struct {
	GenerationEvidence    json.RawMessage
	MentionNames          map[string]string
	DisplayFacts          []repo.AbeeDailyDisplayFact
	BodySources           []repo.AbeeDailyBodySource
	BodySourcesComplete   bool
	PreviousStateSnapshot []byte
	Outcome               string
	StateSnapshot         []byte
	CardContent           []byte
	ObjectReferences      []repo.AbeeDailyObjectReference
}

// PrepareAbeeDailyPublication converts a validated Limen delta into the compact
// next baseline and, only when there are visible changes, one immutable card.
func PrepareAbeeDailyPublication(localDate string, chatID string, previousJSON []byte, result AbeeDailySummaryResult, mentionNames ...map[string]string) (out AbeeDailyPreparedPublication, err error) {
	defer func() {
		if len(mentionNames) > 0 {
			out.MentionNames = make(map[string]string, len(mentionNames[0]))
			for id, name := range mentionNames[0] {
				out.MentionNames[id] = name
			}
		}
		out.ObjectReferences = result.objectReferences
		out.PreviousStateSnapshot = previousJSON
		if len(out.PreviousStateSnapshot) == 0 {
			out.PreviousStateSnapshot = []byte("[]")
		}
	}()
	var previous []AbeeDailySummaryItem
	if len(previousJSON) == 0 {
		previousJSON = []byte("[]")
	}
	if err := json.Unmarshal(previousJSON, &previous); err != nil || previous == nil {
		return AbeeDailyPreparedPublication{}, fmt.Errorf("previous Abee daily state must be a JSON item array")
	}
	if result.SchemaVersion == abeeDailyMarkdownVersion || result.SchemaVersion == abeeDailyFactsVersion {
		var names map[string]string
		if len(mentionNames) > 0 {
			names = mentionNames[0]
		}
		return prepareAbeeDailyMarkdown(localDate, chatID, previousJSON, result, names)
	}

	next, cardItems, err := BuildAbeeDailyNextState(previous, result)
	if err != nil {
		return AbeeDailyPreparedPublication{}, err
	}
	snapshot, err := json.Marshal(next)
	if err != nil {
		return AbeeDailyPreparedPublication{}, fmt.Errorf("encode next Abee daily state: %w", err)
	}
	prepared := AbeeDailyPreparedPublication{Outcome: "no_change", StateSnapshot: snapshot}
	if len(cardItems) == 0 {
		return prepared, nil
	}
	prepared.CardContent, err = RenderAbeeDailySummaryCard(localDate, chatID, result.CardBody, cardItems, mentionNames...)
	if err != nil {
		return AbeeDailyPreparedPublication{}, err
	}
	prepared.Outcome = "changes"
	return prepared, nil
}

// BuildAbeeDailyNextState applies one validated daily delta to the last
// successfully published/current snapshot. Terminal markers remain compactly
// stored so later reopenings can reuse the stable key. It returns the next
// snapshot and card delta; a resolved blocker changes state without a card item.
func BuildAbeeDailyNextState(previous []AbeeDailySummaryItem, result AbeeDailySummaryResult) ([]AbeeDailySummaryItem, []AbeeDailySummaryItem, error) {
	active := make(map[string]AbeeDailySummaryItem, len(previous)+len(result.Items))
	for _, item := range previous {
		if item.Key == "" {
			return nil, nil, fmt.Errorf("previous Abee daily item has no stable key")
		}
		if _, exists := active[item.Key]; exists {
			return nil, nil, fmt.Errorf("previous Abee daily state contains duplicate item key")
		}
		active[item.Key] = item
	}
	if result.Outcome == "incomplete" {
		return nil, nil, fmt.Errorf("incomplete Abee daily result cannot advance item state")
	}
	if result.Outcome != "changes" && result.Outcome != "no_change" {
		return nil, nil, fmt.Errorf("invalid Abee daily result outcome")
	}
	if result.Outcome == "no_change" && len(result.Items) != 0 {
		return nil, nil, fmt.Errorf("no_change Abee daily result contains items")
	}
	seen := make(map[string]bool, len(result.Items))
	cardItems := make([]AbeeDailySummaryItem, 0, len(result.Items))
	for _, item := range result.Items {
		if item.Key == "" || seen[item.Key] {
			return nil, nil, fmt.Errorf("Abee daily result has an empty or duplicate item key")
		}
		seen[item.Key] = true
		_, exists := active[item.Key]
		switch item.Change {
		case "new":
			if exists {
				return nil, nil, fmt.Errorf("new Abee daily item already exists in prior state")
			}
			active[item.Key] = item
			cardItems = append(cardItems, item)
		case "updated":
			if !exists {
				return nil, nil, fmt.Errorf("updated Abee daily item is absent from prior state")
			}
			active[item.Key] = item
			cardItems = append(cardItems, item)
		case "completed", "withdrawn", "resolved":
			if !exists {
				return nil, nil, fmt.Errorf("terminal Abee daily transition is absent from prior state")
			}
			active[item.Key] = item
			if item.Change != "resolved" {
				cardItems = append(cardItems, item)
			}
		default:
			return nil, nil, fmt.Errorf("invalid Abee daily item transition")
		}
	}
	if result.Outcome == "changes" && len(result.Items) == 0 {
		return nil, nil, fmt.Errorf("changes Abee daily result has no transitions")
	}
	next := make([]AbeeDailySummaryItem, 0, len(active))
	for _, item := range active {
		next = append(next, item)
	}
	sort.Slice(next, func(i, j int) bool { return next[i].Key < next[j].Key })
	return next, cardItems, nil
}
