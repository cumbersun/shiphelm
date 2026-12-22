package larkabee

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestDailyReplayRefreshesSelectedCardsWithoutAnotherModelRun(t *testing.T) {
	reply := `{"published_daily_card_message_ids":["om_final","om_second"]}`
	old := append(replaySnapshot("old body"), map[string]any{"type": "human", "content": "only these two originals"}, aiText(reply))
	stub := &limenStub{turns: [][]map[string]any{old}}
	server := stub.serve()
	defer server.Close()
	reads := 0
	c, err := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "abee", RequireUserSession: true, PublishedCardReplay: func(ctx context.Context, in AskInput, ids []string) (map[string]string, error) {
		reads++
		if in.UserID != "current-user" || in.SessionToken != "delegated" || TurnContextFrom(ctx).MessageID != "om_question" || strings.Join(ids, ",") != "om_final,om_second" {
			t.Fatal("refresh changed authority or selection")
		}
		return map[string]string{"om_final": "first frozen body", "om_second": "second frozen body"}, nil
	}}, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithTurnContext(context.Background(), NewTurnContext("om_question", "oc_current"))
	got, err := c.Ask(ctx, AskInput{UserID: "current-user", SessionToken: "delegated", ConversationID: "current-group/user", Prompt: "only these two originals"})
	if err != nil || got != "first frozen body\n\nsecond frozen body" || reads != 1 || len(stub.prompts) != 1 {
		t.Fatalf("fresh replay failed or reran model: got=%q err=%v reads=%d runs=%d", got, err, reads, len(stub.prompts))
	}
}

func TestDailyReplayRefreshNeverAcceptsDeniedPartialOrMalformedSelection(t *testing.T) {
	for _, mode := range []string{"denied", "partial", "duplicate", "extra prose", "missing turn"} {
		t.Run(mode, func(t *testing.T) {
			reply := `{"published_daily_card_message_ids":["om_final","om_second"]}`
			if mode == "duplicate" {
				reply = `{"published_daily_card_message_ids":["om_final","om_final"]}`
			}
			if mode == "extra prose" {
				reply = `{"published_daily_card_message_id":"om_final","text":"invented"}`
			}
			stub := &limenStub{turns: [][]map[string]any{{{"type": "human", "content": "read"}, aiText(reply)}}}
			server := stub.serve()
			defer server.Close()
			reads := 0
			c, err := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "abee", PublishedCardReplay: func(context.Context, AskInput, []string) (map[string]string, error) {
				reads++
				if mode == "denied" {
					return nil, errors.New("access revoked")
				}
				return map[string]string{"om_final": "first"}, nil
			}}, server.Client())
			if err != nil {
				t.Fatal(err)
			}
			ctx := WithTurnContext(context.Background(), NewTurnContext("om_question", "oc_current"))
			if mode == "missing turn" {
				ctx = context.Background()
			}
			got, err := c.Ask(ctx, AskInput{UserID: "current-user", ConversationID: "group/user", Prompt: "read"})
			if err == nil || got != "" {
				t.Fatal("unverified card exposed")
			}
			if (mode == "duplicate" || mode == "extra prose" || mode == "missing turn") && reads != 0 {
				t.Fatal("invalid selector or missing authority reached lookup")
			}
		})
	}
}
