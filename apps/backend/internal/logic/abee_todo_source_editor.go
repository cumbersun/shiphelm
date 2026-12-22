package logic

import (
	"context"
	"fmt"
	"strings"
	"time"

	"golang.org/x/net/html"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

type abeeTodoEditSourceReader interface {
	abeeTodoSourceReader
	ListChatMemberOpenIDs(context.Context, string) ([]string, error)
}
type abeeTodoSourceEditStore interface {
	abeeTodoEditExecutionStore
	Load(context.Context, string, string, string) (repo.AbeeTodoItem, bool, error)
	SourceEditItems(context.Context, repo.AbeeTodoSourceRecheck) ([]repo.AbeeTodoItem, error)
	ActiveSourceEdit(context.Context, string, string, string) (*repo.AbeeTodoEditIntent, error)
	SourceEditForVersion(context.Context, string, string, string, string) (*repo.AbeeTodoEditIntent, error)
	StageSourceEdit(context.Context, repo.AbeeTodoSourceRecheck, string, string, string, repo.AbeeTodoSubmission, time.Duration) (repo.AbeeTodoEditIntent, error)
	ClaimSourceEdit(context.Context, string, repo.AbeeTodoSourceRecheck, time.Duration) (repo.AbeeTodoEditIntent, bool, error)
}
type abeeTodoSourceEditor struct {
	items               abeeTodoSourceEditStore
	runs                abeeTodoRunStore
	membership          abeeTodoMembershipReader
	binding             abeeTodoBindingReader
	reader              abeeTodoEditSourceReader
	api                 abeeTodoTaskEditor
	extractor, reviewer abeeTodoAgentAsker
	resources           larkabee.LarkResourceLookup
	objectVerifier      abeeTodoObjectVerifierFunc
	contractDigest      string
	compatibleContracts []string
	activation          time.Time
	maxAge              time.Duration
	now                 func() time.Time
}

func newAbeeTodoSourceEditor(s *svc.ServiceContext, scope repo.AbeeTodoSourceRecheckScope) (*abeeTodoSourceEditor, error) {
	if s == nil || !s.Config.LarkAbee.TodoSourceEditEnabled {
		return nil, nil
	}
	conf := s.Config.LarkAbee
	activation, e := time.Parse(time.RFC3339, strings.TrimSpace(conf.TodoSourceEditActivationTime))
	if e != nil || activation.IsZero() || !scope.Valid() || scope.Environment != webhookEnvironment(s) || scope.AppID != strings.TrimSpace(conf.AppID) || !conf.TodoTaskCleanupEnabled || !validAbeeTodoReviewDigest(conf.TodoContractDigest) || s.DefaultDB == nil || s.LarkAbeeOpenAPIClient == nil || !s.LarkAbeeOpenAPIClient.Ready() {
		return nil, fmt.Errorf("source edit requires activation, exact cleanup scope, reviewed contract and dependencies")
	}
	extractor, e := NewAbeeTodoExtractLimenClient(s.Config)
	if e != nil {
		return nil, e
	}
	reviewer, e := NewAbeeTodoReviewLimenClient(s.Config)
	if e != nil {
		return nil, e
	}
	resources, e := larkabee.NewLarkResourceLookup(larkabee.LarkChannelConfig{AppID: conf.AppID, AppSecret: conf.AppSecret, OpenBaseURL: conf.OpenBaseURL})
	if e != nil {
		return nil, e
	}
	return &abeeTodoSourceEditor{items: repo.NewAbeeTodoRepository(s.DefaultDB), runs: repo.NewAbeeTodoRunRepository(s.DefaultDB, s.Config.LarkAbee.TodoInferenceMaxAttempts), membership: repo.NewAbeeGroupMembershipRepository(s.DefaultDB), binding: repo.NewAbeeTodoGroupBindingReader(s.DefaultDB), reader: s.LarkAbeeOpenAPIClient, api: s.LarkAbeeOpenAPIClient, extractor: extractor, reviewer: reviewer, resources: resources, objectVerifier: newAbeeTodoObjectVerifier(s), contractDigest: conf.TodoContractDigest, compatibleContracts: conf.TodoCompatibleReviewedContractDigests, activation: activation, maxAge: scope.MembershipMaxAge, now: time.Now}, nil
}
func (e *abeeTodoSourceEditor) participants(ctx context.Context, chat, author string, owners ...string) error {
	ids, err := e.reader.ListChatMemberOpenIDs(ctx, chat)
	if err != nil {
		return fmt.Errorf("source edit participants unavailable")
	}
	members := map[string]bool{}
	for _, id := range ids {
		members[id] = true
	}
	foundOwner := len(owners) > 0
	for _, owner := range owners {
		foundOwner = foundOwner && owner != "" && members[owner]
	}
	if err := requireAbeeTodoNonBotOwners(ctx, e.reader, owners); err != nil {
		return err
	}
	if author == "" || !members[author] || !foundOwner {
		return fmt.Errorf("source edit author or original owner left group")
	}
	return nil
}
func (e *abeeTodoSourceEditor) evidence(ctx context.Context, s repo.AbeeTodoSourceRecheck, m larkopenapi.ChatMessage, start, end time.Time) (AbeeTodoEvidence, error) {
	group, err := LoadAbeeTodoGroupContext(ctx, e.membership, e.binding, s.Environment, s.AppID, s.ChatID, e.now(), e.maxAge)
	if err != nil {
		return AbeeTodoEvidence{}, err
	}
	if group.MembershipGeneration != s.MembershipGeneration {
		return AbeeTodoEvidence{}, fmt.Errorf("source edit join generation changed")
	}
	resources, err := ReadAbeeTodoResources(ctx, e.resources, []larkopenapi.ChatMessage{m})
	if err != nil {
		return AbeeTodoEvidence{}, err
	}
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: s.ChatID, WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}, Resources: resources, ResourceLookup: e.resources}, group)
	if err != nil {
		return AbeeTodoEvidence{}, err
	}
	return bindAbeeTodoBotIdentity(ctx, e.reader, evidence)
}
func (e *abeeTodoSourceEditor) verify(evidence AbeeTodoEvidence, item repo.AbeeTodoItem) func(context.Context) error {
	return func(ctx context.Context) error {
		if err := RequireAbeeTodoItemGroupGeneration(ctx, e.membership, item, e.now(), e.maxAge); err != nil {
			return err
		}
		if len(evidence.Sources) != 1 {
			return fmt.Errorf("source edit evidence is not singular")
		}
		if err := e.participants(ctx, item.ChatID, evidence.Sources[0].SenderOpenID, item.OwnerIDs()...); err != nil {
			return err
		}
		if err := RequireAbeeTodoSourceFreshness(ctx, e.reader, evidence); err != nil {
			return err
		}
		if err := RequireAbeeTodoResourceFreshness(ctx, evidence); err != nil {
			return err
		}
		return RequireAbeeTodoItemGroupGeneration(ctx, e.membership, item, e.now(), e.maxAge)
	}
}
func (e *abeeTodoSourceEditor) execute(ctx context.Context, s repo.AbeeTodoSourceRecheck, intent repo.AbeeTodoEditIntent, evidence AbeeTodoEvidence) error {
	claimed, ok, err := e.items.ClaimSourceEdit(ctx, intent.ID, s, e.maxAge)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	return RunAbeeTodoSourceEdit(ctx, e.items, e.api, claimed, e.verify(evidence, claimed.Before), e.maxAge, e.now)
}

// Scope is supplied explicitly at each review; never infer it from a user identity.
func (e *abeeTodoSourceEditor) recordDeferred(ctx context.Context, s repo.AbeeTodoSourceRecheck, evidence AbeeTodoEvidence, review AbeeTodoReview, runID string) error {
	digest, err := evidence.Digest()
	if err != nil {
		return err
	}
	reviewedAt, err := e.runs.RecordReview(ctx, runID, s.Environment, s.AppID, digest, review.ResultDigest, "deferred")
	if err == nil && reviewedAt.IsZero() {
		return fmt.Errorf("source edit deferred review lost frozen run")
	}
	return err
}
func sourceEditDescription(evidence AbeeTodoEvidence, m larkopenapi.ChatMessage, prefix string) string {
	text := abeeTodoSourceDescriptionText(strings.Join(evidence.parts[m.MessageID], "\n"))
	text = readableAbeeTodoMentionText(text, m.Mentions)
	if prefix != "" {
		prefix += "\n"
	}
	return prefix + "范围与要求：" + abeeDailyFactText(text)
}

// Native Lark text edits can wrap paragraphs in HTML. Convert only these
// wrappers for display; keep the frozen evidence and source version unchanged.
func abeeTodoSourceDescriptionText(text string) string {
	trimmed := strings.TrimSpace(text)
	lower := strings.ToLower(trimmed)
	wrapped := false
	for _, tag := range []string{"p", "div"} {
		wrapped = wrapped || ((strings.HasPrefix(lower, "<"+tag+">") || strings.HasPrefix(lower, "<"+tag+" ")) && strings.HasSuffix(lower, "</"+tag+">"))
	}
	if !wrapped {
		return text
	}
	root, err := html.Parse(strings.NewReader(trimmed))
	if err != nil {
		return text
	}
	var out strings.Builder
	newline := func() {
		if out.Len() > 0 && !strings.HasSuffix(out.String(), "\n") {
			out.WriteByte('\n')
		}
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			out.WriteString(n.Data)
			return
		}
		if n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style") {
			return
		}
		block := n.Type == html.ElementNode && (n.Data == "p" || n.Data == "div" || n.Data == "li")
		if block || (n.Type == html.ElementNode && n.Data == "br") {
			newline()
		}
		start := out.Len()
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
		if n.Type == html.ElementNode && n.Data == "a" {
			for _, a := range n.Attr {
				href := strings.TrimSpace(a.Val)
				if a.Key == "href" && (strings.HasPrefix(href, "https://") || strings.HasPrefix(href, "http://")) && strings.TrimSpace(out.String()[start:]) != href {
					out.WriteString("（" + href + "）")
				}
			}
		}
		if block {
			newline()
		}
	}
	walk(root)
	return strings.TrimSpace(out.String())
}

func (e *abeeTodoSourceEditor) recheck(ctx context.Context, s repo.AbeeTodoSourceRecheck, m larkopenapi.ChatMessage) error {
	if e == nil || e.items == nil || e.runs == nil || e.reader == nil || e.api == nil || e.now == nil || e.activation.IsZero() || s.Environment == "" || s.AppID == "" || s.ChatID != m.ChatID || s.SourceMessageID != m.MessageID || m.Deleted {
		return fmt.Errorf("source editor requires exact live source and activation")
	}
	version, err := abeeTodoMessageVersion(m)
	if err != nil {
		return err
	}
	if reader, ok := e.items.(interface {
		ActiveSupplementsForSource(context.Context, repo.AbeeTodoSourceRecheck) ([]repo.AbeeTodoEditIntent, error)
	}); ok {
		active, err := reader.ActiveSupplementsForSource(ctx, s)
		if err != nil {
			return err
		}
		if len(active) > 0 {
			for _, intent := range active {
				if err := e.executeSupplement(ctx, s, intent); err != nil {
					return err
				}
			}
			return nil
		}
	}
	items, err := e.items.SourceEditItems(ctx, s)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return nil
	}
	if len(items) == 1 {
		active, err := e.items.ActiveSourceEdit(ctx, items[0].ID, s.Environment, s.AppID)
		if err != nil {
			return err
		}
		if active != nil && active.MutationKind == "supplement" {
			return e.executeSupplement(ctx, s, *active)
		}
	}
	changed := false
	for _, item := range items {
		changed = changed || item.SourceVersion != version
	}
	if !changed {
		return nil
	}
	if len(items) != 1 {
		return fmt.Errorf("source edit requires an unambiguous single existing item")
	}
	item := items[0]
	pending := repo.PendingSourceEditEligible(item)
	if !pending && ((item.Status != "CREATED" && item.Status != "COMPLETED") || item.TaskGUID == "") {
		return nil
	}
	active, err := e.items.ActiveSourceEdit(ctx, item.ID, s.Environment, s.AppID)
	if err != nil {
		return err
	}
	if active != nil {
		if active.Status == "PATCH_UNKNOWN" {
			if err = RunAbeeTodoSourceEdit(ctx, e.items, e.api, *active, nil, e.maxAge, e.now); err != nil {
				return err
			}
			var found bool
			item, found, err = e.items.Load(ctx, item.ID, s.Environment, s.AppID)
			if err != nil {
				return err
			}
			if !found {
				return fmt.Errorf("source edit item disappeared after reconciliation")
			}
			if item.SourceVersion == version {
				return nil
			}
		} else if active.SourceVersion != version {
			ok, deferErr := e.items.DeferSourceEdit(ctx, *active, "SOURCE_CHANGED")
			if deferErr != nil {
				return deferErr
			}
			if !ok {
				return fmt.Errorf("earlier source edit may already be dispatched")
			}
		} else {
			loader, ok := e.runs.(abeeTodoRunLoader)
			if !ok {
				return fmt.Errorf("source edit recovery requires frozen run loader")
			}
			run, loadErr := loader.Load(ctx, active.RunID, s.Environment, s.AppID)
			if loadErr != nil {
				return loadErr
			}
			if run.SourceEditMessageID != s.SourceMessageID || (run.ContractDigest != e.contractDigest && !abeeTodoReviewedContractCompatible(run.ContractDigest, e.contractDigest, e.compatibleContracts)) || run.EvidenceDigest != active.EvidenceDigest || run.ChatID != s.ChatID || run.MembershipGeneration != s.MembershipGeneration {
				if _, deferErr := e.items.DeferSourceEdit(ctx, *active, "REVIEW_SCOPE_CHANGED"); deferErr != nil {
					return deferErr
				}
				return fmt.Errorf("source edit review scope changed")
			}
			evidence, buildErr := e.evidence(ctx, s, m, run.WindowStart, run.WindowEnd)
			if buildErr != nil {
				return buildErr
			}
			partition, partitionErr := decodeAbeeTodoResourcePartition(run.ResourcePartition)
			if partitionErr != nil {
				return partitionErr
			}
			if partition.BotOpenID == "" {
				evidence.BotOpenID = ""
			}
			digest, _ := evidence.Digest()
			if digest != run.EvidenceDigest {
				return fmt.Errorf("source edit evidence changed")
			}
			return e.execute(ctx, s, *active, evidence)
		}
	}
	editedAt, err := parseAbeeMessageTime(m.UpdateTime)
	if err != nil {
		return fmt.Errorf("source edit timestamp unavailable")
	}
	if editedAt.Before(e.activation) {
		return nil
	}
	createdAt, err := parseAbeeMessageTime(m.CreateTime)
	if err != nil || !editedAt.After(createdAt) || editedAt.After(e.now()) {
		return fmt.Errorf("source edit timestamp is not verified")
	}
	if previous, lookupErr := e.items.SourceEditForVersion(ctx, item.ID, s.Environment, s.AppID, version); lookupErr != nil {
		return lookupErr
	} else if previous != nil {
		if previous.Status == "APPLIED" {
			return nil
		}
		return fmt.Errorf("source edit version already deferred")
	}
	if err = e.participants(ctx, s.ChatID, m.Sender.ID, item.OwnerIDs()...); err != nil {
		return err
	}
	start := editedAt.Truncate(time.Second)
	end := start.Add(time.Second)
	if e.now().Before(end) {
		return fmt.Errorf("source edit window not complete")
	}
	evidence, err := e.evidence(ctx, s, m, start, end)
	if err != nil {
		return err
	}
	input := AbeeTodoAgentRunInput{Environment: s.Environment, AppID: s.AppID, RunKind: item.RunKind, DebugRunID: item.DebugRunID, SourceEditMessageID: s.SourceMessageID, ContractDigest: e.contractDigest, MembershipMaxAge: e.maxAge, ResourceLookup: e.resources, ObjectVerifier: e.objectVerifier}
	review, runID, err := RunAbeeTodoReviewedWindow(ctx, e.membership, e.reader, e.runs, e.extractor, e.reviewer, evidence, input, e.now)
	if err != nil {
		return err
	}
	// An independently checked latest revision can withdraw an unsent intent.
	// A no_todo receipt is not permission to delete an existing remote Task.
	if pending && review.Ready && !review.AlreadySubmitted && len(review.Accepted) == 0 && len(review.ApprovedTaskUpdates) == 0 && len(review.PendingSources) == 0 {
		if err := e.verify(evidence, item)(ctx); err != nil {
			return err
		}
		digest, err := evidence.Digest()
		if err != nil {
			return err
		}
		store, ok := e.items.(interface {
			CancelReviewedPendingSource(context.Context, repo.AbeeTodoSourceRecheck, string, string, string, string, string, time.Duration) (repo.AbeeTodoEditIntent, error)
		})
		if !ok {
			return fmt.Errorf("pending source cancellation requires durable reviewed audit")
		}
		_, err = store.CancelReviewedPendingSource(ctx, s, item.ID, runID, version, digest, review.ResultDigest, e.maxAge)
		return err
	}
	if review.AlreadyReviewed || !review.Ready || len(review.Accepted) != 1 {
		if !review.AlreadyReviewed && review.Ready && len(review.Accepted) > 0 {
			if err := e.recordDeferred(ctx, s, evidence, review, runID); err != nil {
				return err
			}
		}
		return fmt.Errorf("source edit review is not a new single-item approval")
	}
	plan, err := PlanAbeeTodoReviewedRun(evidence, review, input)
	if err != nil || len(plan) != 1 {
		if deferErr := e.recordDeferred(ctx, s, evidence, review, runID); deferErr != nil {
			return deferErr
		}
		return fmt.Errorf("source edit plan requires further verification")
	}
	proposal := plan[0]
	if !repo.SameAbeeTodoOwners(proposal.Item, item) || proposal.Item.ObjectType != item.ObjectType || proposal.Item.ObjectID != item.ObjectID || proposal.Item.ObjectReference != item.ObjectReference {
		if deferErr := e.recordDeferred(ctx, s, evidence, review, runID); deferErr != nil {
			return deferErr
		}
		return fmt.Errorf("source edit owner or associated object changed")
	}
	// Omitting a new deadline is not permission to move the original deadline.
	if strings.TrimSpace(review.Accepted[0].DueText) == "" {
		proposal.Item.DueDate = item.DueDate
		proposal.Item.DueAt = item.DueAt
	}
	if pending && item.RunKind == "daily" {
		// Editing an already queued item refreshes evidence, not its batch.
		proposal.Item.CreateAfter = item.CreateAfter
		if !proposal.Item.CreateAfter.After(proposal.Item.RecognizedAt) {
			proposal.Item.CreateAfter = proposal.Item.RecognizedAt.Add(time.Second)
		}
	}
	if pending && item.RunKind == "debug" {
		buffer := item.CreateAfter.Sub(item.RecognizedAt)
		if !validAbeeQCDuration(buffer) {
			return fmt.Errorf("pending source edit has no verified debug buffer")
		}
		proposal.Item.CreateAfter = proposal.Item.RecognizedAt.Add(buffer)
	}
	proposal.Item.Description = sourceEditDescription(evidence, m, proposal.Item.Description)
	if err = e.verify(evidence, item)(ctx); err != nil {
		return err
	}
	digest, err := evidence.Digest()
	if err != nil {
		return err
	}
	intent, err := e.items.StageSourceEdit(ctx, s, runID, digest, review.ResultDigest, proposal, e.maxAge)
	if err != nil {
		return err
	}
	if intent.Status == "APPLIED" {
		return nil
	}
	return e.execute(ctx, s, intent, evidence)
}
