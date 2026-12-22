package logic

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
)

type abeeTodoObjectVerifierFunc func(context.Context, AbeeDailyVerifyInput) (AbeeDailyVerifyResult, error)
type abeeTodoVerifiedObject struct {
	Source, Version, Author, Reference, Type, ID string
	CheckedAt                                    time.Time
}
type abeeTodoDroppedObject struct {
	CandidateHandle, SourceHandle, ObjectReference, Reason string
}

// verifyAbeeTodoObjects resolves object associations under the source author.
// An explicit reviewed assignment with a literal source URL remains eligible
// as an unverified conversational follow-up when lookup cannot establish it.
func verifyAbeeTodoObjects(ctx context.Context, verify abeeTodoObjectVerifierFunc, evidence AbeeTodoEvidence, review AbeeTodoReview, now func() time.Time) (AbeeTodoReview, error) {
	return verifyAbeeTodoObjectsWithFollowups(ctx, verify, evidence, review, now, nil)
}

// Approvals are trusted operator input, scoped to an exact source and URL.
// They permit only a conversational follow-up when lookup reports not_found;
// they never manufacture a verified object or bypass permission failures.
func verifyAbeeTodoObjectsWithFollowups(ctx context.Context, verify abeeTodoObjectVerifierFunc, evidence AbeeTodoEvidence, review AbeeTodoReview, now func() time.Time, approvals map[string][]string) (AbeeTodoReview, error) {
	resolved := map[string]abeeTodoVerifiedObject{}
	followups := map[string]abeeTodoReferenceFollowup{}
	sources := map[string]AbeeTodoEvidenceSource{}
	for _, s := range evidence.Sources {
		sources[s.Handle] = s
	}
	kept := make([]AbeeTodoExtractCandidate, 0, len(review.Accepted))
	dropped := make([]abeeTodoDroppedObject, 0)
	objectFailures := map[string]bool{}
	hold := func(source, code string) bool {
		if !evidence.isolationEnabled {
			return false
		}
		if review.PendingSources == nil {
			review.PendingSources = map[string]string{}
		}
		review.PendingSources[source] = code
		objectFailures[source] = true
		return true
	}
	for _, candidate := range review.Accepted {
		if candidate.ObjectReference == "" {
			kept = append(kept, candidate)
			continue
		}
		source, ok := sources[candidate.SourceHandle]
		if !ok || source.UpperMessageID != "" || source.SenderOpenID == "" || source.SenderOpenID != candidate.SourceSenderOpenID || now == nil {
			return AbeeTodoReview{}, fmt.Errorf("Abee TODO object reference has invalid source identity")
		}
		message := larkopenapi.ChatMessage{MessageID: source.Handle, ChatID: evidence.ChatID}
		message.Sender.ID = source.SenderOpenID
		// Keep the original author claim, including its literal link. A display
		// number alone may not be searchable and must not hide an exact source URL.
		message.Body.Content = source.ContentJSON
		input := AbeeDailyVerifyInput{AuthorLarkID: source.SenderOpenID, Messages: []larkopenapi.ChatMessage{message}, References: []AbeeDailyReference{{SourceMessageID: source.Handle, Reference: candidate.ObjectReference}}}

		canFollowup := len(approvals) == 0 && sourceAbeeTodoReferenceURL(evidence, source.Handle, candidate.ObjectReference)
		keepFollowup := func() {
			followups[candidate.CandidateHandle] = abeeTodoReferenceFollowup{Source: source.Handle, Version: source.Version, Author: source.SenderOpenID, Reference: candidate.ObjectReference}
			kept = append(kept, candidate)
		}
		var result AbeeDailyVerifyResult
		var err error
		if verify == nil {
			err = fmt.Errorf("verifier unavailable")
		} else {
			result, err = verify(ctx, input)
		}
		if ctx.Err() != nil {
			return AbeeTodoReview{}, ctx.Err()
		}
		if err != nil {
			if canFollowup {
				keepFollowup()
				continue
			}
			if hold(source.Handle, "OBJECT_VERIFIER_UNAVAILABLE") {
				continue
			}
			return AbeeTodoReview{}, fmt.Errorf("Abee TODO object_reference_unverified: verifier_unavailable")
		}
		if len(result.Results) != 1 {
			if canFollowup {
				keepFollowup()
				continue
			}
			dropped = append(dropped, abeeTodoDroppedObject{candidate.CandidateHandle, candidate.SourceHandle, candidate.ObjectReference, "incomplete_results"})
			continue
		}
		row := result.Results[0]
		if row.SourceMessageID != source.Handle || row.Reference != candidate.ObjectReference {
			if canFollowup {
				keepFollowup()
				continue
			}
			dropped = append(dropped, abeeTodoDroppedObject{candidate.CandidateHandle, candidate.SourceHandle, candidate.ObjectReference, "identity_mismatch"})
			continue
		}
		if (row.Status != "verified" && canFollowup) || (row.Status == "not_found" && approvedAbeeTodoReferenceFollowup(evidence, source.Handle, candidate.ObjectReference, approvals)) {
			keepFollowup()
			continue
		}
		if row.Status != "verified" {
			switch safeAbeeTodoVerifyStatus(row.Status) {
			case "not_found", "ambiguous", "invalid_result":
				dropped = append(dropped, abeeTodoDroppedObject{candidate.CandidateHandle, candidate.SourceHandle, candidate.ObjectReference, safeAbeeTodoVerifyStatus(row.Status)})
				continue
			default:
				code := "OBJECT_VERIFICATION_UNAVAILABLE"
				if row.Status == "permission_denied" {
					code = "AWAITING_CLARIFICATION"
				}
				if hold(source.Handle, code) {
					continue
				}
				return AbeeTodoReview{}, fmt.Errorf("Abee TODO object_reference_unverified: %s", safeAbeeTodoVerifyStatus(row.Status))
			}
		}
		if _, err := uuid.Parse(row.ObjectID); err != nil || !validAbeeTodoObjectType(row.ObjectType) {
			if canFollowup {
				keepFollowup()
				continue
			}
			dropped = append(dropped, abeeTodoDroppedObject{candidate.CandidateHandle, candidate.SourceHandle, candidate.ObjectReference, "invalid_object_identity"})
			continue
		}
		if bound := evidence.GroupRequirement; bound != nil && bound.No == candidate.ObjectReference && (row.ObjectType != "requirement" || row.ObjectID != bound.ID) {
			dropped = append(dropped, abeeTodoDroppedObject{candidate.CandidateHandle, candidate.SourceHandle, candidate.ObjectReference, "binding_conflict"})
			continue
		}
		resolved[candidate.CandidateHandle] = abeeTodoVerifiedObject{Source: source.Handle, Version: source.Version, Author: source.SenderOpenID, Reference: candidate.ObjectReference, Type: row.ObjectType, ID: row.ObjectID, CheckedAt: now().UTC().Truncate(time.Microsecond)}
		kept = append(kept, candidate)
	}
	if len(objectFailures) > 0 {
		// Known source families retain their dependency boundary; distinct
		// checked actions in the same readable message remain independent.
		var navigation []larkopenapi.ChatMessage
		for _, source := range append(append([]AbeeTodoEvidenceSource(nil), evidence.Sources...), evidence.ContextSources...) {
			navigation = append(navigation, larkopenapi.ChatMessage{MessageID: source.Handle, RootID: source.RootID, ParentID: source.ParentID, ThreadID: source.ThreadID, UpperMessageID: source.UpperMessageID})
		}
		pending := map[string]string{}
		for id := range objectFailures {
			pending[id] = review.PendingSources[id]
		}
		propagateAbeeTodoSourceFailures(navigation, pending)
		for id, code := range pending {
			if review.PendingSources[id] == "" || review.PendingSources[id] == "AWAITING_CLARIFICATION" {
				review.PendingSources[id] = code
			}
		}
		independent := kept[:0]
		for _, candidate := range kept {
			if pending[candidate.SourceHandle] == "" || objectFailures[candidate.SourceHandle] {
				independent = append(independent, candidate)
			}
		}
		kept = independent
		updates := review.ApprovedTaskUpdates[:0]
		for _, update := range review.ApprovedTaskUpdates {
			if pending[update.SourceHandle] == "" {
				updates = append(updates, update)
			}
		}
		review.ApprovedTaskUpdates = updates
		review.Ready = len(kept) > 0 || len(updates) > 0
	}
	review.Accepted = kept
	review.dropped = dropped
	if len(resolved) == 0 && len(dropped) == 0 && len(followups) == 0 && len(objectFailures) == 0 {
		return review, nil
	}
	payload, err := json.Marshal(struct {
		ModelDigest string
		Objects     map[string]abeeTodoVerifiedObject
		Dropped     []abeeTodoDroppedObject
		Followups   map[string]abeeTodoReferenceFollowup `json:",omitempty"`
		Pending     map[string]string                    `json:",omitempty"`
	}{review.ResultDigest, resolved, dropped, followups, review.PendingSources})
	if err != nil {
		return AbeeTodoReview{}, err
	}
	sum := sha256.Sum256(payload)
	review.ResultDigest = hex.EncodeToString(sum[:])
	review.verifiedObjects = resolved
	review.referenceFollowups = followups
	return review, nil
}
func validAbeeTodoObjectType(v string) bool {
	return v == "requirement" || v == "work_item" || v == "bug" || v == "project"
}
func safeAbeeTodoVerifyStatus(v string) string {
	switch v {
	case "permission_denied", "not_found", "ambiguous", "tool_error":
		return v
	}
	return "invalid_result"
}

// Reuse the daily per-author verifier; never give the inference job's owner a
// personal session or grant the extractor/reviewer Codrive tools.
func newAbeeTodoObjectVerifier(s *svc.ServiceContext) abeeTodoObjectVerifierFunc {
	if s == nil || s.UsersModel == nil || s.AuthCenter == nil {
		return nil
	}
	client, err := NewAbeeDailyVerifyLimenClient(s.Config)
	if err != nil {
		return nil
	}
	profiles, err := larkabee.NewLarkUserProfileLookup(larkabee.LarkChannelConfig{AppID: s.Config.LarkAbee.AppID, AppSecret: s.Config.LarkAbee.AppSecret, OpenBaseURL: s.Config.LarkAbee.OpenBaseURL})
	if err != nil {
		return nil
	}
	resolver := larkabee.NewUserIdentityResolver(profiles, s.UsersModel)
	issuer := LarkSessionIssuer(s.AuthCenter, buildLarkAbeeRuntimeConfig(s.Config).SessionTTL)
	asker := abeeTodoReadOnlyObjectAsker{asker: client}
	return func(ctx context.Context, in AbeeDailyVerifyInput) (AbeeDailyVerifyResult, error) {
		return VerifyAbeeDailyAuthorRefs(ctx, asker, resolver, issuer, in)
	}
}

type abeeTodoReadOnlyObjectAsker struct{ asker abeeDailyVerifyAsker }

func (a abeeTodoReadOnlyObjectAsker) AskWithSnapshot(ctx context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	reply, snapshot, err := a.asker.AskWithSnapshot(ctx, in)
	if err != nil {
		return "", nil, err
	}
	for _, m := range snapshot {
		for _, raw := range anyToolCalls(m) {
			call, ok := raw.(map[string]any)
			name, _ := call["name"].(string)
			if !ok || (name != "read_file" && !isAbeeDailyObjectEvidenceTool(strings.TrimSpace(name))) {
				return "", nil, fmt.Errorf("Abee TODO object verifier used unauthorized tool")
			}
		}
	}
	return reply, snapshot, nil
}

type abeeTodoReferenceFollowup struct{ Source, Version, Author, Reference string }

func approvedAbeeTodoReferenceFollowup(e AbeeTodoEvidence, source, reference string, approvals map[string][]string) bool {
	if e.GroupScope != "unbound" {
		return false
	}
	u, err := url.Parse(reference)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return false
	}
	approved := false
	for _, ref := range approvals[source] {
		if ref == reference {
			approved = true
		}
	}
	if !approved {
		return false
	}
	for _, part := range e.parts[source] {
		if strings.Contains(part, reference) {
			return true
		}
	}
	return false
}

// Only the literal URL already visible in the source may survive a failed
// lookup. This grants no platform read access and supplies no object identity.
func sourceAbeeTodoReferenceURL(e AbeeTodoEvidence, source, reference string) bool {
	u, err := url.Parse(reference)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return false
	}
	for _, part := range e.parts[source] {
		if strings.Contains(part, reference) {
			return true
		}
	}
	return false
}
