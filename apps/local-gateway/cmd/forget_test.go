package cmd

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"gateai_aicp/apps/local-gateway/internal/lifecycle"
)

func TestForgetCommandConfirmationAndGuards(t *testing.T) {
	oldProbe := forgetPortOccupied
	t.Cleanup(func() { forgetPortOccupied = oldProbe })
	forgetPortOccupied = func(int) bool { return false }
	for _, tc := range []struct {
		name, answer, lock string
		failure            bool
		calls              int
	}{
		{"confirmed", "yes\n", "", false, 1},
		{"cancel", "no\n", "", false, 0},
		{"EOF", "", "", false, 0},
		{"running", "yes\n", "instance.lock", true, 0},
		{"busy", "yes\n", "operation.lock", true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			if tc.lock != "" {
				unlock, err := lifecycle.Lock(managementDir(), tc.lock)
				if err != nil {
					t.Fatal(err)
				}
				defer unlock()
			}
			calls := 0
			cmd := newForgetCommand(func(_ context.Context, backend string) error {
				calls++
				for _, name := range []string{"operation.lock", "instance.lock"} {
					if unlock, err := lifecycle.Lock(managementDir(), name); err == nil {
						unlock()
						t.Fatal("missing lock during deletion", name)
					}
				}
				if backend != "http://127.0.0.1:9580" {
					t.Fatal(backend)
				}
				return nil
			})
			cmd.SetArgs([]string{"--backend-url", "http://127.0.0.1:9580"})
			cmd.SetIn(strings.NewReader(tc.answer))
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(&out)
			err := cmd.Execute()
			if (err != nil) != tc.failure || calls != tc.calls {
				t.Fatalf("err=%v calls=%d output=%s", err, calls, &out)
			}
		})
	}
}

func TestForgetCommandRequiresExplicitValidTarget(t *testing.T) {
	for _, args := range [][]string{nil, {"--backend-url", "http://"}, {"--backend-url", "https://user:password@example.com"}, {"--backend-url", "ftp://example.com"}} {
		cmd := newForgetCommand(func(context.Context, string) error { t.Fatal("invalid target reached store"); return nil })
		cmd.SetArgs(args)
		cmd.SetIn(strings.NewReader("yes\n"))
		cmd.SetOut(&bytes.Buffer{})
		cmd.SetErr(&bytes.Buffer{})
		if err := cmd.Execute(); err == nil {
			t.Fatal("invalid target accepted", args)
		}
	}
}

func TestForgetCommandDoesNotClaimSuccessOnDeleteFailure(t *testing.T) {
	oldProbe := forgetPortOccupied
	t.Cleanup(func() { forgetPortOccupied = oldProbe })
	forgetPortOccupied = func(int) bool { return false }
	t.Setenv("HOME", t.TempDir())
	cmd := newForgetCommand(func(context.Context, string) error { return errors.New("Keychain denied") })
	cmd.SetArgs([]string{"--backend-url", "https://test.example"})
	cmd.SetIn(strings.NewReader("yes\n"))
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	if err := cmd.Execute(); err == nil || strings.Contains(out.String(), "已清除") {
		t.Fatal("failure reported as success")
	}
}

func TestForgetRefusesLegacyPortOwner(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	oldProbe := forgetPortOccupied
	t.Cleanup(func() { forgetPortOccupied = oldProbe })
	forgetPortOccupied = func(int) bool { return true }
	cmd := newForgetCommand(func(context.Context, string) error { t.Fatal("port owner ignored"); return nil })
	cmd.SetArgs([]string{"--backend-url", "https://test.example"})
	cmd.SetIn(strings.NewReader("yes\n"))
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	if err := cmd.Execute(); err == nil {
		t.Fatal("must refuse unknown running service")
	}
}
