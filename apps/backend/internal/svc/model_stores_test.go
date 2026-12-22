package svc

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/sqladapter"
)

type modelStoresReadConn struct {
	sqladapter.ModelConn
	query string
	args  []any
	err   error
}

func (c *modelStoresReadConn) QueryRowCtx(_ context.Context, _ any, query string, args ...any) error {
	c.query, c.args = query, args
	return c.err
}

func (c *modelStoresReadConn) QueryRowsCtx(_ context.Context, _ any, query string, args ...any) error {
	c.query, c.args = query, args
	return c.err
}

func TestNewModelStoresPreservesAttachmentAndEnumReads(t *testing.T) {
	t.Run("attachments", func(t *testing.T) {
		dependencyErr := errors.New("attachment database unavailable")
		conn := &modelStoresReadConn{err: dependencyErr}
		stores := NewModelStores(conn, nil)
		if stores.AttachmentsModel == nil {
			t.Fatal("attachment reads require a model from the production constructor")
		}
		_, _, err := stores.AttachmentsModel.FindByEntity(context.Background(), "requirement", "requirement-1", 0, 20)
		if !errors.Is(err, dependencyErr) {
			t.Fatalf("attachment read did not reach the configured connection: %v", err)
		}
		if !strings.Contains(conn.query, `"public"."attachments"`) || !reflect.DeepEqual(conn.args, []any{"requirement", "requirement-1"}) {
			t.Fatalf("attachment read used the wrong dependency: %s %v", conn.query, conn.args)
		}
	})
	t.Run("enums", func(t *testing.T) {
		dependencyErr := errors.New("enum database unavailable")
		conn := &modelStoresReadConn{err: dependencyErr}
		stores := NewModelStores(conn, nil)
		if stores.EnumConfigsModel == nil {
			t.Fatal("enum reads require a model from the production constructor")
		}
		_, err := stores.EnumConfigsModel.FindByEntityTypeAndKeys(context.Background(), "requirement", []string{"priority"}, false)
		if !errors.Is(err, dependencyErr) {
			t.Fatalf("enum read did not reach the configured connection: %v", err)
		}
		if !strings.Contains(conn.query, `"public"."enum_configs"`) || !reflect.DeepEqual(conn.args, []any{"requirement", "priority"}) {
			t.Fatalf("enum read used the wrong dependency: %s %v", conn.query, conn.args)
		}
	})
}

func TestNewModelStoresInitializesAttachmentsAndEnumModels(t *testing.T) {
	stores := NewModelStores(nil, nil)

	if stores.AttachmentsModel == nil {
		t.Fatal("AttachmentsModel is nil")
	}
	if stores.EnumConfigsModel == nil {
		t.Fatal("EnumConfigsModel is nil")
	}
}
