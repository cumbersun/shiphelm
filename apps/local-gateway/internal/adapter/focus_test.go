package adapter

import (
	"net/url"
	"regexp"
	"testing"
)

func TestSessionFocusCapabilityExcludesCursor(t *testing.T) {
	for name, launcher := range map[string]Adapter{
		"codex":      &CodexAdapter{},
		"codex-gui":  &CodexGUIAdapter{},
		"claude":     &ClaudeAdapter{},
		"claude-gui": &ClaudeGUIAdapter{},
	} {
		if _, ok := launcher.(SessionFocuser); !ok {
			t.Fatalf("%s launcher must support session focus", name)
		}
	}

	var cursor Adapter = &CursorAdapter{}
	if _, ok := cursor.(SessionFocuser); ok {
		t.Fatal("Cursor launcher must not support session focus")
	}
}

func TestCLIAdaptersProvideResumableSessionCapabilities(t *testing.T) {
	for name, launcher := range map[string]Adapter{
		"codex":  &CodexAdapter{},
		"claude": &ClaudeAdapter{},
	} {
		if _, ok := launcher.(SessionLauncher); !ok {
			t.Fatalf("%s launcher must capture a session ID", name)
		}
		if _, ok := launcher.(SessionValidator); !ok {
			t.Fatalf("%s launcher must validate a saved session", name)
		}
		if _, ok := launcher.(SessionPrompter); !ok {
			t.Fatalf("%s launcher must resume a saved session with a prompt", name)
		}
	}
}

func TestNewSessionUUIDReturnsRFC4122Version4Value(t *testing.T) {
	value, err := newSessionUUID()
	if err != nil {
		t.Fatal(err)
	}
	pattern := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	if !pattern.MatchString(value) {
		t.Fatalf("UUID = %q, want RFC 4122 version 4", value)
	}
}

func TestQuoteShellArgHandlesSpacesAndApostrophes(t *testing.T) {
	if got := quoteShellArg("/tmp/a b/o'clock"); got != `'/tmp/a b/o'"'"'clock'` {
		t.Fatalf("quoted arg = %q", got)
	}
}

func TestCodexGUIProvidesExactSessionCapabilities(t *testing.T) {
	var launcher Adapter = &CodexGUIAdapter{}
	if _, ok := launcher.(SessionLauncher); !ok {
		t.Fatal("codex-gui launcher must capture a session ID")
	}
	if _, ok := launcher.(SessionResolver); !ok {
		t.Fatal("codex-gui launcher must resolve an existing session ID")
	}
	if _, ok := launcher.(ExactSessionFocuser); !ok {
		t.Fatal("codex-gui launcher must focus an exact session")
	}
	if _, ok := launcher.(SessionPrompter); !ok {
		t.Fatal("codex-gui launcher must prompt an exact session")
	}
	if _, ok := launcher.(SessionDraftRestorer); !ok {
		t.Fatal("codex-gui launcher must restore an unsent draft")
	}
}

func TestCodexNewThreadDeeplinkRestoresOriginalDraft(t *testing.T) {
	deeplink, err := codexNewThreadDeeplink("原始任务 prompt", "/tmp/project folder")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(deeplink)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Scheme != "codex" || parsed.Host != "new" {
		t.Fatalf("deeplink target = %q, want new draft route", deeplink)
	}
	if got := parsed.Query().Get("prompt"); got != "原始任务 prompt" {
		t.Fatalf("prompt = %q", got)
	}
	if got := parsed.Query().Get("path"); got != "/tmp/project folder" {
		t.Fatalf("path = %q", got)
	}
}

func TestCodexSessionPromptDeeplinkTargetsExistingThread(t *testing.T) {
	deeplink, err := codexSessionPromptDeeplink("thread-123", "继续处理 & 验证")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(deeplink)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Scheme != "codex" || parsed.Host != "threads" || parsed.Path != "/thread-123" {
		t.Fatalf("deeplink target = %q, want existing thread", deeplink)
	}
	if got := parsed.Query().Get("prompt"); got != "继续处理 & 验证" {
		t.Fatalf("prompt = %q", got)
	}
}
