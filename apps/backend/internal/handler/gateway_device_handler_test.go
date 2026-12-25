/**
 * @file apps/backend/internal/handler/gateway_device_handler_test.go
 * @module backend/gateway-device-http
 * @description TDD 验证安装命令使用真实 CLI 名称和显式配置的 Backend Inner 根地址。
 * @owner Snow-Web3-BE
 */
package handler

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/gatewaydevice"
	"gateai_aicp/apps/backend/internal/localconversation"
	"gateai_aicp/apps/backend/internal/platformws"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/gorilla/websocket"
	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

type installTokenMemoryStore struct{}

func TestBindingCommandReadsHotUpdatedConfig(t *testing.T) {
	service, err := gatewaydevice.NewService("test-secret", installTokenMemoryStore{}, installDeviceRepository{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := &svc.ServiceContext{GatewayDevices: service}
	handler := PostLocalGatewayInstallTokenHandler(ctx)
	for _, host := range []string{"first.example.com", "updated.example.com"} {
		ctx.SetLiveConfig(&config.Config{Gateway: config.GatewayConf{
			ConversationBackendURL:     "https://" + host,
			AllowedOrigins:             []string{"https://web." + host},
			ConversationAllowedOrigins: []string{"https://conversation." + host},
			BindExecutable:             "/tools/" + host + "/gateway",
			BindConfigFile:             "/tools/" + host + "/gateway.yaml",
		}})
		req := httptest.NewRequest(http.MethodPost, "/api/execution/local-gateway/install-token", nil)
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
		rec := httptest.NewRecorder()
		handler(rec, req)
		var response struct {
			Data map[string]string `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d", rec.Code)
		}
		for _, expected := range []string{
			"'/tools/" + host + "/gateway' service bind",
			"--backend-url 'https://" + host + "'",
			" -f '/tools/" + host + "/gateway.yaml'",
		} {
			if !strings.Contains(response.Data["install_command"], expected) {
				t.Errorf("missing live configuration %s", expected)
			}
		}
		if strings.Contains(response.Data["install_command"], "--allowed-origins") || strings.Contains(response.Data["install_command"], "--conversation-allowed-origins") {
			t.Fatal("binding command must use installed origins")
		}
	}
}

func (installTokenMemoryStore) Put(context.Context, string, string, int) error { return nil }
func (installTokenMemoryStore) Consume(context.Context, string) (string, error) {
	return "", gatewaydevice.ErrInstallTokenUsed
}

type installDeviceRepository struct{}

type rebindTokenStore struct{ installTokenMemoryStore }

func (rebindTokenStore) Consume(context.Context, string) (string, error) { return "owner", nil }

type rebindDeviceRepository struct {
	installDeviceRepository
	proof string
}

func (r *rebindDeviceRepository) Bind(_ context.Context, _ string, input gatewaydevice.BindInput, _ []byte) (gatewaydevice.Device, error) {
	r.proof = input.PreviousDeviceToken
	return gatewaydevice.Device{}, gatewaydevice.ErrRebindProofInvalid
}
func TestBindHTTPForwardsProofAndReportsConflict(t *testing.T) {
	repo := &rebindDeviceRepository{}
	service, _ := gatewaydevice.NewService("test-secret", rebindTokenStore{}, repo)
	token, _ := service.IssueInstallToken(context.Background(), "owner")
	body, _ := json.Marshal(map[string]string{"install_token": token, "platform": "darwin", "arch": "arm64", "previous_device_token": "old-proof"})
	req := httptest.NewRequest(http.MethodPost, "/internal/v1/local-gateways/bind", strings.NewReader(string(body)))
	rec := httptest.NewRecorder()
	PostLocalGatewayBindHandler(&svc.ServiceContext{GatewayDevices: service})(rec, req)
	if repo.proof != "old-proof" || rec.Code != 409 || !strings.Contains(rec.Body.String(), "gateway_rebind_proof_invalid") {
		t.Fatalf("binding contract failed: %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "old-proof") {
		t.Fatal("proof leaked")
	}
}

func (installDeviceRepository) Bind(context.Context, string, gatewaydevice.BindInput, []byte) (gatewaydevice.Device, error) {
	return gatewaydevice.Device{}, nil
}
func (installDeviceRepository) Authenticate(context.Context, string) (gatewaydevice.Device, error) {
	return gatewaydevice.Device{}, nil
}
func (installDeviceRepository) Status(context.Context, string) (gatewaydevice.Status, error) {
	return gatewaydevice.Status{}, nil
}
func (installDeviceRepository) ListByUser(context.Context, string) ([]gatewaydevice.DeviceSummary, error) {
	return []gatewaydevice.DeviceSummary{}, nil
}
func (installDeviceRepository) Revoke(context.Context, string, string) (gatewaydevice.DeviceSummary, error) {
	return gatewaydevice.DeviceSummary{}, gatewaydevice.ErrDeviceNotFound
}

func TestInstallTokenCommandUsesGatewayBinaryAndConfiguredInnerBackendURL(t *testing.T) {
	service, err := gatewaydevice.NewService("test-secret", installTokenMemoryStore{}, installDeviceRepository{})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "http://backend.internal/api/execution/local-gateway/install-token", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-Host", "aicp.example.com")
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	rec := httptest.NewRecorder()

	PostLocalGatewayInstallTokenHandler(&svc.ServiceContext{
		Config:         config.Config{Gateway: config.GatewayConf{ConversationBackendURL: "http://127.0.0.1:9580/", ConversationAllowedOrigins: []string{"http://localhost:5173"}}},
		GatewayDevices: service,
	})(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var response struct {
		Data map[string]string `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Data["backend_url"] != "http://127.0.0.1:9580" {
		t.Fatal("structured binding environment missing")
	}
	command := response.Data["install_command"]
	if strings.Contains(command, "origins") {
		t.Fatal("binding should use installed origins, not command parameters")
	}
	if strings.Contains(command, " -f ") {
		t.Fatal("installed binding must not include a development config file")
	}
	if !strings.HasPrefix(command, "codriver-gateway service bind ") || !strings.Contains(command, "--backend-url 'http://127.0.0.1:9580'") {
		t.Fatalf("install_command=%q", command)
	}
}

func TestInstallTokenRejectsMissingConversationBackendURL(t *testing.T) {
	service, err := gatewaydevice.NewService("test-secret", installTokenMemoryStore{}, installDeviceRepository{})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "http://outer.example.com/api/execution/local-gateway/install-token", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	rec := httptest.NewRecorder()

	PostLocalGatewayInstallTokenHandler(&svc.ServiceContext{GatewayDevices: service})(rec, req)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "gateway_backend_url_unconfigured") {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestInstallTokenUsesConfiguredBindingExecutable(t *testing.T) {
	service, _ := gatewaydevice.NewService("test-secret", installTokenMemoryStore{}, installDeviceRepository{})
	for _, executable := range []string{"/tmp/codriver-gateway-local", "/tmp/my gateway's binary"} {
		var cfg config.Config
		// Decode the public configuration so this test also catches ignored fields.
		raw, _ := json.Marshal(map[string]any{"Gateway": map[string]any{"BindExecutable": executable, "ConversationBackendURL": "http://127.0.0.1:9580", "ConversationAllowedOrigins": []string{"http://localhost:5173"}}})
		if err := json.Unmarshal(raw, &cfg); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/execution/local-gateway/install-token", nil)
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
		rec := httptest.NewRecorder()
		PostLocalGatewayInstallTokenHandler(&svc.ServiceContext{Config: cfg, GatewayDevices: service})(rec, req)
		var response struct {
			Data map[string]string `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(response.Data["install_command"], shellQuote(executable)+" service bind ") {
			t.Fatal("configured binding executable was not used or safely quoted")
		}
	}
}

func TestInstallTokenUsesConfiguredBindingFile(t *testing.T) {
	service, _ := gatewaydevice.NewService("test-secret", installTokenMemoryStore{}, installDeviceRepository{})
	for _, path := range []string{"apps/local-gateway/etc/gateway-local.yaml", "/tmp/dev team's/gateway.yaml"} {
		var cfg config.Config
		raw, _ := json.Marshal(map[string]any{"Gateway": map[string]any{
			"BindExecutable":         "/tmp/codriver-gateway-local",
			"BindConfigFile":         path,
			"ConversationBackendURL": "http://127.0.0.1:9580",
		}})
		if err := json.Unmarshal(raw, &cfg); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/execution/local-gateway/install-token", nil)
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
		rec := httptest.NewRecorder()
		PostLocalGatewayInstallTokenHandler(&svc.ServiceContext{Config: cfg, GatewayDevices: service})(rec, req)
		var response struct {
			Data map[string]string `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		command := response.Data["install_command"]
		if rec.Code != http.StatusOK || !strings.HasSuffix(command, " -f "+shellQuote(path)) {
			t.Fatal("binding command must append the safely quoted config file")
		}
		if strings.Contains(command, "origins") {
			t.Fatal("binding must keep origins in file")
		}
	}
}

func TestLocalBindingCommandUsesInstalledGateway(t *testing.T) {
	t.Setenv("INNER_PORT", "9580")
	var cfg struct{ Gateway config.GatewayConf }
	if err := conf.Load("../../etc/aicp-local.yaml", &cfg, conf.UseEnv()); err != nil {
		t.Fatal(err)
	}
	service, _ := gatewaydevice.NewService("test-secret", installTokenMemoryStore{}, installDeviceRepository{})
	req := httptest.NewRequest(http.MethodPost, "/api/execution/local-gateway/install-token", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	rec := httptest.NewRecorder()
	PostLocalGatewayInstallTokenHandler(&svc.ServiceContext{Config: config.Config{Gateway: cfg.Gateway}, GatewayDevices: service})(rec, req)
	var response struct {
		Data map[string]string `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	want := "codriver-gateway service bind --backend-url 'http://127.0.0.1:9580' --bind-token " + shellQuote(response.Data["install_token"])
	if rec.Code != http.StatusOK || response.Data["install_token"] == "" || response.Data["install_command"] != want {
		t.Fatal("local onboarding must use the installed Gateway and its existing configuration, not a temporary development binary")
	}
}

type statefulTokenStore struct {
	mu     sync.Mutex
	values map[string]string
}

func (s *statefulTokenStore) Put(_ context.Context, jti, userID string, _ int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.values == nil {
		s.values = map[string]string{}
	}
	s.values[jti] = userID
	return nil
}

func (s *statefulTokenStore) Consume(_ context.Context, jti string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	userID, ok := s.values[jti]
	if !ok {
		return "", gatewaydevice.ErrInstallTokenUsed
	}
	delete(s.values, jti)
	return userID, nil
}

type statefulDeviceRecord struct {
	device    gatewaydevice.Device
	tokenHash [32]byte
	boundAt   time.Time
	revokedAt *time.Time
}

type statefulDeviceRepo struct {
	mu      sync.Mutex
	seq     int
	records map[string]*statefulDeviceRecord
}

func (r *statefulDeviceRepo) Bind(_ context.Context, userID string, input gatewaydevice.BindInput, tokenHash []byte) (gatewaydevice.Device, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.records == nil {
		r.records = map[string]*statefulDeviceRecord{}
	}
	now := time.Now().UTC()
	for _, rec := range r.records {
		if rec.device.UserID == userID && rec.revokedAt == nil {
			rec.revokedAt = &now
			rec.device.Revoked = true
		}
	}
	r.seq++
	id := "gw-" + input.Platform + "-" + string(rune('0'+r.seq))
	var hash [32]byte
	copy(hash[:], tokenHash)
	name := input.DeviceName
	if name == "" {
		name = "My Device"
	}
	rec := &statefulDeviceRecord{
		device:  gatewaydevice.Device{ID: id, UserID: userID, DeviceName: name, Platform: input.Platform, Arch: input.Arch},
		tokenHash: hash,
		boundAt: now,
	}
	r.records[id] = rec
	return rec.device, nil
}

func (r *statefulDeviceRepo) Authenticate(_ context.Context, token string) (gatewaydevice.Device, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	sum := sha256.Sum256([]byte(token))
	for _, rec := range r.records {
		if rec.tokenHash == sum && rec.revokedAt == nil {
			return rec.device, nil
		}
	}
	return gatewaydevice.Device{}, errors.New("invalid gateway device token")
}

func (r *statefulDeviceRepo) Status(_ context.Context, userID string) (gatewaydevice.Status, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, rec := range r.records {
		if rec.device.UserID == userID && rec.revokedAt == nil {
			return gatewaydevice.Status{GatewayID: rec.device.ID, Online: true, SupportsConversationWSV1: true}, nil
		}
	}
	return gatewaydevice.Status{}, nil
}

func (r *statefulDeviceRepo) ListByUser(_ context.Context, userID string) ([]gatewaydevice.DeviceSummary, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	items := []gatewaydevice.DeviceSummary{}
	for _, rec := range r.records {
		if rec.device.UserID != userID {
			continue
		}
		items = append(items, gatewaydevice.DeviceSummary{
			GatewayID:  rec.device.ID,
			DeviceName: rec.device.DeviceName,
			Platform:   rec.device.Platform,
			Arch:       rec.device.Arch,
			Online:     rec.revokedAt == nil,
			Revoked:    rec.revokedAt != nil,
			BoundAt:    rec.boundAt,
			RevokedAt:  rec.revokedAt,
		})
	}
	return items, nil
}

func (r *statefulDeviceRepo) Revoke(_ context.Context, userID, deviceID string) (gatewaydevice.DeviceSummary, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.records[deviceID]
	if !ok {
		return gatewaydevice.DeviceSummary{}, gatewaydevice.ErrDeviceNotFound
	}
	if rec.device.UserID != userID {
		return gatewaydevice.DeviceSummary{}, gatewaydevice.ErrDeviceForbidden
	}
	now := time.Now().UTC()
	if rec.revokedAt == nil {
		rec.revokedAt = &now
		rec.device.Revoked = true
	}
	return gatewaydevice.DeviceSummary{
		GatewayID:  rec.device.ID,
		DeviceName: rec.device.DeviceName,
		Platform:   rec.device.Platform,
		Arch:       rec.device.Arch,
		Online:     false,
		Revoked:    true,
		BoundAt:    rec.boundAt,
		RevokedAt:  rec.revokedAt,
	}, nil
}

type testWSBackend struct {
	service *gatewaydevice.Service
}

func (b *testWSBackend) Authenticate(ctx context.Context, token string) (gatewaydevice.Device, error) {
	return b.service.Authenticate(ctx, token)
}
func (b *testWSBackend) Hello(context.Context, gatewaydevice.Device, string, string, protocol.HelloPayload) ([]protocol.RunReconcile, error) {
	return []protocol.RunReconcile{}, nil
}
func (b *testWSBackend) Heartbeat(context.Context, string, string, string, protocol.HeartbeatPayload) error {
	return nil
}
func (b *testWSBackend) Capability(context.Context, string, protocol.CapabilityReportPayload) error {
	return nil
}
func (b *testWSBackend) Accepted(context.Context, string, string, string, protocol.RunAcceptedPayload) error {
	return nil
}
func (b *testWSBackend) Rejected(context.Context, string, string, string, protocol.RunRejectedPayload) error {
	return nil
}
func (b *testWSBackend) Events(context.Context, string, string, []protocol.RunEvent) (localconversation.EventBatchACK, error) {
	return localconversation.EventBatchACK{}, nil
}
func (b *testWSBackend) ResolveSkill(context.Context, string, string, protocol.SkillResolvePayload) (protocol.SkillResolveResultPayload, error) {
	return protocol.SkillResolveResultPayload{}, nil
}
func (b *testWSBackend) ClaimDispatches(context.Context, string, int) ([]platformws.Dispatch, error) {
	return []platformws.Dispatch{}, nil
}

func TestCrossPlatformBindReplayListRevokeAndDisconnectFlow(t *testing.T) {
	tokens := &statefulTokenStore{}
	repo := &statefulDeviceRepo{}
	service, err := gatewaydevice.NewService("secret-at-least-32-bytes-for-tests", tokens, repo)
	if err != nil {
		t.Fatal(err)
	}
	hub := platformws.NewHub(&testWSBackend{service: service})
	service.SetRevokeNotifier(hub)
	svcCtx := &svc.ServiceContext{
		GatewayDevices:     service,
		PlatformGatewayHub: hub,
	}

	wsServer := httptest.NewServer(LocalGatewayPlatformWSHandler(svcCtx))
	defer wsServer.Close()

	// 1. Invalid platforms and architectures must return 400 and never echo install_token.
	badToken, err := service.IssueInstallToken(context.Background(), "user-linux")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		platform string
		arch     string
	}{
		{"", "amd64"},
		{"freebsd", "amd64"},
		{"LINUX", "amd64"},
		{"../linux", "amd64"},
		{"linux", "386"},
	} {
		payload, _ := json.Marshal(map[string]string{
			"install_token": badToken,
			"device_name":   "Invalid Box",
			"platform":      tc.platform,
			"arch":          tc.arch,
		})
		req := httptest.NewRequest(http.MethodPost, "/internal/v1/local-gateways/bind", strings.NewReader(string(payload)))
		rec := httptest.NewRecorder()
		PostLocalGatewayBindHandler(svcCtx)(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("platform=%q arch=%q expected 400, got %d body=%s", tc.platform, tc.arch, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), badToken) {
			t.Fatalf("install_token leaked in 400 response")
		}
	}

	// 2. Linux and Windows binding succeed with 201 + no-store; replaying the same token returns 401.
	type boundInfo struct {
		gatewayID   string
		deviceToken string
	}
	boundByUser := map[string]boundInfo{}
	for _, tc := range []struct {
		userID   string
		platform string
		arch     string
		name     string
	}{
		{"user-linux", "linux", "amd64", "Ubuntu Workstation"},
		{"user-windows", "windows", "amd64", "Windows Desktop"},
	} {
		installToken, err := service.IssueInstallToken(context.Background(), tc.userID)
		if err != nil {
			t.Fatal(err)
		}
		payload, _ := json.Marshal(map[string]string{
			"install_token": installToken,
			"device_name":   tc.name,
			"platform":      tc.platform,
			"arch":          tc.arch,
		})
		req := httptest.NewRequest(http.MethodPost, "/internal/v1/local-gateways/bind", strings.NewReader(string(payload)))
		rec := httptest.NewRecorder()
		PostLocalGatewayBindHandler(svcCtx)(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("bind %s failed: status=%d body=%s", tc.platform, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("bind response must set Cache-Control: no-store")
		}
		var resp struct {
			Data gatewaydevice.BindResult `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Data.GatewayID == "" || resp.Data.DeviceToken == "" || resp.Data.UserID != tc.userID {
			t.Fatalf("unexpected bind data: %+v", resp.Data)
		}
		boundByUser[tc.userID] = boundInfo{gatewayID: resp.Data.GatewayID, deviceToken: resp.Data.DeviceToken}

		// Replay same install_token -> 401, no token leak.
		replayReq := httptest.NewRequest(http.MethodPost, "/internal/v1/local-gateways/bind", strings.NewReader(string(payload)))
		replayRec := httptest.NewRecorder()
		PostLocalGatewayBindHandler(svcCtx)(replayRec, replayReq)
		if replayRec.Code != http.StatusUnauthorized {
			t.Fatalf("replay expected 401, got %d body=%s", replayRec.Code, replayRec.Body.String())
		}
		if strings.Contains(replayRec.Body.String(), installToken) {
			t.Fatalf("install_token leaked in replay error")
		}
	}

	// 3. List devices requires authenticated user and returns redacted summaries without device_token.
	unauthList := httptest.NewRequest(http.MethodGet, "/api/execution/local-gateway/devices", nil)
	unauthRec := httptest.NewRecorder()
	ListLocalGatewayDevicesHandler(svcCtx)(unauthRec, unauthList)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated list expected 401, got %d", unauthRec.Code)
	}

	linuxBound := boundByUser["user-linux"]
	listReq := httptest.NewRequest(http.MethodGet, "/api/execution/local-gateway/devices", nil)
	listReq = listReq.WithContext(context.WithValue(listReq.Context(), ctxkey.UserIDKey, "user-linux"))
	listRec := httptest.NewRecorder()
	ListLocalGatewayDevicesHandler(svcCtx)(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list devices failed: %d %s", listRec.Code, listRec.Body.String())
	}
	if strings.Contains(listRec.Body.String(), linuxBound.deviceToken) {
		t.Fatalf("device_token leaked in device list response")
	}
	if !strings.Contains(listRec.Body.String(), `"platform":"linux"`) || !strings.Contains(listRec.Body.String(), linuxBound.gatewayID) {
		t.Fatalf("unexpected device list body: %s", listRec.Body.String())
	}

	// 4. Establish active WS connection for linux device.
	dialer := websocket.Dialer{Subprotocols: []string{platformws.Subprotocol}}
	wsConn, _, err := dialer.Dial("ws"+strings.TrimPrefix(wsServer.URL, "http"), http.Header{"Authorization": []string{"Bearer " + linuxBound.deviceToken}})
	if err != nil {
		t.Fatalf("linux device ws dial failed: %v", err)
	}
	defer wsConn.Close()
	helloPayload, _ := json.Marshal(protocol.HelloPayload{
		ProtocolVersions: []int{1},
		Capabilities:     []string{"conversation_ws_v1"},
		Platform:         "linux",
		Arch:             "amd64",
		MaxSlots:         1,
		AvailableSlots:   1,
	})
	if err := wsConn.WriteJSON(protocol.Envelope{
		Version: 1, Type: protocol.TypeHello, RequestID: "hello-1", GatewayID: linuxBound.gatewayID, BootID: "boot-1",
		SentAt: protocol.RFC3339Time{Time: time.Now().UTC()}, Payload: helloPayload,
	}); err != nil {
		t.Fatal(err)
	}
	var helloAck protocol.Envelope
	if err := wsConn.ReadJSON(&helloAck); err != nil || helloAck.Type != protocol.TypeHelloAck {
		t.Fatalf("expected hello ack, got %+v err=%v", helloAck, err)
	}

	// 5. Cross-user revoke must return 403 and keep device active.
	crossReq := httptest.NewRequest(http.MethodPost, "/api/execution/local-gateway/devices/"+linuxBound.gatewayID+"/revoke", nil)
	crossReq = pathvar.WithVars(crossReq, map[string]string{"device_id": linuxBound.gatewayID})
	crossReq = crossReq.WithContext(context.WithValue(crossReq.Context(), ctxkey.UserIDKey, "user-windows"))
	crossRec := httptest.NewRecorder()
	RevokeLocalGatewayDeviceHandler(svcCtx)(crossRec, crossReq)
	if crossRec.Code != http.StatusForbidden {
		t.Fatalf("cross-user revoke expected 403, got %d body=%s", crossRec.Code, crossRec.Body.String())
	}

	// 6. Owner revoke returns 200 and immediately disconnects active WS.
	revokeReq := httptest.NewRequest(http.MethodPost, "/api/execution/local-gateway/devices/"+linuxBound.gatewayID+"/revoke", nil)
	revokeReq = pathvar.WithVars(revokeReq, map[string]string{"device_id": linuxBound.gatewayID})
	revokeReq = revokeReq.WithContext(context.WithValue(revokeReq.Context(), ctxkey.UserIDKey, "user-linux"))
	revokeRec := httptest.NewRecorder()
	RevokeLocalGatewayDeviceHandler(svcCtx)(revokeRec, revokeReq)
	if revokeRec.Code != http.StatusOK || !strings.Contains(revokeRec.Body.String(), `"revoked":true`) {
		t.Fatalf("owner revoke failed: %d body=%s", revokeRec.Code, revokeRec.Body.String())
	}

	_ = wsConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, _, readErr := wsConn.ReadMessage()
	var closeErr *websocket.CloseError
	if !errors.As(readErr, &closeErr) || closeErr.Code != 4003 {
		t.Fatalf("expected active WS closed with 4003 after revoke, got %v", readErr)
	}

	// 7. Revoked device token must be rejected with 401 on WS reconnect and /internal/v1/* device APIs.
	_, wsResp, dialErr := dialer.Dial("ws"+strings.TrimPrefix(wsServer.URL, "http"), http.Header{"Authorization": []string{"Bearer " + linuxBound.deviceToken}})
	if dialErr == nil || wsResp == nil || wsResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on revoked WS reconnect, resp=%v err=%v", wsResp, dialErr)
	}
	nexusReq := httptest.NewRequest(http.MethodGet, "/internal/v1/local-gateways/nexus-config", nil)
	nexusReq.Header.Set("Authorization", "Bearer "+linuxBound.deviceToken)
	nexusRec := httptest.NewRecorder()
	GetLocalGatewayNexusConfigHandler(svcCtx)(nexusRec, nexusReq)
	if nexusRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on revoked /internal/v1/local-gateways/nexus-config, got %d", nexusRec.Code)
	}
}
