package platformclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/local-gateway/internal/conversation/device"
	"gateai_aicp/apps/local-gateway/internal/conversation/provider"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
	"gateai_aicp/apps/local-gateway/internal/conversation/supervisor"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/gorilla/websocket"
)

type workspaceExecutor struct {
	durable  *store.Store
	requests chan supervisor.ExecutionRequest
}

func (e workspaceExecutor) Execute(ctx context.Context, req supervisor.ExecutionRequest) (supervisor.ExecutionResult, error) {
	result, err := e.durable.AcceptDispatch(ctx, req.Dispatch)
	if err == nil {
		e.requests <- req
	}
	return supervisor.ExecutionResult{State: result.State, Duplicate: result.Duplicate}, err
}
func (workspaceExecutor) Stop(context.Context, string, string) error { return nil }
func (workspaceExecutor) AvailableSlots() int                        { return 20 }

func TestClientDefaultWorkspace(t *testing.T) {
	for _, mode := range []string{"home", "working-dir", "recent-binding", "image", "skill-package", "cursor-skill-package", "cursor-auto", "cursor-full", "claude-ask"} {
		t.Run(mode, func(t *testing.T) { testClientDefaultWorkspace(t, mode) })
	}
}

func testClientDefaultWorkspace(t *testing.T, mode string) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	expected, _ := filepath.EvalSymlinks(home)
	workingDir := ""
	if mode != "home" {
		workingDir = t.TempDir()
		expected, _ = filepath.EvalSymlinks(workingDir)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if mode == "recent-binding" {
		binding, err := db.BindWorkspace(ctx, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		expected = binding.RealPath
		_, err = db.AcceptDispatch(ctx, store.DispatchRecord{RunID: "previous", ConversationID: "conversation", Provider: "codex", WorkspaceRef: &binding.WorkspaceRef, PayloadSHA256: []byte("previous"), ExecutionBootID: "previous-boot", DispatchVersion: 1})
		if err != nil {
			t.Fatal(err)
		}
	}
	requests := make(chan supervisor.ExecutionRequest, 4)
	imageRef := protocol.ImageRef{ID: strings.Repeat("a", 64), GatewayID: "gateway", Name: "paste.png", MIMEType: "image/png", SizeBytes: 10}
	imagePath := filepath.Join(home, "temporary-image")
	done := make(chan error, 1)
	upgrader := websocket.Upgrader{Subprotocols: []string{subprotocol}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()
		conn.SetReadDeadline(time.Now().Add(4 * time.Second))
		var hello protocol.Envelope
		if err = conn.ReadJSON(&hello); err != nil {
			done <- err
			return
		}
		conn.WriteJSON(serverEnvelope(hello, "connection", protocol.TypeHelloAck, "", "", protocol.HelloAckPayload{HeartbeatIntervalMS: 5000, ConnectionTimeoutMS: 60000}))
		var capability protocol.Envelope
		if err = conn.ReadJSON(&capability); err != nil {
			done <- err
			return
		}
		for _, id := range []string{"run-1", "run-1", "run-2"} {
			payload := protocol.RunDispatchPayload{DispatchVersion: 1, Provider: "codex", Prompt: "hello", UserID: "user"}
			if mode == "cursor-skill-package" {
				payload.Provider = "cursor"
				payload.PermissionMode = "ask"
			}
			if mode == "cursor-auto" || mode == "cursor-full" {
				payload.Provider = "cursor"
				payload.PermissionMode = strings.TrimPrefix(mode, "cursor-")
			}
			if mode == "claude-ask" {
				payload.Provider = "claude"
				payload.PermissionMode = "ask"
			}
			if mode == "image" {
				payload.FileRefs = []protocol.FileRef{{Image: &imageRef}}
			}
			if mode == "skill-package" || mode == "cursor-skill-package" {
				payload.SkillRefs = []protocol.SkillRef{{SkillID: "skill", Version: "2", Digest: strings.Repeat("a", 64), Source: "platform", PackageObjectID: "object"}}
			}
			conn.WriteJSON(serverEnvelope(hello, "connection", protocol.TypeRunDispatch, "conversation", id, payload))
			var response protocol.Envelope
			if err = conn.ReadJSON(&response); err != nil {
				done <- err
				return
			}
			if mode == "skill-package" || mode == "cursor-skill-package" {
				if response.Type != protocol.TypeSkillResolve {
					done <- fmt.Errorf("expected package authorization, got %s", response.Type)
					return
				}
				var selection protocol.SkillResolvePayload
				json.Unmarshal(response.Payload, &selection)
				if selection.PackageObjectID != "object" {
					done <- fmt.Errorf("missing pinned object")
					return
				}
				reply := serverEnvelope(hello, "connection", protocol.TypeSkillResolveResult, "conversation", id, protocol.SkillResolveResultPayload{SkillID: selection.SkillID, Version: selection.Version, Digest: selection.Digest, PackageObjectID: selection.PackageObjectID, DownloadURL: "https://storage/package.zip"})
				reply.RequestID = response.RequestID
				conn.WriteJSON(reply)
				if err = conn.ReadJSON(&response); err != nil {
					done <- err
					return
				}
			}
			if response.Type != protocol.TypeRunAccepted {
				done <- fmt.Errorf("expected accepted, got %s: %s", response.Type, response.Payload)
				return
			}
		}
		if mode == "claude-ask" {
			for _, permission := range []string{"auto", "full"} {
				conn.WriteJSON(serverEnvelope(hello, "connection", protocol.TypeRunDispatch, "conversation", "bad-"+permission, protocol.RunDispatchPayload{DispatchVersion: 1, Provider: "claude", PermissionMode: permission}))
				var response protocol.Envelope
				if err = conn.ReadJSON(&response); err != nil {
					done <- err
					return
				}
				if response.Type != protocol.TypeRunRejected {
					done <- fmt.Errorf("Claude must reject permission %s: %s", permission, response.Type)
					return
				}
			}
		}
		if mode == "image" {
			for _, user := range []string{"other", "user"} {
				missing := imageRef
				missing.ID = strings.Repeat("b", 64)
				conn.WriteJSON(serverEnvelope(hello, "connection", protocol.TypeRunDispatch, "conversation", "bad-image-"+user, protocol.RunDispatchPayload{DispatchVersion: 1, Provider: "codex", UserID: user, FileRefs: []protocol.FileRef{{Image: &missing}}}))
				var response protocol.Envelope
				if err = conn.ReadJSON(&response); err != nil {
					done <- err
					return
				}
				if response.Type != protocol.TypeRunRejected {
					done <- fmt.Errorf("invalid image dispatched: %s", response.Type)
					return
				}
			}
		}
		conn.WriteJSON(serverEnvelope(hello, "connection", protocol.TypeRunDispatch, "conversation", "bad", protocol.RunDispatchPayload{DispatchVersion: 1, Provider: "codex", WorkspaceRef: "missing-explicit-ref"}))
		var response protocol.Envelope
		if err = conn.ReadJSON(&response); err != nil {
			done <- err
			return
		}
		var rejection protocol.RunRejectedPayload
		json.Unmarshal(response.Payload, &rejection)
		if response.Type != protocol.TypeRunRejected || rejection.Code != protocol.ErrWorkspaceUnavailable {
			done <- fmt.Errorf("explicit missing reference must fail: %+v", response)
			return
		}
		done <- nil
	}))
	defer server.Close()
	client, err := New(Config{Capabilities: []protocol.ProviderCapability{{Provider: "cursor", Available: true, PermissionModes: []string{"ask", "auto", "full"}}}, BackendURL: server.URL, WorkingDir: workingDir, Credentials: device.Credentials{GatewayID: "gateway", UserID: "user", DeviceToken: "token"}, InstallSkill: func(_ context.Context, name provider.Name, ref protocol.SkillRef, url string) (provider.SkillInput, error) {
		expected := provider.Codex
		if mode == "cursor-skill-package" {
			expected = provider.Cursor
		}
		if name != expected {
			return provider.SkillInput{}, fmt.Errorf("installer routed to %s instead of %s", name, expected)
		}
		if ref.PackageObjectID != "object" || url != "https://storage/package.zip" {
			return provider.SkillInput{}, fmt.Errorf("bad package binding")
		}
		return provider.SkillInput{Name: "demo", Path: "/isolated/SKILL.md"}, nil
	}, ResolveImage: func(ref protocol.ImageRef, user string) (string, error) {
		if ref != imageRef || user != "user" {
			return "", fmt.Errorf("image unavailable")
		}
		return imagePath, nil
	}}, db, workspaceExecutor{db, requests})
	if err != nil {
		t.Fatal(err)
	}
	stopped := make(chan struct{})
	go func() { defer close(stopped); client.Run(ctx) }()
	defer func() { cancel(); <-stopped }()
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	var ref string
	for i := 0; i < 3; i++ {
		select {
		case req := <-requests:
			if (mode == "cursor-auto" || mode == "cursor-full") && (req.Input.Provider != provider.Cursor || req.Input.PermissionMode != strings.TrimPrefix(mode, "cursor-")) {
				t.Fatalf("Cursor mode not forwarded: %+v", req.Input)
			}
			if mode == "claude-ask" && (req.Input.Provider != provider.Claude || req.Input.PermissionMode != "ask") {
				t.Fatalf("Claude approval mode not passed to executor: %+v", req.Input)
			}
			if (mode == "skill-package" || mode == "cursor-skill-package") && (len(req.Input.Skills) != 1 || req.Input.Skills[0].Path != "/isolated/SKILL.md") {
				t.Fatalf("skill not passed to adapter: %+v", req.Input.Skills)
			}
			if mode == "image" && (len(req.Input.ImagePaths) != 1 || req.Input.ImagePaths[0] != imagePath) {
				t.Fatalf("image not passed to executor: %+v", req.Input.ImagePaths)
			}
			if req.Input.Workspace != expected || req.Dispatch.WorkspaceRef == nil || *req.Dispatch.WorkspaceRef == "" {
				t.Fatalf("workspace not resolved: %+v", req)
			}
			if i == 0 {
				ref = *req.Dispatch.WorkspaceRef
			} else if *req.Dispatch.WorkspaceRef != ref {
				t.Fatal("default binding changed across retry/next run")
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}
