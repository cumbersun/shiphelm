/**
 * @file apps/local-gateway/internal/conversation/platformclient/client.go
 * @module local-gateway/conversation/platform-client
 * @description Gateway 主动连接 Backend 的单 Platform WebSocket，完成 hello、heartbeat、dispatch 和 WAL Outbox 累计 ACK。
 * @owner Snow-Web3-BE
 */
package platformclient

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gateai_aicp/apps/local-gateway/internal/conversation/device"
	"gateai_aicp/apps/local-gateway/internal/conversation/provider"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
	"gateai_aicp/apps/local-gateway/internal/conversation/supervisor"
	"gateai_aicp/apps/local-gateway/internal/lifecycle"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

const subprotocol = "codriver.gateway.v1"

type Executor interface {
	Execute(context.Context, supervisor.ExecutionRequest) (supervisor.ExecutionResult, error)
	Stop(context.Context, string, string) error
	AvailableSlots() int
}

type Config struct {
	ProviderSetup        bool
	AfterAuthenticated   func(context.Context)
	OnCredentialsRevoked func(context.Context)
	Logf                 func(string, ...any)
	ResolveImage       func(protocol.ImageRef, string) (string, error)
	InstallSkill       func(context.Context, provider.Name, protocol.SkillRef, string) (provider.SkillInput, error)
	WorkingDir         string
	BackendURL         string
	GatewayVersion     string
	Credentials        device.Credentials
	BootID             string
	Capabilities       []protocol.ProviderCapability
	ProbeCapabilities  func(context.Context, string) []protocol.ProviderCapability
}

type Client struct {
	config       Config
	refreshMu    sync.Mutex
	activeMu     sync.Mutex
	activeConn   *websocket.Conn
	store        *store.Store
	executor     Executor
	dialer       *websocket.Dialer
	writeMu      sync.Mutex
	pendingMu    sync.Mutex
	pendingSkill map[string]chan protocol.SkillResolveResultPayload
	connectionID string
	revoked      atomic.Bool
}

func New(config Config, durable *store.Store, executor Executor) (*Client, error) {
	if config.BackendURL == "" || config.Credentials.GatewayID == "" || config.Credentials.DeviceToken == "" || durable == nil || executor == nil {
		return nil, errors.New("platform websocket client is not configured")
	}
	if config.BootID == "" {
		config.BootID = uuid.NewString()
	}
	if config.Logf == nil {
		config.Logf = log.Printf
	}
	return &Client{config: config, store: durable, executor: executor, dialer: &websocket.Dialer{Subprotocols: []string{subprotocol}, HandshakeTimeout: 15 * time.Second}, pendingSkill: map[string]chan protocol.SkillResolveResultPayload{}}, nil
}

func (c *Client) Run(ctx context.Context) {
	backoff := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 15 * time.Second, 30 * time.Second}
	attempt := 0
	for ctx.Err() == nil && !c.revoked.Load() {
		startedAt := time.Now()
		c.config.Logf("[conversation-ws] connecting backend=%s gateway_id=%s boot_id=%s", diagnosticOrigin(c.config.BackendURL), c.config.Credentials.GatewayID, c.config.BootID)
		err := c.connect(ctx)
		if ctx.Err() != nil {
			lifecycle.Current.Connection(true, false)
			return
		}
		if isCredentialRevokedError(err) {
			c.revoked.Store(true)
			lifecycle.Current.Connection(false, false)
			c.config.Logf("[conversation-ws] disconnected reason=%s action=stop_reconnect", diagnosticError(err))
			if c.config.OnCredentialsRevoked != nil {
				revokeCtx, revokeCancel := context.WithTimeout(context.Background(), 10*time.Second)
				c.config.OnCredentialsRevoked(revokeCtx)
				revokeCancel()
			}
			return
		}
		lifecycle.Current.Connection(true, false)
		if err != nil {
			log.Printf("[conversation] platform connection ended: %s", diagnosticError(err))
		}
		if time.Since(startedAt) >= time.Minute {
			attempt = 0
		}
		delay := reconnectDelay(backoff[min(attempt, len(backoff)-1)])
		attempt++
		c.config.Logf("[conversation-ws] disconnected reason=%s retry_in=%s", diagnosticError(err), delay)
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func reconnectDelay(base time.Duration) time.Duration {
	return base + time.Duration(rand.Float64()*0.2*float64(base))
}

func (c *Client) connect(ctx context.Context) error {
	endpoint, err := websocketURL(c.config.BackendURL)
	if err != nil {
		return err
	}
	header := http.Header{"Authorization": []string{"Bearer " + c.config.Credentials.DeviceToken}}
	conn, response, err := c.dialer.DialContext(ctx, endpoint, header)
	if err != nil {
		if response != nil {
			if response.Body != nil {
				_ = response.Body.Close()
			}
			return &handshakeError{status: response.StatusCode, cause: err}
		}
		return err
	}
	defer conn.Close()
	conn.SetReadLimit(protocol.MaxFrameBytes)
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	active, err := c.store.ActiveRuns(ctx)
	if err != nil {
		return err
	}
	presence := make([]protocol.RunPresence, 0, len(active))
	for _, run := range active {
		presence = append(presence, run.RunPresence)
	}
	outbox, err := c.store.OutboxRanges(ctx)
	if err != nil {
		return err
	}
	orphans, err := c.store.PendingOrphans(ctx)
	if err != nil {
		return err
	}
	helloPayload := protocol.HelloPayload{GatewayVersion: c.config.GatewayVersion, ProtocolVersions: []int{1}, Capabilities: c.executionCapabilities(), Platform: runtime.GOOS, Arch: runtime.GOARCH, MaxSlots: c.executor.AvailableSlots() + len(active), AvailableSlots: c.executor.AvailableSlots(), ActiveRuns: presence, OrphanedRuns: orphans, Outbox: outbox}
	hello := c.gatewayEnvelope(protocol.TypeHello, uuid.NewString(), "", "", helloPayload)
	if err := c.write(conn, hello); err != nil {
		return err
	}
	var ack protocol.Envelope
	if err := conn.ReadJSON(&ack); err != nil || ack.Type != protocol.TypeHelloAck || ack.ConnectionID == "" {
		return errors.New("platform websocket did not acknowledge hello")
	}
	c.activeMu.Lock()
	c.connectionID = ack.ConnectionID
	c.activeMu.Unlock()
	c.config.Logf("[conversation-ws] connected connection_id=%s", ack.ConnectionID)
	lifecycle.Current.Connection(true, true)
	var helloAck protocol.HelloAckPayload
	if err := json.Unmarshal(ack.Payload, &helloAck); err != nil {
		return err
	}
	readTimeout := time.Duration(helloAck.ConnectionTimeoutMS) * time.Millisecond
	if readTimeout <= 0 {
		readTimeout = 60 * time.Second
	}
	_ = conn.SetReadDeadline(time.Now().Add(readTimeout))
	for _, reconcile := range helloAck.RunReconcile {
		if err := c.store.Ack(ctx, reconcile.RunID, reconcile.PersistedThroughSeq); err != nil && !errors.Is(err, store.ErrRunNotFound) {
			return err
		}
		for _, orphan := range orphans {
			if orphan.RunID == reconcile.RunID {
				if err := c.store.AckOrphan(ctx, orphan, reconcile.PlatformStatus); err != nil {
					return err
				}
			}
		}
	}
	c.refreshMu.Lock()
	c.activeMu.Lock()
	c.activeConn = conn
	capability := protocol.CapabilityReportPayload{Revision: time.Now().UnixNano(), ProbedAt: protocol.RFC3339Time{Time: time.Now().UTC()}, Providers: c.config.Capabilities}
	err = c.write(conn, c.gatewayEnvelope(protocol.TypeCapabilityReport, uuid.NewString(), "", "", capability))
	c.activeMu.Unlock()
	c.refreshMu.Unlock()
	defer func() {
		c.activeMu.Lock()
		if c.activeConn == conn {
			c.activeConn = nil
		}
		c.activeMu.Unlock()
	}()
	if err != nil {
		return err
	}
	connectionCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		<-connectionCtx.Done()
		_ = conn.Close()
	}()
	go c.heartbeatLoop(connectionCtx, conn, time.Duration(helloAck.HeartbeatIntervalMS)*time.Millisecond)
	if c.config.AfterAuthenticated != nil {
		go c.config.AfterAuthenticated(connectionCtx)
	}
	eventErrors := make(chan protocol.Envelope, 100)
	go c.outboxLoop(connectionCtx, conn, helloAck, eventErrors)
	for {
		var incoming protocol.Envelope
		if err := conn.ReadJSON(&incoming); err != nil {
			return err
		}
		_ = conn.SetReadDeadline(time.Now().Add(readTimeout))
		if incoming.ConnectionID != c.connectionID || incoming.GatewayID != c.config.Credentials.GatewayID || incoming.BootID != c.config.BootID {
			continue
		}
		if incoming.Type == protocol.TypeProtocolError {
			select {
			case eventErrors <- incoming:
			default:
			}
		}
		if err := c.handle(connectionCtx, conn, incoming); err != nil {
			return err
		}
	}
}

func websocketURL(base string) (string, error) {
	parsed, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil {
		return "", err
	}
	if parsed.Scheme == "https" {
		parsed.Scheme = "wss"
	} else {
		parsed.Scheme = "ws"
	}
	parsed.Path = "/internal/v1/local-gateways/ws"
	parsed.RawQuery = ""
	return parsed.String(), nil
}

func (c *Client) heartbeatLoop(ctx context.Context, conn *websocket.Conn, interval time.Duration) {
	if interval <= 0 {
		interval = 15 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			active, err := c.store.ActiveRuns(ctx)
			if err != nil {
				continue
			}
			presence := make([]protocol.RunPresence, 0, len(active))
			accepted := make([]string, 0, len(active))
			for _, run := range active {
				presence = append(presence, run.RunPresence)
				accepted = append(accepted, run.RunID)
			}
			if err := c.write(conn, c.gatewayEnvelope(protocol.TypeHeartbeat, uuid.NewString(), "", "", protocol.HeartbeatPayload{AvailableSlots: c.executor.AvailableSlots(), ActiveRuns: presence, AcceptedRunIDs: accepted, ProviderHealthRevision: 1})); err != nil {
				_ = conn.Close()
				return
			}
		}
	}
}

// Capability gating follows protocol fields, never user-generated text.
func requiresResultChunks(event protocol.RunEvent) bool {
	if event.Name == protocol.EventResultChunk {
		return true
	}
	if !protocol.TerminalEvent(event.Name) {
		return false
	}
	var terminal struct {
		FinalTextRef json.RawMessage `json:"final_text_ref"`
	}
	return json.Unmarshal(event.Data, &terminal) == nil && len(terminal.FinalTextRef) > 0 && string(terminal.FinalTextRef) != "null"
}

func (c *Client) outboxLoop(ctx context.Context, conn *websocket.Conn, helloAck protocol.HelloAckPayload, eventErrors <-chan protocol.Envelope) {
	chunksSupported := false
	for _, capability := range helloAck.Capabilities {
		if capability == protocol.CapabilityResultChunks {
			chunksSupported = true
		}
	}
	confirmed := map[string]int64{}
	for _, r := range helloAck.RunReconcile {
		confirmed[r.RunID] = r.PersistedThroughSeq
	}
	blocked := map[string]bool{}
	// The platform persists frames serially. Allow one batch in flight across
	// all Runs so slow persistence cannot queue duplicates ahead of heartbeats.
	var pendingRun, pendingRequest string
	retryAfter := map[string]time.Time{}
	var pendingThrough int64
	var pendingSince time.Time
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case rejected := <-eventErrors:
			if rejected.RunID == pendingRun && rejected.RequestID == pendingRequest && pendingRun != "" {
				retryAfter[pendingRun] = time.Now().Add(30 * time.Second)
				c.config.Logf("[conversation-ws] event_retry_deferred run_id=%s; original retained", pendingRun)
				pendingRun = ""
			}
		case <-ticker.C:
			if pendingRun != "" {
				run, err := c.store.Run(ctx, pendingRun)
				if err != nil || run.LastAckedSeq < pendingThrough {
					if time.Since(pendingSince) >= 60*time.Second {
						log.Printf("[conversation] event ACK timed out for run %s; reconnecting", pendingRun)
						_ = conn.Close()
						return
					}
					continue
				}
				confirmed[pendingRun] = run.LastAckedSeq
				pendingRun = ""
			}
			runs, err := c.store.RunsWithOutbox(ctx)
			if err != nil {
				continue
			}
			for _, run := range runs {
				if blocked[run.RunID] || time.Now().Before(retryAfter[run.RunID]) {
					continue
				}
				events, err := c.store.PendingOutbox(ctx, run.RunID, run.LastAckedSeq, protocol.MaxEventBatchCount)
				if err != nil || len(events) == 0 {
					continue
				}
				if protocol.ValidateRunEvents(events[:1]) != nil {
					if remoteThrough, known := confirmed[run.RunID]; chunksSupported && known && remoteThrough == run.LastAckedSeq && protocol.TerminalEvent(events[0].Name) {
						if err := c.store.RecoverOversizedTerminal(ctx, run.RunID, run.LastAckedSeq); err == nil {
							continue
						}
					}
					c.config.Logf("[conversation-ws] outbox_blocked run_id=%s reason=oversized_event_or_server_upgrade_required; original retained", run.RunID)
					blocked[run.RunID] = true
					continue
				}
				if !chunksSupported && requiresResultChunks(events[0]) {
					c.config.Logf("[conversation-ws] outbox_blocked run_id=%s reason=result_chunks_server_upgrade_required; original retained", run.RunID)
					blocked[run.RunID] = true
					continue
				}
				// Count alone does not bound a batch: three legal text chunks
				// can exceed the frozen 512 KiB wire limit. Keep an ordered prefix;
				// the remaining durable events are sent after cumulative ACK.
				batchBytes := len(`{"events":[]}`)
				for index, event := range events {
					if !chunksSupported && requiresResultChunks(event) {
						events = events[:index]
						break
					}
					encoded, _ := json.Marshal(event)
					nextBytes := batchBytes + len(encoded)
					if index > 0 {
						nextBytes++
					}
					if index > 0 && nextBytes > protocol.MaxEventBatchBytes {
						events = events[:index]
						break
					}
					batchBytes = nextBytes
				}
				pendingRequest = uuid.NewString()
				if err := c.write(conn, c.gatewayEnvelope(protocol.TypeRunEvents, pendingRequest, run.ConversationID, run.RunID, protocol.RunEventsPayload{Events: events})); err != nil {
					_ = conn.Close()
					return
				}
				pendingRun, pendingThrough = run.RunID, events[len(events)-1].Seq
				pendingSince = time.Now()
				break
			}
		}
	}
}

func (c *Client) handle(ctx context.Context, conn *websocket.Conn, incoming protocol.Envelope) error {
	switch incoming.Type {
	case protocol.TypeHelloAck, protocol.TypeHeartbeatAck:
		return nil
	case protocol.TypeRunEventsAck:
		var ack protocol.RunEventsAckPayload
		if err := json.Unmarshal(incoming.Payload, &ack); err != nil {
			return err
		}
		return c.store.Ack(ctx, incoming.RunID, ack.PersistedThroughSeq)
	case protocol.TypeRunDispatch:
		c.config.Logf("[conversation-ws] dispatch_received run_id=%s", incoming.RunID)
		go func() {
			if err := c.dispatch(ctx, conn, incoming); err != nil {
				c.config.Logf("[conversation-ws] dispatch_reply_failed run_id=%s reason=%s", incoming.RunID, diagnosticError(err))
			}
		}()
		return nil
	case protocol.TypeSkillResolveResult:
		var result protocol.SkillResolveResultPayload
		if err := json.Unmarshal(incoming.Payload, &result); err != nil {
			return err
		}
		c.pendingMu.Lock()
		waiter := c.pendingSkill[incoming.RequestID]
		c.pendingMu.Unlock()
		if waiter != nil {
			select {
			case waiter <- result:
			default:
			}
		}
		return nil
	case protocol.TypeRunStop:
		// Stop is a per-run operation, never a reason to tear down every run's
		// transport or block heartbeat/event acknowledgements.
		go func() {
			stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
			defer cancel()
			err := c.executor.Stop(stopCtx, incoming.RunID, "platform")
			c.config.Logf("[conversation-ws] stop run_id=%s result=%s", incoming.RunID, diagnosticError(err))
			if err != nil {
				_ = c.write(conn, c.gatewayEnvelope(protocol.TypeProtocolError, incoming.RequestID, incoming.ConversationID, incoming.RunID, protocol.ProtocolErrorPayload{Code: protocol.ErrInvalidRunTransition, Message: "停止请求未完成，请核对任务状态后重试", Retryable: true}))
			}
		}()
		return nil
	case protocol.TypeCapabilityRefresh:
		// CLI/model probes must not delay Stop, dispatch or event ACK processing.
		go func() {
			if _, err := c.refreshCapabilities(ctx, incoming.RequestID, ""); err != nil && ctx.Err() == nil {
				c.activeMu.Lock()
				defer c.activeMu.Unlock()
				if c.activeConn == conn {
					_ = c.write(conn, c.gatewayEnvelope(protocol.TypeProtocolError, incoming.RequestID, "", "", protocol.ProtocolErrorPayload{Code: protocol.ErrProviderUnavailable, Message: "capability refresh failed", Retryable: true}))
				}
			}
		}()
		return nil
	case protocol.TypeProtocolError:
		var detail protocol.ProtocolErrorPayload
		if err := json.Unmarshal(incoming.Payload, &detail); err != nil {
			return err
		}
		log.Printf("[conversation] platform rejected run %s: %s", incoming.RunID, detail.Code)
		return nil
	default:
		return fmt.Errorf("unsupported backend message %s", incoming.Type)
	}
}

func (c *Client) dispatch(ctx context.Context, conn *websocket.Conn, incoming protocol.Envelope) error {
	if c.revoked.Load() {
		return c.reject(conn, incoming, protocol.ErrProviderUnavailable, "gateway credentials revoked", false)
	}
	var payload protocol.RunDispatchPayload
	if err := json.Unmarshal(incoming.Payload, &payload); err != nil {
		return c.reject(conn, incoming, protocol.ErrInvalidDispatch, err.Error(), false)
	}
	mode, modeErr := protocol.NormalizePermissionMode(payload.PermissionMode)
	if modeErr != nil {
		return c.reject(conn, incoming, protocol.ErrInvalidDispatch, "invalid execution permission mode", false)
	}
	if payload.Provider == "cursor" && (len(payload.LocalSkillRefs) > 0 || len(payload.FileRefs) > 0) {
		return c.reject(conn, incoming, protocol.ErrInvalidDispatch, "Cursor 暂不支持图片和本地技能引用", false)
	}
	if payload.Provider == "claude" && (mode != "ask" || len(payload.SkillRefs) > 0 || len(payload.LocalSkillRefs) > 0 || len(payload.FileRefs) > 0) {
		return c.reject(conn, incoming, protocol.ErrInvalidDispatch, "Claude Code Beta 仅支持文本和请求批准", false)
	}
	if payload.PermissionMode != "" && payload.Provider != "codex" && payload.Provider != "cursor" && payload.Provider != "claude" {
		return c.reject(conn, incoming, protocol.ErrInvalidDispatch, "permission modes require Codex", false)
	}
	requiredCapability := ""
	if payload.Provider == "cursor" {
		if mode == "auto" {
			requiredCapability = protocol.CursorAutoReviewCapability
		}
		if mode == "full" {
			requiredCapability = protocol.CursorFullAccessCapability
		}
	} else if mode == "auto" {
		requiredCapability = protocol.AutoReviewCapability
	}
	if requiredCapability != "" {
		supported := false
		for _, capability := range c.executionCapabilities() {
			if capability == requiredCapability {
				supported = true
			}
		}
		if !supported {
			return c.reject(conn, incoming, protocol.ErrInvalidDispatch, "update the selected CLI and Gateway to use this permission mode", false)
		}
	}
	workspace, err := c.store.ResolveRunWorkspace(ctx, incoming.RunID, incoming.ConversationID, payload.WorkspaceRef, c.config.WorkingDir)
	if err != nil {
		return c.reject(conn, incoming, protocol.ErrWorkspaceUnavailable, "workspace unavailable", false)
	}
	if len(payload.SkillRefs) > 0 && (payload.UserID != c.config.Credentials.UserID || (payload.Provider != "codex" && payload.Provider != "cursor")) {
		return c.reject(conn, incoming, protocol.ErrSkillResolutionFailed, "Skill 不属于当前账号或执行工具不支持", false)
	}
	skills, err := c.ensureSkills(ctx, conn, incoming, provider.Name(payload.Provider), payload.SkillRefs)
	if err != nil {
		return c.reject(conn, incoming, protocol.ErrSkillResolutionFailed, err.Error(), false)
	}
	canonical, _ := json.Marshal(payload)
	imagePaths := []string{}
	for _, ref := range payload.FileRefs {
		if ref.Image == nil {
			continue
		}
		if c.config.ResolveImage == nil || payload.UserID != c.config.Credentials.UserID || len(imagePaths) >= protocol.MaxRequestImages {
			return c.reject(conn, incoming, protocol.ErrInvalidDispatch, "image attachments unavailable", false)
		}
		path, err := c.config.ResolveImage(*ref.Image, payload.UserID)
		if err != nil {
			return c.reject(conn, incoming, protocol.ErrInvalidDispatch, "temporary image unavailable; paste again", false)
		}
		imagePaths = append(imagePaths, path)
	}
	var workflow *protocol.WorkflowMCPConfig
	if payload.WorkflowArtifacts {
		workflow, err = c.workflowToolConfig(ctx, incoming.RunID)
		if err != nil {
			return c.reject(conn, incoming, protocol.ErrInvalidDispatch, "产物登记工具不可用："+err.Error(), true)
		}
		if workflow != nil {
			payload.Prompt += workflowToolInstruction
		}
	}
	digest := sha256.Sum256(canonical)
	result, err := c.executor.Execute(ctx, supervisor.ExecutionRequest{Dispatch: store.DispatchRecord{RunID: incoming.RunID, ConversationID: incoming.ConversationID, DispatchVersion: payload.DispatchVersion, PayloadSHA256: digest[:], ExecutionBootID: c.config.BootID, Provider: payload.Provider, ProviderSessionIDBefore: payload.ProviderSessionID, WorkspaceRef: &workspace.WorkspaceRef}, Input: provider.RunInput{Workflow: workflow, PermissionMode: payload.PermissionMode, Provider: provider.Name(payload.Provider), Workspace: workspace.RealPath, Model: stringValue(payload.Model), SessionID: stringValue(payload.ProviderSessionID), Prompt: payload.Prompt, ImagePaths: imagePaths, Skills: skills}})
	if err != nil {
		code := protocol.ErrProviderUnavailable
		if errors.Is(err, supervisor.ErrNoCapacity) {
			code = protocol.ErrNoCapacity
		} else if errors.Is(err, supervisor.ErrProviderSetupBusy) {
			code = protocol.ErrProviderSetupBusy
		} else if errors.Is(err, store.ErrDuplicateConflict) {
			code = protocol.ErrDuplicateConflict
		}
		return c.reject(conn, incoming, code, err.Error(), code == protocol.ErrNoCapacity || code == protocol.ErrProviderSetupBusy)
	}
	accepted := protocol.RunAcceptedPayload{DispatchVersion: payload.DispatchVersion, ExecutionBootID: c.config.BootID, AcceptedAt: protocol.RFC3339Time{Time: time.Now().UTC()}, CurrentState: result.State}
	if err := c.write(conn, c.gatewayEnvelope(protocol.TypeRunAccepted, incoming.RequestID, incoming.ConversationID, incoming.RunID, accepted)); err != nil {
		return err
	}
	c.config.Logf("[conversation-ws] dispatch_accepted run_id=%s", incoming.RunID)
	return nil
}

func (c *Client) ensureSkills(ctx context.Context, conn *websocket.Conn, incoming protocol.Envelope, name provider.Name, refs []protocol.SkillRef) ([]provider.SkillInput, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	installed := []provider.SkillInput{}
	for _, ref := range refs {
		if err := ref.ValidatePackage(); err != nil {
			return nil, errors.New("Skill 缺少完整包信息，请重新选择后发送")
		}
		if c.config.InstallSkill == nil {
			return nil, errors.New("Gateway 尚未启用 Skill 包安装，请更新 Gateway")
		}
		requestID := uuid.NewString()
		waiter := make(chan protocol.SkillResolveResultPayload, 1)
		c.pendingMu.Lock()
		c.pendingSkill[requestID] = waiter
		c.pendingMu.Unlock()
		if err := c.write(conn, c.gatewayEnvelope(protocol.TypeSkillResolve, requestID, incoming.ConversationID, incoming.RunID, protocol.SkillResolvePayload{SkillID: ref.SkillID, Version: ref.Version, Digest: ref.Digest, PackageObjectID: ref.PackageObjectID})); err != nil {
			c.deleteSkillWaiter(requestID)
			return nil, errors.New("Skill 授权请求发送失败")
		}
		select {
		case result := <-waiter:
			c.deleteSkillWaiter(requestID)
			if result.SkillID != ref.SkillID || result.Version != ref.Version || result.Digest != ref.Digest || result.PackageObjectID != ref.PackageObjectID {
				return nil, errors.New("skill resolve result identity mismatch")
			}
			if result.Error != "" {
				return nil, errors.New(result.Error)
			}
			skill, err := c.config.InstallSkill(ctx, name, ref, result.DownloadURL)
			if err != nil {
				return nil, err
			}
			installed = append(installed, skill)
		case <-ctx.Done():
			c.deleteSkillWaiter(requestID)
			return nil, ctx.Err()
		case <-time.After(15 * time.Second):
			c.deleteSkillWaiter(requestID)
			return nil, errors.New("skill resolve timed out")
		}
	}
	return installed, nil
}

func (c *Client) deleteSkillWaiter(requestID string) {
	c.pendingMu.Lock()
	delete(c.pendingSkill, requestID)
	c.pendingMu.Unlock()
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (c *Client) reject(conn *websocket.Conn, incoming protocol.Envelope, code protocol.ErrorCode, message string, retryable bool) error {
	c.config.Logf("[conversation-ws] dispatch_rejected run_id=%s code=%s", incoming.RunID, code)
	return c.write(conn, c.gatewayEnvelope(protocol.TypeRunRejected, incoming.RequestID, incoming.ConversationID, incoming.RunID, protocol.RunRejectedPayload{Code: code, Message: message, Retryable: retryable}))
}

func (c *Client) gatewayEnvelope(messageType protocol.MessageType, requestID, conversationID, runID string, payload any) protocol.Envelope {
	data, _ := json.Marshal(payload)
	return protocol.Envelope{Version: 1, Type: messageType, RequestID: requestID, GatewayID: c.config.Credentials.GatewayID, BootID: c.config.BootID, ConnectionID: c.connectionID, SentAt: protocol.RFC3339Time{Time: time.Now().UTC()}, ConversationID: conversationID, RunID: runID, Payload: data}
}

func (c *Client) write(conn *websocket.Conn, envelope protocol.Envelope) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return conn.WriteJSON(envelope)
}

func (c *Client) executionCapabilities() []string {
	caps := []string{"conversation_ws_v1", protocol.PermissionCapability}
	if c.config.ProviderSetup {
		caps = append(caps, protocol.ProviderSetupCapability)
	}
	for _, p := range c.config.Capabilities {
		if p.Provider == "cursor" && p.Available {
			for _, mode := range p.PermissionModes {
				if mode == "auto" {
					caps = append(caps, protocol.CursorAutoReviewCapability)
				}
				if mode == "full" {
					caps = append(caps, protocol.CursorFullAccessCapability)
				}
			}
		}
		if p.Provider == "codex" && p.Available && provider.SupportsAutoReview(p.Version) {
			caps = append(caps, protocol.AutoReviewCapability)
		}
	}
	return caps
}

// Online is true only after an authenticated hello has been acknowledged.
func (c *Client) Online() bool {
	c.activeMu.Lock()
	defer c.activeMu.Unlock()
	return c.activeConn != nil
}

// Revoked reports whether the server revoked this device's credentials and the
// client permanently stopped reconnecting.
func (c *Client) Revoked() bool {
	return c.revoked.Load()
}
