package larknotify

import (
	"context"
	"testing"
)

func TestContextWithLifecycleDemoUserID(t *testing.T) {
	t.Parallel()
	ctx := ContextWithLifecycleDemoUserID(context.Background(), "  u1  ")
	if operatorUserIDFromContext(ctx) != "u1" {
		t.Fatalf("got %q", operatorUserIDFromContext(ctx))
	}
	if operatorUserIDFromContext(context.Background()) != "" {
		t.Fatal("expected empty")
	}
}
