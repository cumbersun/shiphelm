package competitormonitor

import (
	"context"
	"strings"

	"github.com/zeromicro/go-zero/core/conf"
	"testing"
)

type fallbackTestDirectory struct {
	*fakeDirectory
	missingOwner bool
	lookupKey    string
}

func (d *fallbackTestDirectory) Resolve(ctx context.Context, m Monitor, key string) (Routing, error) {
	result, err := d.fakeDirectory.Resolve(ctx, m, key)
	if d.missingOwner {
		result.Owners = nil
	}
	return result, err
}

func (d *fallbackTestDirectory) ResolveFallbackOwner(_ context.Context, key string) (Owner, error) {
	d.lookupKey = key
	return Owner{LarkUserID: "configured-lark-id"}, nil
}

type fallbackTestMessenger struct{ *fakeMessenger }

func (m fallbackTestMessenger) CanNotifyChat(_ context.Context, chat string) (bool, error) {
	return chat != "oc_fallback", nil
}

func TestNotificationMentionPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name, wantChat, wantMention, configuredKey string
		mapped, missingOwner, denied               bool
	}{
		{"configured with business", "oc_snapshot", "configured-lark-id", "person-key", true, false, false},
		{"configured without business", "oc_fallback", "configured-lark-id", "person-key", false, false, false},
		{"missing route", "oc_fallback", "", "", false, false, false},
		{"denied fallback group", "oc_fallback", "", "", false, false, true},
		{"missing owner", "oc_snapshot", "", "", true, true, false},
		{"no key uses PD owner", "oc_snapshot", "real-lark-user-id", "", true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, dir, messenger := testService(t)
			d := &fallbackTestDirectory{fakeDirectory: dir, missingOwner: tc.missingOwner}
			s.Directory = d
			if tc.denied {
				s.Messenger = fallbackTestMessenger{messenger}
			}
			c := s.Config()
			c.Monitors[0].FallbackRoutes = []FallbackRoute{{
				TaxonomyKeys: []string{"trading.derivatives"}, ChatID: "oc_fallback", LarkUserKey: tc.configuredKey,
			}}
			s.Config = func() Config { return c }
			raw := snapshotRequest(t)
			if tc.mapped && tc.configuredKey != "" {
				c.Monitors[0].FallbackRoutes = nil
				raw = []byte(strings.Replace(string(raw), `"chat_id":"oc_snapshot"`, `"chat_id":"oc_snapshot","business_name":"合约","lark_user_key":"person-key"`, 1))
			}
			if !tc.mapped {
				raw = []byte(strings.Replace(string(raw), `"taxonomy_keys":["trading.derivatives"]`, `"taxonomy_keys":["trading.spot"]`, 1))
			}
			ctx := context.Background()
			if _, _, err := s.Accept(ctx, raw); err != nil {
				t.Fatal(err)
			}
			if err := s.Prepare(ctx); err != nil {
				t.Fatal(err)
			}
			_, err := s.DispatchOnce(ctx)
			if tc.denied {
				if err == nil || messenger.sends != 0 {
					t.Fatal("denied group reached notification delivery", err, messenger.sends)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.configuredKey != "" && (d.lookupKey != tc.configuredKey || dir.calls != 0) {
				t.Fatalf("configured mention used wrong lookup: key=%q business calls=%d", d.lookupKey, dir.calls)
			}
			var job Delivery
			if err := s.DB.First(&job).Error; err != nil || job.ChatID != tc.wantChat || job.State != "sent" {
				t.Fatal("unexpected delivery", job.ChatID, job.State, err)
			}
			title, elements := cardParts(t, messenger.content)
			if tc.mapped && tc.configuredKey != "" && !strings.HasSuffix(title, "  - 合约") {
				t.Fatal("missing snapshot business name", title)
			}
			mentions := strings.Count(visible(elements), "<at ")
			if tc.wantMention == "" {
				if mentions != 0 {
					t.Fatal("unexpected mention", messenger.content)
				}
			} else if mentions != 1 || !strings.Contains(visible(elements), "<at id="+tc.wantMention+"></at>") {
				t.Fatal("expected only the selected recipient", messenger.content)
			}
		})
	}
}

func TestFallbackConfiguration(t *testing.T) {
	var parsed struct {
		FallbackRoutes []FallbackRoute `json:"FallbackRoutes,optional,omitempty"`
	}
	if err := conf.LoadFromYamlBytes([]byte(`FallbackRoutes:
  - TaxonomyKeys: [trading.derivatives]
    ChatID: oc_fallback
    lark_user_key: hankin-be
`), &parsed); err != nil {
		t.Fatal(err)
	}
	if err := validateFallbackRoutes(parsed.FallbackRoutes); err != nil || len(parsed.FallbackRoutes) != 1 ||
		parsed.FallbackRoutes[0].LarkUserKey != "hankin-be" {
		t.Fatal("fallback config not loaded", parsed, err)
	}
	if err := validateFallbackRoutes(append(parsed.FallbackRoutes, parsed.FallbackRoutes...)); err == nil {
		t.Fatal("ambiguous fallback accepted")
	}
}

func TestConfiguredUserLookupWithoutBusinessMembership(t *testing.T) {
	service, _, _ := testService(t)
	for _, query := range []string{
		"CREATE TABLE users (id TEXT PRIMARY KEY, username TEXT, user_key TEXT, status TEXT, deleted_at DATETIME)",
		"CREATE TABLE resource_pool_profiles (user_id TEXT, lark_user_id TEXT, in_sync_scope BOOLEAN, employment_status TEXT)",
		"INSERT INTO users VALUES ('user-a', 'Hankin', 'Hankin-BE', 'active', NULL)",
		"INSERT INTO resource_pool_profiles VALUES ('user-a', 'real-lark-user-id', TRUE, 'ACTIVE')",
	} {
		if err := service.DB.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	d := SQLDirectory{DB: service.DB}
	owner, err := d.ResolveFallbackOwner(context.Background(), "hankin-be")
	if err != nil || owner.UserID != "user-a" || mentionableID(owner) != "real-lark-user-id" {
		t.Fatal(owner, err)
	}
}
