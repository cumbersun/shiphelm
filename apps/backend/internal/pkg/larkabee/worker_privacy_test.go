package larkabee

import (
	"bytes"
	"context"
	"errors"
	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
	"log"
	"strings"
	"testing"
)

func TestWorkerFailureLogsExcludeDependencyDetailsAndMentionPII(t *testing.T) {
	var output bytes.Buffer
	old := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(old)
	worker := NewWorker(newFakeChannel(), NewService(&stubAsker{reply: "unused"}, ServiceConfig{}), &erroringResolver{err: errors.New(dependencyPrivateMarker)})
	_, err := worker.replyFor(context.Background(), &channeltypes.NormalizedMessage{MessageID: "om_coordinate", ChatID: "oc_coordinate", ChatType: "group", UserID: "ou_fixture", Mentions: []channeltypes.Mention{{Name: dependencyPrivateMarker, OpenID: "ou_private"}}}, "fixture", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithTurnContext(context.Background(), TurnContext{TurnID: "turn-coordinate", ChatID: "oc_coordinate", MessageID: "om_coordinate"})
	logTurnEvent(ctx, "lark_abee_turn_writes_failed", map[string]any{"error": dependencyPrivateMarker})
	// A failed log serialization must never fall back to dumping arbitrary fields.
	logTurnEvent(ctx, "lark_abee_query_failed", map[string]any{"error": dependencyPrivateMarker, "untrusted": make(chan string)})
	text := output.String()
	if strings.Contains(text, dependencyPrivateMarker) || strings.Contains(text, "ou_private") {
		t.Fatal("failure logs leaked upstream/private mention detail")
	}
	for _, coordinate := range []string{"om_coordinate", "oc_coordinate", "turn-coordinate"} {
		if !strings.Contains(text, coordinate) {
			t.Fatal("trace coordinates missing")
		}
	}
}
