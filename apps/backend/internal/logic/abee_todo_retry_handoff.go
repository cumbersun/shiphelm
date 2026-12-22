package logic

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/repo"
	"time"
)

type abeeTodoRetryEditReceipts interface {
	SourceEditItems(context.Context, repo.AbeeTodoSourceRecheck) ([]repo.AbeeTodoItem, error)
	SourceEditForVersion(context.Context, string, string, string, string) (*repo.AbeeTodoEditIntent, error)
}

func abeeTodoSupersededRetrySources(ctx context.Context, claim repo.AbeeTodoResourceRetry, reader abeeTodoSourceReader, store abeeTodoRetryEditReceipts) map[string]string {
	out := map[string]string{}
	if reader == nil || store == nil {
		return out
	}
	var failures map[string]string
	if json.Unmarshal(claim.FailedSources, &failures) != nil {
		return out
	}
	for id, reason := range failures {
		if reason != "SOURCE_CHANGED_AFTER_WINDOW" {
			continue
		}
		func() {
			readCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			rows, err := store.SourceEditItems(readCtx, repo.AbeeTodoSourceRecheck{Environment: claim.Environment, AppID: claim.AppID, ChatID: claim.ChatID, SourceMessageID: id, MembershipGeneration: claim.MembershipGeneration})
			// Multiple action slots require their own reconciliation; never infer that
			// one successful edit completed the entire source.
			if err != nil || len(rows) != 1 {
				return
			}
			item := rows[0]
			if item.ID == "" || item.Environment != claim.Environment || item.AppID != claim.AppID || item.ChatID != claim.ChatID || item.MembershipGeneration != claim.MembershipGeneration || item.RunKind != claim.RunKind || item.DebugRunID != claim.DebugRunID || item.SourceMessageID != id || item.SourceVersion == "" {
				return
			}
			messages, err := reader.GetMessageContents(readCtx, id)
			if err != nil || len(messages) != 1 || messages[0].MessageID != id || messages[0].ChatID != claim.ChatID || messages[0].Deleted {
				return
			}
			version, err := abeeTodoMessageVersion(messages[0])
			if err != nil || version != item.SourceVersion {
				return
			}
			edit, err := store.SourceEditForVersion(readCtx, item.ID, claim.Environment, claim.AppID, version)
			if err != nil || edit == nil || edit.Status != "APPLIED" || edit.ReviewDigest == "" || edit.EvidenceDigest == "" || edit.ItemID != item.ID || edit.Environment != claim.Environment || edit.AppID != claim.AppID || edit.ChatID != claim.ChatID || edit.MembershipGeneration != claim.MembershipGeneration || edit.SourceMessageID != id || edit.SourceVersion != version || edit.After.ID != item.ID || edit.After.Environment != claim.Environment || edit.After.AppID != claim.AppID || edit.After.ChatID != claim.ChatID || edit.After.MembershipGeneration != claim.MembershipGeneration || edit.After.SourceMessageID != id || edit.After.SourceVersion != version || edit.After.RunKind != claim.RunKind || edit.After.DebugRunID != claim.DebugRunID {
				return
			}
			out[id] = repo.AbeeTodoSourceVersionSuperseded
		}()
	}
	return out
}
