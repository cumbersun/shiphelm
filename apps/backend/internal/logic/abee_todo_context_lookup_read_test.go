package logic

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"testing"
	"time"
)

type todoRecentContextFake struct {
	rows   []repo.AbeeTodoRecentTaskSource
	more   bool
	err    error
	scoped bool
}

func (f *todoRecentContextFake) RecentCreatedTaskSources(_ context.Context, env, app, chat, kind, campaign string, gen int, before time.Time, limit int) ([]repo.AbeeTodoRecentTaskSource, bool, error) {
	f.scoped = env == "test" && app == "app" && chat == "oc_group" && kind == "debug" && campaign == "campaign" && gen == 3 && limit == 20 && !before.IsZero()
	return f.rows, f.more, f.err
}
func TestTodoContextReadsRealOriginalAndRejectsChangedOrForeignSource(t *testing.T) {
	start, end := todoEvidenceWindow()
	original := todoEvidenceMessage("om_original", "我负责约核对会")
	original.CreateTime = timeStringMillis(start.Add(-time.Hour))
	version, _ := abeeTodoMessageVersion(original)
	for _, name := range []string{"exact", "foreign", "changed", "read_failure", "truncated", "unsupported_forward"} {
		t.Run(name, func(t *testing.T) {
			m := original
			f := &todoRecentContextFake{rows: []repo.AbeeTodoRecentTaskSource{{SourceMessageID: m.MessageID, SourceVersion: version}}}
			reader := sourceEditReaderFake{abeeTodoSourceReaderFake: abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{m.MessageID: {m}}}}
			switch name {
			case "foreign":
				m.ChatID = "oc_other"
			case "changed":
				m.Body.Content = `{"text":"这已经是另一场会"}`
			case "read_failure":
				f.err = errors.New("store unavailable")
			case "truncated":
				f.more = true
			case "unsupported_forward":
				m.UpperMessageID = "om_forward"
			}
			reader.items[m.MessageID] = []larkopenapi.ChatMessage{m}
			got, more, err := loadAbeeTodoTaskContext(context.Background(), f, &abeeTodoRunStoreFake{}, reader, repo.AbeeTodoResourceRetry{Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "debug", DebugRunID: "campaign", MembershipGeneration: 3, WindowStart: start, WindowEnd: end})
			if !f.scoped {
				t.Fatal("lookup escaped exact bounded scope")
			}
			if name == "exact" || name == "truncated" {
				if err != nil || len(got) != 1 || got[0].Body.Content != original.Body.Content || more != (name == "truncated") {
					t.Fatalf("missing real original: count=%d more=%v err=%v", len(got), more, err)
				}
			} else if name == "unsupported_forward" {
				if err != nil || len(got) != 0 || !more {
					t.Fatal("unsupported source was trusted", got, more, err)
				}
			} else if err == nil {
				t.Fatal("changed/foreign/unavailable source accepted", got)
			}
		})
	}
}

func TestTodoRetrievedContextEntersOnlyDedicatedLookupEvidence(t *testing.T) {
	start, end := todoEvidenceWindow()
	source := todoEvidenceMessage("om_follow", "刚才那场会议地点改线上")
	original := todoEvidenceMessage("om_original", "我负责约核对会")
	original.CreateTime = timeStringMillis(start.Add(-time.Hour))
	for _, lookup := range []bool{false, true} {
		input := AbeeTodoWindowCollectionInput{Environment: "test", AppID: "app", Group: AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}, WindowStart: start, WindowEnd: end, ResourceFailures: abeeTodoReadOnlyResourceFailures{}}
		if lookup {
			input.TaskContextMessages = []larkopenapi.ChatMessage{original}
			input.TaskContextLookupComplete = true
		}
		e, err := collectAbeeTodoIsolatedEvidence(context.Background(), &abeeDailyHistoryFake{}, input, []larkopenapi.ChatMessage{source}, AbeeDailyCollection{}, map[string]string{})
		if err != nil {
			t.Fatal(err)
		}
		if len(e.Sources) != 1 || e.TaskContextLookupComplete != lookup || len(e.ContextSources) != map[bool]int{false: 0, true: 1}[lookup] {
			t.Fatalf("lookup escaped source isolation: %+v", e)
		}
	}
}
