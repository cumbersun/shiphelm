package logic

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/repo"
	"io"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

// AbeeTodoEvidenceInput must only be marked complete after all message pages,
// thread replies and required resources in this slice have been inspected.
type AbeeTodoEvidenceInput struct {
	UnavailableContextIDs map[string]string
	ReadOnlySourceIDs     map[string]bool
	ChatID                string
	GroupScope            string
	GroupRequirement      *AbeeDailyGroupRequirement
	WindowStart           time.Time
	WindowEnd             time.Time
	Complete              bool
	Messages              []larkopenapi.ChatMessage
	ContextMessages       []larkopenapi.ChatMessage
	Resources             []AbeeTodoResource
	ResourceLookup        larkabee.LarkResourceLookup
}

type AbeeTodoResourceManifest struct {
	Handle          string `json:"resource_handle"`
	SourceMessageID string `json:"source_message_id"`
	SourceVersion   string `json:"source_version"`
	ResourceKey     string `json:"resource_key"`
	ResourceType    string `json:"resource_type"`
	SHA256          string `json:"sha256"`
	FileName        string `json:"file_name"`
}

type AbeeTodoEvidenceSource struct {
	ResourceAvailability string            `json:"resource_availability,omitempty"`
	Handle               string            `json:"source_handle"`
	UpperMessageID       string            `json:"upper_message_id,omitempty"`
	FromOtherChat        bool              `json:"from_other_chat,omitempty"`
	MessageType          string            `json:"message_type"`
	Version              string            `json:"source_version"`
	CreatedAt            string            `json:"created_at"`
	UpdatedAt            string            `json:"updated_at,omitempty"`
	SenderOpenID         string            `json:"sender_open_id"`
	SenderType           string            `json:"sender_type,omitempty"`
	SenderID             string            `json:"sender_id,omitempty"`
	ContentJSON          string            `json:"content_json"`
	Mentions             []json.RawMessage `json:"mentions"`
	RootID               string            `json:"root_id,omitempty"`
	ParentID             string            `json:"parent_id,omitempty"`
	ThreadID             string            `json:"thread_id,omitempty"`
}

type AbeeTodoEvidence struct {
	BotOpenID string `json:"bot_open_id,omitempty"`
	// A validated proposal may survive removal of a changed source family.
	// It is revalidated against this exact input and independently audited;
	// it is never a review receipt or a model-controlled input.
	extractionSeed             *AbeeTodoExtraction
	TaskContextDirectory       []abeeTodoTaskDirectoryEntry `json:"task_context_directory,omitempty"`
	TaskContextLookupComplete  bool                         `json:"task_context_lookup_complete,omitempty"`
	TaskContextLookupTruncated bool                         `json:"task_context_lookup_truncated,omitempty"`
	membershipBaseline         time.Time                    // Set only after the complete live creation preflight; never model/JSON input.
	// Set only by the creation preflight after checking the persisted same-item audit.
	pendingSourceEdit      bool
	pendingSourceRecovery  bool
	recoveryParentRunID    string
	priorSubmittedActions  []repo.AbeeTodoSubmittedAction
	priorCandidateQuotes   []abeeTodoPriorCandidateQuote
	ReadOnlySourceHandles  []string `json:"read_only_source_handles,omitempty"`
	ReviewIsolationVersion int      `json:"review_isolation_version,omitempty"`
	RetryAttempt           int      `json:"retry_attempt,omitempty"`
	isolationEnabled       bool
	UnavailableSources     map[string]string          `json:"unavailable_sources,omitempty"`
	RetrySourceHandles     []string                   `json:"retry_source_handles,omitempty"`
	ChatID                 string                     `json:"chat_id"`
	GroupScope             string                     `json:"group_scope"`
	GroupRequirement       *AbeeDailyGroupRequirement `json:"group_requirement,omitempty"`
	MembershipGeneration   int                        `json:"membership_generation,omitempty"`
	WindowStart            string                     `json:"window_start"`
	WindowEnd              string                     `json:"window_end"`
	Sources                []AbeeTodoEvidenceSource   `json:"sources"`
	ContextSources         []AbeeTodoEvidenceSource   `json:"context_sources,omitempty"`
	Resources              []AbeeTodoResourceManifest `json:"resources,omitempty"`
	threadIDs              []string
	parts                  map[string][]string
	mentions               map[string]map[string]string
	resourceFiles          []larkabee.UploadFile
	resourceLookup         larkabee.LarkResourceLookup
	sourceNavigation       map[string]larkopenapi.ChatMessage
	rootMetadata           map[string]abeeTodoRootMetadata
	latestRootVersions     map[string]string
}

// BuildAbeeTodoEvidence freezes a complete message slice. A missing page is
// an error at this boundary, never a valid empty TODO result.
func BuildAbeeTodoEvidence(input AbeeTodoEvidenceInput) (AbeeTodoEvidence, error) {
	if strings.TrimSpace(input.ChatID) == "" || !input.Complete || input.WindowStart.IsZero() || !input.WindowStart.Before(input.WindowEnd) {
		return AbeeTodoEvidence{}, fmt.Errorf("Abee TODO evidence requires a complete scoped window")
	}
	scope := strings.TrimSpace(input.GroupScope)
	if scope == "" {
		scope = "unbound"
	}
	if scope != "unbound" && scope != "auto_requirement" && scope != "auto_requirement_unresolved" && scope != "other_binding" {
		return AbeeTodoEvidence{}, fmt.Errorf("Abee TODO evidence has invalid group scope")
	}
	if scope == "auto_requirement" {
		if input.GroupRequirement == nil || strings.TrimSpace(input.GroupRequirement.ID) == "" || strings.TrimSpace(input.GroupRequirement.No) == "" || strings.TrimSpace(input.GroupRequirement.Title) == "" {
			return AbeeTodoEvidence{}, fmt.Errorf("Abee TODO evidence requires verified group requirement")
		}
	} else if input.GroupRequirement != nil {
		return AbeeTodoEvidence{}, fmt.Errorf("Abee TODO evidence has unexpected group requirement")
	}
	evidence := AbeeTodoEvidence{ChatID: input.ChatID, GroupScope: scope, GroupRequirement: input.GroupRequirement, WindowStart: input.WindowStart.In(abeeDailyZone).Format(time.RFC3339), WindowEnd: input.WindowEnd.In(abeeDailyZone).Format(time.RFC3339), Sources: make([]AbeeTodoEvidenceSource, 0, len(input.Messages)), parts: map[string][]string{}, mentions: map[string]map[string]string{}, sourceNavigation: map[string]larkopenapi.ChatMessage{}}
	resourceBySource, err := freezeAbeeTodoResources(input, &evidence)
	if err != nil {
		return AbeeTodoEvidence{}, err
	}
	if input.GroupRequirement != nil {
		copyRequirement := *input.GroupRequirement
		evidence.GroupRequirement = &copyRequirement
	}
	for _, message := range input.Messages {
		id := strings.TrimSpace(message.MessageID)
		if id == "" || message.ChatID != input.ChatID || message.Deleted || message.Sender.SenderType != "user" || strings.TrimSpace(message.Sender.ID) == "" || evidence.parts[id] != nil {
			return AbeeTodoEvidence{}, fmt.Errorf("Abee TODO evidence has invalid source identity")
		}
		created, err := parseAbeeMessageTime(message.CreateTime)
		if err != nil {
			return AbeeTodoEvidence{}, fmt.Errorf("Abee TODO evidence has invalid create time: %w", err)
		}
		updated := time.Time{}
		if message.UpdateTime != "" {
			updated, err = parseAbeeMessageTime(message.UpdateTime)
			if err != nil || updated.Before(created) {
				return AbeeTodoEvidence{}, fmt.Errorf("Abee TODO evidence has invalid update time")
			}
		}
		inWindow := func(at time.Time) bool {
			return !at.IsZero() && !at.Before(input.WindowStart) && at.Before(input.WindowEnd)
		}
		if inWindow(created) && !updated.IsZero() && !updated.Before(input.WindowEnd) {
			return AbeeTodoEvidence{}, fmt.Errorf("Abee TODO source changed after frozen window")
		}
		if !inWindow(created) && !inWindow(updated) {
			return AbeeTodoEvidence{}, fmt.Errorf("Abee TODO evidence source is outside the window")
		}
		var body any
		if err := json.Unmarshal([]byte(message.Body.Content), &body); err != nil {
			return AbeeTodoEvidence{}, fmt.Errorf("Abee TODO evidence has unreadable content: %w", err)
		}
		if abeeTodoNeedsResourceRead(message.MsgType, body) && len(resourceBySource[id]) == 0 {
			return AbeeTodoEvidence{}, fmt.Errorf("Abee TODO source %s has an unread resource", id)
		}
		parts := []string{}
		walkAbeeDailyStrings(body, func(value string) { parts = append(parts, value) })
		if len(parts) == 0 {
			parts = append(parts, "")
		}
		evidence.parts[id] = parts
		mentionIDs := map[string]string{}
		for _, raw := range message.Mentions {
			var mention struct {
				Key string `json:"key"`
				ID  string `json:"id"`
			}
			if err := json.Unmarshal(raw, &mention); err != nil || strings.TrimSpace(mention.Key) == "" || strings.TrimSpace(mention.ID) == "" || mentionIDs[mention.Key] != "" {
				return AbeeTodoEvidence{}, fmt.Errorf("Abee TODO evidence has invalid mention")
			}
			mentionIDs[mention.Key] = mention.ID
		}
		evidence.mentions[id] = mentionIDs
		frozenMentions := make([]json.RawMessage, len(message.Mentions))
		for index, raw := range message.Mentions {
			frozenMentions[index] = append(json.RawMessage(nil), raw...)
		}
		version, err := abeeTodoMessageVersion(message)
		if err != nil {
			return AbeeTodoEvidence{}, fmt.Errorf("Abee TODO evidence cannot version source: %w", err)
		}
		source := AbeeTodoEvidenceSource{Handle: id, UpperMessageID: message.UpperMessageID, MessageType: message.MsgType, Version: version, CreatedAt: created.In(abeeDailyZone).Format(time.RFC3339), SenderOpenID: message.Sender.ID, ContentJSON: message.Body.Content, Mentions: frozenMentions, RootID: message.RootID, ParentID: message.ParentID, ThreadID: message.ThreadID}
		if !updated.IsZero() {
			source.UpdatedAt = updated.In(abeeDailyZone).Format(time.RFC3339)
		}
		evidence.Sources = append(evidence.Sources, source)
		evidence.rememberRootMetadata(message, version)
		evidence.sourceNavigation[id] = larkopenapi.ChatMessage{
			MessageID: id, ChatID: input.ChatID, MessagePosition: message.MessagePosition,
			ThreadID: message.ThreadID, ThreadMessagePosition: message.ThreadMessagePosition,
			MessageAppLink: message.MessageAppLink,
		}
	}
	contextSeen := map[string]bool{}
	forwardNodes := map[string]larkopenapi.ChatMessage{}
	for _, message := range input.Messages {
		forwardNodes[message.MessageID] = message
	}
	for _, message := range input.ContextMessages {
		if message.MessageID != "" {
			if _, exists := forwardNodes[message.MessageID]; exists {
				return AbeeTodoEvidence{}, fmt.Errorf("Abee TODO context duplicates a source")
			}
			forwardNodes[message.MessageID] = message
		}
	}
	for _, message := range input.ContextMessages {
		id := strings.TrimSpace(message.MessageID)
		check, err := checkAbeeTodoContextMessage(input, message, evidence.parts[id] != nil || contextSeen[id], forwardNodes, len(resourceBySource[id]) > 0)
		if err != nil {
			return AbeeTodoEvidence{}, err
		}
		appContext, forwarded, readOnly, opaque, created, updated := check.appContext, check.forwarded, check.readOnly, check.opaque, check.created, check.updated
		frozenMentions := make([]json.RawMessage, len(message.Mentions))
		for index, raw := range message.Mentions {
			frozenMentions[index] = append(json.RawMessage(nil), raw...)
		}
		version, err := abeeTodoMessageVersion(message)
		if err != nil {
			return AbeeTodoEvidence{}, fmt.Errorf("Abee TODO context cannot version source: %w", err)
		}
		source := AbeeTodoEvidenceSource{Handle: id, UpperMessageID: message.UpperMessageID, FromOtherChat: forwarded && message.ChatID != input.ChatID, MessageType: message.MsgType, Version: version, CreatedAt: created.In(abeeDailyZone).Format(time.RFC3339), SenderOpenID: message.Sender.ID, ContentJSON: message.Body.Content, Mentions: frozenMentions, RootID: message.RootID, ParentID: message.ParentID, ThreadID: message.ThreadID}
		if opaque {
			source.ResourceAvailability = "unavailable"
		}
		if appContext {
			source.SenderOpenID = ""
			source.SenderType, source.SenderID = "app", message.Sender.ID
		}
		if !updated.IsZero() {
			source.UpdatedAt = updated.In(abeeDailyZone).Format(time.RFC3339)
		}
		evidence.ContextSources = append(evidence.ContextSources, source)
		evidence.rememberRootMetadata(message, version)
		if !forwarded {
			evidence.sourceNavigation[id] = larkopenapi.ChatMessage{MessageID: id, ChatID: message.ChatID, ThreadID: message.ThreadID, MessagePosition: message.MessagePosition, MessageAppLink: message.MessageAppLink}
		}
		if readOnly {
			evidence.ReadOnlySourceHandles = append(evidence.ReadOnlySourceHandles, id)
		}
		contextSeen[id] = true
	}
	sort.Slice(evidence.Sources, func(i, j int) bool {
		if evidence.Sources[i].CreatedAt != evidence.Sources[j].CreatedAt {
			return evidence.Sources[i].CreatedAt < evidence.Sources[j].CreatedAt
		}
		return evidence.Sources[i].Handle < evidence.Sources[j].Handle
	})
	sort.Slice(evidence.ContextSources, func(i, j int) bool {
		if evidence.ContextSources[i].CreatedAt != evidence.ContextSources[j].CreatedAt {
			return evidence.ContextSources[i].CreatedAt < evidence.ContextSources[j].CreatedAt
		}
		return evidence.ContextSources[i].Handle < evidence.ContextSources[j].Handle
	})
	sort.Strings(evidence.ReadOnlySourceHandles)
	return evidence, nil
}

func freezeAbeeTodoResources(input AbeeTodoEvidenceInput, evidence *AbeeTodoEvidence) (map[string][]AbeeTodoResource, error) {
	bySource := make(map[string][]AbeeTodoResource)
	for _, resource := range input.Resources {
		bySource[resource.SourceMessageID] = append(bySource[resource.SourceMessageID], resource)
	}
	if len(input.Resources) > 0 && input.ResourceLookup == nil {
		return nil, fmt.Errorf("Abee TODO resource evidence requires a freshness reader")
	}
	messageByID := make(map[string]larkopenapi.ChatMessage)
	for _, message := range input.Messages {
		if input.UnavailableContextIDs[message.MessageID] != "" {
			return nil, fmt.Errorf("Abee TODO unavailable material cannot be an actionable source")
		}
	}
	for _, message := range append(append([]larkopenapi.ChatMessage(nil), input.Messages...), input.ContextMessages...) {
		if message.MessageID == "" || messageByID[message.MessageID].MessageID != "" {
			return nil, fmt.Errorf("Abee TODO resource evidence has duplicate or missing source")
		}
		messageByID[message.MessageID] = message
	}
	for sourceID := range bySource {
		if messageByID[sourceID].MessageID == "" {
			return nil, fmt.Errorf("Abee TODO resource has no frozen source")
		}
	}
	ids := make([]string, 0, len(messageByID))
	for id := range messageByID {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var total int64
	for _, id := range ids {
		message := messageByID[id]
		var body any
		if err := json.Unmarshal([]byte(message.Body.Content), &body); err != nil {
			return nil, fmt.Errorf("Abee TODO resource source has invalid content")
		}
		if code := input.UnavailableContextIDs[id]; code != "" {
			if !abeeTodoOpaqueMaterial(message, code) || len(bySource[id]) != 0 {
				return nil, fmt.Errorf("Abee TODO unavailable context cannot claim read resource bytes")
			}
			continue
		}
		if message.Sender.SenderType == "app" && message.MsgType == "interactive" {
			if len(bySource[id]) != 0 {
				return nil, fmt.Errorf("Abee TODO app background cannot assert linked resource contents")
			}
			continue
		}
		found := larkabee.ExtractLarkMessageAttachments(message.MsgType, message.Body.Content)
		if message.MsgType == "post" {
			expected, unsupported := abeeTodoCanonicalPostInventory(body)
			if unsupported || expected != len(found) {
				return nil, fmt.Errorf("Abee TODO rich source has unresolved material")
			}
		}
		resources := bySource[id]
		if len(found) != len(resources) || len(found) > maxAbeeDailyAttachmentsPerMessage {
			return nil, fmt.Errorf("Abee TODO resource inventory is incomplete")
		}
		if len(found) == 0 {
			continue
		}
		version, err := abeeTodoMessageVersion(message)
		if err != nil {
			return nil, fmt.Errorf("version Abee TODO resource source: %w", err)
		}
		for ordinal, attachment := range found {
			resource := resources[ordinal]
			if !abeeDailyAttachmentSupported(attachment) || resource.SourceVersion != version || resource.ResourceKey != attachment.Key || resource.ResourceType != attachment.Type || len(resource.File.Data) == 0 {
				return nil, fmt.Errorf("Abee TODO resource differs from source inventory")
			}
			total += int64(len(resource.File.Data))
			if total > maxAbeeDailyAttachmentBytes {
				return nil, fmt.Errorf("Abee TODO resource evidence exceeds byte limit")
			}
			digest := sha256.Sum256(resource.File.Data)
			if resource.SHA256 != hex.EncodeToString(digest[:]) {
				return nil, fmt.Errorf("Abee TODO resource bytes differ from digest")
			}
			file := larkabee.UploadFile{Name: safeAbeeDailyAttachmentName(resource.File.Name), Data: append([]byte(nil), resource.File.Data...)}
			if file.Name == "" {
				return nil, fmt.Errorf("Abee TODO resource has no upload name")
			}
			evidence.Resources = append(evidence.Resources, AbeeTodoResourceManifest{Handle: fmt.Sprintf("%s/%d", id, ordinal), SourceMessageID: id, SourceVersion: version, ResourceKey: attachment.Key, ResourceType: attachment.Type, SHA256: resource.SHA256, FileName: file.Name})
			evidence.resourceFiles = append(evidence.resourceFiles, file)
		}
	}
	evidence.resourceLookup = input.ResourceLookup
	return bySource, nil
}

// Until the resource reader feeds versioned contents into the evidence pack,
// a resource-bearing message cannot truthfully be called completely reviewed.
func abeeTodoNeedsResourceRead(messageType string, body any) bool {
	if messageType != "text" && messageType != "post" && messageType != "merge_forward" {
		return true
	}
	var walk func(any) bool
	walk = func(value any) bool {
		switch typed := value.(type) {
		case string:
			return false // A visible URL does not claim its target was read.
		case []any:
			for _, part := range typed {
				if walk(part) {
					return true
				}
			}
		case map[string]any:
			for key, part := range typed {
				switch strings.ToLower(key) {
				case "image_key", "file_key", "media_key", "audio_key", "video_key", "file_id", "image_id":
					if part != nil && part != "" {
						return true
					}
				case "tag":
					if tag, ok := part.(string); ok && (tag == "img" || tag == "file" || tag == "audio" || tag == "video") {
						return true
					}
				}
				if walk(part) {
					return true
				}
			}
		}
		return false
	}
	return walk(body)
}

// Digest identifies the frozen, canonical agent input. The source arrays are
// sorted at construction so a different API page order does not invent a new
// run. Machine-only validation maps are intentionally not serialized.
func (e AbeeTodoEvidence) Digest() (string, error) {
	if e.parts == nil || e.ChatID == "" || e.WindowStart == "" || e.WindowEnd == "" {
		return "", fmt.Errorf("Abee TODO digest requires validated frozen evidence")
	}
	encoded, err := json.Marshal(e)
	if err != nil {
		return "", fmt.Errorf("marshal Abee TODO evidence digest: %w", err)
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

// SourceMessageURL uses navigation metadata from the freshly collected window.
// It is deliberately excluded from the inference digest: different IM read
// endpoints can omit this hint without changing the message's actual content.
func (e AbeeTodoEvidence) SourceMessageURL(sourceHandle, appLinkHost string) (string, error) {
	if e.sourceNavigation == nil || sourceHandle == "" {
		return "", fmt.Errorf("Abee TODO source navigation requires a fresh window")
	}
	message, ok := e.sourceNavigation[sourceHandle]
	if !ok {
		return "", fmt.Errorf("Abee TODO source is absent from fresh window")
	}
	// Lark adds thread_id to a top-level message once replies exist. Its
	// thread position -1 and absent reply ancestry still prove a chat root;
	// keep the API's exact chat position instead of treating it as a reply.
	if message.ThreadID != "" && message.ThreadMessagePosition == "-1" {
		for _, source := range e.Sources {
			rootMatches := source.ThreadID == message.ThreadID
			if saved, ok := e.rootMetadata[sourceHandle]; ok && saved.Version == source.Version {
				_, verified := canonicalAbeeTodoRoot(message, saved, e.ChatID)
				rootMatches = rootMatches || verified
			}
			if source.Handle == sourceHandle && rootMatches &&
				source.RootID == "" && source.ParentID == "" && !source.FromOtherChat {
				message.ThreadID = ""
				break
			}
		}
	}
	return larkopenapi.TodoMessageSourceURL(message, e.ChatID, appLinkHost)
}

func abeeTodoMessageVersion(message larkopenapi.ChatMessage) (string, error) {
	// Navigation hints may be returned by one IM endpoint but omitted by
	// another. They are not source content and must not invalidate a review.
	message.MessagePosition = ""
	message.ThreadMessagePosition = ""
	message.MessageAppLink = ""
	encoded, err := json.Marshal(message)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

type AbeeTodoCoverage struct {
	ContextLookup string `json:"context_lookup,omitempty"`
	SourceHandle  string `json:"source_handle"`
	Status        string `json:"status"`
}

type AbeeTodoResourceCoverage struct {
	ResourceHandle string `json:"resource_handle"`
	Status         string `json:"status"`
}

type AbeeTodoExecutionParameters struct {
	Status string `json:"status"`
	Quote  string `json:"quote"`
}

type AbeeTodoExtractCandidate struct {
	DeadlineResource         *AbeeTodoDeadlineResource `json:"deadline_resource,omitempty"`
	reviewedDeadlineResource bool
	DeadlineSource           *AbeeTodoSupplement `json:"deadline_source,omitempty"`
	reviewedDeadlineSource   bool
	Supplements              []AbeeTodoSupplement `json:"supplements,omitempty"`
	reviewedSupplements      bool
	ContextIndependenceQuote string                       `json:"context_independence_quote,omitempty"`
	Execution                *AbeeTodoExecutionParameters `json:"execution,omitempty"`
	reviewedExecution        bool

	CandidateHandle       string                      `json:"candidate_handle"`
	SourceHandle          string                      `json:"source_handle"`
	EvidenceQuote         string                      `json:"evidence_quote"`
	Action                string                      `json:"action"`
	DueText               string                      `json:"due_text,omitempty"`
	Deadline              *AbeeTodoDeadlineParameters `json:"deadline,omitempty"`
	reviewedDeadline      bool
	DeadlineScopeQuote    string `json:"deadline_scope_quote,omitempty"`
	reviewedDeadlineScope bool
	ObjectReference       string `json:"object_reference,omitempty"`
	ConditionText         string `json:"condition_text,omitempty"`
	DependencyQuote       string `json:"dependency_quote,omitempty"`
	reviewedDependency    bool
	Decision              string   `json:"decision"`
	AssigneeKind          string   `json:"assignee_kind"`
	AssigneeRef           string   `json:"assignee_ref,omitempty"`
	AssigneeRefs          []string `json:"assignee_refs,omitempty"`
	AssigneeOpenIDs       []string `json:"-"`
	reviewedOwners        bool
	AssigneeOpenID        string `json:"-"`
	SourceSenderOpenID    string `json:"-"`
}

type AbeeTodoExtraction struct {
	TaskUpdates      []AbeeTodoTaskUpdate       `json:"task_updates,omitempty"`
	SchemaVersion    string                     `json:"schema_version"`
	Coverage         []AbeeTodoCoverage         `json:"coverage"`
	ResourceCoverage []AbeeTodoResourceCoverage `json:"resource_coverage,omitempty"`
	Candidates       []AbeeTodoExtractCandidate `json:"candidates"`
}

type abeeTodoSourceContractError struct {
	SourceHandle string
	Code         string
	Message      string
}

func (e *abeeTodoSourceContractError) Error() string {
	return fmt.Sprintf("%s (source_handle=%s)", e.Message, e.SourceHandle)
}

// ValidateAbeeTodoExtraction treats the model response as an untrusted proposal.
// Machine identities come only from the frozen Lark evidence, not model JSON.
func ValidateAbeeTodoExtraction(evidence AbeeTodoEvidence, raw []byte) (AbeeTodoExtraction, error) {
	var result AbeeTodoExtraction
	decoder := json.NewDecoder(strings.NewReader(abeeAgentJSONPayload(string(raw))))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return result, fmt.Errorf("decode Abee TODO extraction: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return result, fmt.Errorf("Abee TODO extraction has trailing data")
	}
	if (result.SchemaVersion != "1" && result.SchemaVersion != "2") || result.Coverage == nil || result.Candidates == nil || len(result.Coverage) != len(evidence.Sources) || len(result.Candidates) > 100 {
		return result, fmt.Errorf("Abee TODO extraction has invalid schema or coverage size")
	}
	if err := validateAbeeTodoResourceCoverage(evidence, result.ResourceCoverage, "read", "defer"); err != nil {
		return result, fmt.Errorf("Abee TODO extraction resource coverage: %w", err)
	}
	if evidence.TaskContextLookupComplete && len(result.Candidates) > 0 {
		return result, fmt.Errorf("existing Task context lookup cannot create new tasks")
	}
	covered := map[string]string{}
	for _, row := range result.Coverage {
		if err := validateAbeeTodoContextLookup(evidence, row.ContextLookup); err != nil {
			return result, err
		}

		if evidence.parts[row.SourceHandle] == nil || covered[row.SourceHandle] != "" || (row.Status != "candidate" && row.Status != "none" && row.Status != "defer") {
			return result, fmt.Errorf("Abee TODO extraction has invalid coverage")
		}
		covered[row.SourceHandle] = row.Status
	}
	resourceSources := map[string]string{}
	for _, resource := range evidence.Resources {
		resourceSources[resource.Handle] = resource.SourceMessageID
	}
	for _, row := range result.ResourceCoverage {
		if row.Status != "defer" {
			continue
		}
		if status, exists := covered[resourceSources[row.ResourceHandle]]; exists {
			if status != "defer" {
				return result, fmt.Errorf("Abee TODO unread resource source is not deferred")
			}
		} else {
			for _, status := range covered {
				if status != "defer" {
					return result, fmt.Errorf("Abee TODO unread context resource did not defer current sources")
				}
			}
		}
	}
	seen := map[string]bool{}
	count := map[string]int{}
	sourceByHandle := make(map[string]AbeeTodoEvidenceSource, len(evidence.Sources))
	for _, source := range evidence.Sources {
		sourceByHandle[source.Handle] = source
	}
	for i := range result.Candidates {
		candidate := &result.Candidates[i]
		if candidate.CandidateHandle == "" || seen[candidate.CandidateHandle] || evidence.parts[candidate.SourceHandle] == nil || (candidate.Decision != "create" && candidate.Decision != "defer") || strings.TrimSpace(candidate.Action) == "" || strings.TrimSpace(candidate.EvidenceQuote) == "" || len([]rune(candidate.Action)) > 250 {
			return result, fmt.Errorf("Abee TODO extraction has invalid candidate")
		}
		if candidate.Decision == "create" && sourceByHandle[candidate.SourceHandle].UpperMessageID != "" {
			return result, fmt.Errorf("Abee TODO cannot create from forwarded child")
		}
		seen[candidate.CandidateHandle] = true
		if err := validateAbeeTodoContextIndependence(evidence, candidate.SourceHandle, candidate.ContextIndependenceQuote, candidate.Decision); err != nil {
			return result, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "EXTRACT_SOURCE_CONTRACT_INVALID", Message: err.Error()}
		}
		if err := validateAbeeTodoExecution(candidate.Execution, candidate.Decision, evidence.parts[candidate.SourceHandle]); err != nil {
			return result, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "EXTRACT_SOURCE_CONTRACT_INVALID", Message: err.Error()}
		}
		if err := validateAbeeTodoDeadlineResource(evidence, *candidate); err != nil {
			return result, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "EXTRACT_SOURCE_CONTRACT_INVALID", Message: err.Error()}
		}
		if candidate.DeadlineResource != nil && (result.SchemaVersion != "2" || !abeeTodoResourceHasStatus(result.ResourceCoverage, candidate.DeadlineResource.ResourceHandle, "read")) {
			return result, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "EXTRACT_SOURCE_CONTRACT_INVALID", Message: "image deadline requires a read image and structured deadline contract"}
		}
		deadlineParts, deadlineQuote := abeeTodoDeadlineEvidence(evidence, *candidate)
		if err := validateAbeeTodoDeadlineParameters(candidate.Deadline, candidate.DueText, candidate.Decision, deadlineParts, result.SchemaVersion == "2"); err != nil {
			return result, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "EXTRACT_SOURCE_CONTRACT_INVALID", Message: err.Error()}
		}
		if candidate.Deadline != nil && !abeeTodoDeadlineScopeMatchesQuote(candidate.Deadline.Quote, deadlineQuote) {
			return result, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "EXTRACT_SOURCE_CONTRACT_INVALID", Message: "deadline quote must witness the current action"}
		}
		for _, field := range []struct{ name, text string }{
			{"evidence_quote", candidate.EvidenceQuote}, {"due_text", candidate.DueText},
			{"object_reference", candidate.ObjectReference}, {"condition_text", candidate.ConditionText}, {"dependency_quote", candidate.DependencyQuote}, {"deadline_scope_quote", candidate.DeadlineScopeQuote},
		} {
			phrase := field.text
			if phrase == "" {
				continue
			}
			grounded := false
			parts := evidence.parts[candidate.SourceHandle]
			if field.name == "due_text" {
				parts = deadlineParts
			}
			for _, part := range parts {
				if strings.Contains(part, phrase) {
					grounded = true
					break
				}
			}
			if !grounded {
				return result, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "EXTRACT_SOURCE_CONTRACT_INVALID", Message: "Abee TODO extraction " + field.name + " is absent from source"}
			}
		}
		if candidate.DeadlineScopeQuote != "" && (!abeeTodoDeadlineScopeMatchesQuote(candidate.DeadlineScopeQuote, candidate.EvidenceQuote) || (candidate.DueText != "" && !strings.Contains(candidate.DeadlineScopeQuote, candidate.DueText))) {
			return result, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "EXTRACT_SOURCE_CONTRACT_INVALID", Message: "deadline scope must be nested with its witnessed action quote and contain its full deadline"}
		}

		switch candidate.AssigneeKind {
		case "absent":
			if candidate.AssigneeRef != "" || len(candidate.AssigneeRefs) != 0 {
				return result, fmt.Errorf("Abee TODO extraction has inconsistent assignee")
			}
		case "mention":
			owners, err := abeeTodoCandidateOwners(evidence, *candidate)
			if err != nil {
				keys, _ := json.Marshal(abeeTodoSourceMentionKeys(evidence, candidate.SourceHandle))
				return result, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "EXTRACT_SOURCE_CONTRACT_INVALID", Message: fmt.Sprintf("%v; use source-local allowed_mention_keys=%s; source_author is only allowed in assignee_refs for an explicitly shared action with another distinct owner, never an account ID or display name", err, keys)}
			}
			candidate.AssigneeOpenID = owners[0]
			if len(candidate.AssigneeRefs) > 0 {
				candidate.AssigneeOpenIDs = owners
			}
		case "unresolved":
			// A non-executable ambiguity needs no invented identity reference.
			// The original source and quote retain the unresolved instruction.
			if candidate.Decision != "defer" {
				return result, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "EXTRACT_SOURCE_CONTRACT_INVALID", Message: "Abee TODO extraction has unresolved assignee"}
			}
		default:
			return result, fmt.Errorf("Abee TODO extraction has invalid assignee kind")
		}
		candidate.SourceSenderOpenID = sourceByHandle[candidate.SourceHandle].SenderOpenID
		if err := validateAbeeTodoBotDefaultOwner(evidence, *candidate); err != nil {
			return result, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "EXTRACT_SOURCE_CONTRACT_INVALID", Message: err.Error()}
		}
		if err := validateAbeeTodoSupplements(evidence, *candidate); err != nil {
			return result, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "EXTRACT_SOURCE_CONTRACT_INVALID", Message: err.Error()}
		}
		if candidate.DeadlineSource != nil && result.SchemaVersion != "2" {
			return result, fmt.Errorf("deadline correction requires the structured deadline contract")
		}
		if err := validateAbeeTodoDeadlineSource(evidence, *candidate); err != nil {
			return result, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "EXTRACT_SOURCE_CONTRACT_INVALID", Message: err.Error()}
		}
		count[candidate.SourceHandle]++
	}
	for id, status := range covered {
		if (status == "candidate") != (count[id] > 0) || (status == "none" && count[id] > 0) {
			return result, fmt.Errorf("Abee TODO extraction candidate coverage mismatch")
		}
	}
	if err := validateAbeeTodoTaskUpdates(evidence, result.TaskUpdates); err != nil {
		return result, err
	}
	return result, nil
}

func validateAbeeTodoResourceCoverage(evidence AbeeTodoEvidence, rows []AbeeTodoResourceCoverage, valid ...string) error {
	if len(rows) != len(evidence.Resources) || (len(evidence.Resources) > 0 && rows == nil) {
		return fmt.Errorf("resource coverage size differs from evidence")
	}
	expected := make(map[string]bool, len(evidence.Resources))
	for _, resource := range evidence.Resources {
		expected[resource.Handle] = true
	}
	seen := map[string]bool{}
	for _, row := range rows {
		allowed := false
		for _, status := range valid {
			allowed = allowed || row.Status == status
		}
		if !expected[row.ResourceHandle] || seen[row.ResourceHandle] || !allowed {
			return fmt.Errorf("invalid resource coverage")
		}
		seen[row.ResourceHandle] = true
	}
	return nil
}

// The evidence quote also identifies an existing proposal on retries. A more
// precise time scope can be a subspan without changing that identity; both
// spans are grounded in the same source and require independent review.
func abeeTodoDeadlineScopeMatchesQuote(scope, quote string) bool {
	return scope != "" && quote != "" && (strings.Contains(scope, quote) || strings.Contains(quote, scope))
}
