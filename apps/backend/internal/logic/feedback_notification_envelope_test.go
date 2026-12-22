package logic

import (
	"encoding/json"
	"testing"
)

func TestFeedbackCardIntentCannotBeSentByLegacyTextConsumer(t *testing.T) {
	command := CreateActivityEventCommand{ObjectType: "feedback", ObjectID: "f", DedupeKey: "feedback:f:linked", FeedbackNotification: &FeedbackNotification{SpaceID: "s", FeedbackNo: "FB-239", Action: "linked_status_changed", Stage: "processing", RecipientIDs: []string{"qc"}}}
	raw, err := json.Marshal(command)
	if err != nil {
		t.Fatal(err)
	}
	// Frozen pre-card consumer ABI: it sends text whenever this field exists.
	var legacy struct {
		Notice *FeedbackNotification `json:"feedbackNotification"`
	}
	if err = json.Unmarshal(raw, &legacy); err != nil {
		t.Fatal(err)
	}
	if legacy.Notice != nil {
		t.Fatal("legacy consumer can still send the new card intent as plain text")
	}
	var current CreateActivityEventCommand
	if err = json.Unmarshal(raw, &current); err != nil || current.FeedbackNotification == nil || current.FeedbackNotification.Action != "linked_status_changed" || current.DedupeKey != command.DedupeKey {
		t.Fatalf("card consumer lost notification or stable operation identity: %s %v", raw, err)
	}
}

func TestFeedbackCardConsumerReadsLegacyIntent(t *testing.T) {
	var command CreateActivityEventCommand
	if err := json.Unmarshal([]byte(`{"objectType":"feedback","objectId":"f","dedupeKey":"old","feedbackNotification":{"spaceId":"s","action":"auto_advance"}}`), &command); err != nil || command.FeedbackNotification == nil || command.FeedbackNotification.Action != "auto_advance" {
		t.Fatalf("existing queued intent lost: %#v %v", command, err)
	}
}

func TestFeedbackCardEnvelopeTakesPrecedenceWithoutDoubleNotice(t *testing.T) {
	var command CreateActivityEventCommand
	if err := json.Unmarshal([]byte(`{"objectType":"feedback","feedbackCardNotification":{"action":"close"},"feedbackNotification":{"action":"accept"}}`), &command); err != nil || command.FeedbackNotification == nil || command.FeedbackNotification.Action != "close" {
		t.Fatalf("card envelope did not take precedence: %#v %v", command, err)
	}
}
